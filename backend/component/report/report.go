package report

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// Source mirrors store.ReportSource without importing the string constants at
// every call site.
type Source string

const (
	SourceAgent  Source = store.ReportSourceAgent
	SourceSystem Source = store.ReportSourceSystem
	SourceUser   Source = store.ReportSourceUser
)

// AgentReportQuota is the agent's rolling-day publication budget. A nil quota
// in CreateInput disables the check; the caller resolves the workspace settings.
type AgentReportQuota struct {
	DailyCount int
	DailyBytes int64
}

// CreateInput is one durable report. The caller owns the authorization and the
// provenance decision; this package owns the format, size and idempotency
// rules and the two-phase blob write.
type CreateInput struct {
	WorkspaceID          string
	OwnerPrincipalID     int32
	CreatedByPrincipalID int32
	AgentID              int64
	SessionID            int64
	Source               Source
	Title                string
	Summary              string
	ContentType          string
	Content              []byte
	PeriodStart          *time.Time
	PeriodEnd            *time.Time
	IdempotencyKey       string
	// Quota bounds the agent's rolling-day publications; nil means unlimited.
	Quota *AgentReportQuota
}

// Service stores and reads report artifacts.
type Service struct {
	store     *store.Store
	fileStore *filestore.Registry
	metrics   *metrics.Metrics
}

// NewService wires the report component.
func NewService(stores *store.Store, fileStore *filestore.Registry) *Service {
	return &Service{store: stores, fileStore: fileStore}
}

// SetMetrics wires the report counters. Nil records nothing.
func (s *Service) SetMetrics(m *metrics.Metrics) {
	s.metrics = m
}

// Create stores one report. A retried call with the same idempotency key
// returns the existing READY report and created=false. A report whose bytes
// fail to store is removed and never becomes readable.
func (s *Service) Create(ctx context.Context, input *CreateInput) (*store.ReportMessage, bool, error) {
	if input == nil || input.WorkspaceID == "" || input.ContentType == "" {
		return nil, false, common.Errorf(common.Invalid, "a report needs a workspace and a content type")
	}
	format, ok := FormatForContentType(input.ContentType)
	if !ok {
		return nil, false, common.Errorf(common.Invalid,
			"unsupported report format %q; supported: %v", input.ContentType, SupportedContentTypes())
	}
	maxBytes := format.MaxBytes
	if input.Source == SourceAgent && maxBytes > AgentReportMaxBytes {
		maxBytes = AgentReportMaxBytes
	}
	if int64(len(input.Content)) == 0 {
		return nil, false, common.Errorf(common.Invalid, "the report is empty; write it before publishing")
	}
	if int64(len(input.Content)) > maxBytes {
		return nil, false, common.Errorf(common.SizeExceeded,
			"the report is too large (max %d bytes)", maxBytes)
	}
	if format.Validate != nil {
		if err := format.Validate(input.Content); err != nil {
			return nil, false, common.Errorf(common.Invalid, "%s", err)
		}
	}
	if input.Title == "" && format.TitleFromContent != nil {
		input.Title = format.TitleFromContent(input.Content)
	}
	if input.Title == "" {
		input.Title = "Report"
	}
	if runes := []rune(input.Title); len(runes) > 200 {
		input.Title = string(runes[:200])
	}
	if runes := []rune(input.Summary); len(runes) > 2000 {
		input.Summary = string(runes[:2000])
	}

	if input.IdempotencyKey != "" {
		existing, err := s.store.GetReportByIdempotencyKey(ctx,
			input.SessionID, input.WorkspaceID, string(input.Source), input.IdempotencyKey)
		if err != nil {
			return nil, false, err
		}
		if existing != nil && existing.DeletedAt != nil {
			// The owner deleted the artifact, so the tombstone is not an answer a
			// retried producer can use: saving the same document again has to write a
			// new report. Free the key first -- rows deleted before SoftDeleteReport
			// released it still hold one -- and fall through to a fresh create.
			if err := s.store.ReleaseDeletedReportIdempotencyKey(ctx, existing.ID); err != nil {
				return nil, false, err
			}
			existing = nil
		}
		if existing != nil {
			// A retried publish may find the row a crashed previous attempt left
			// PENDING. The bytes are the same input, so finish the two-phase write
			// instead of returning an unreadable artifact.
			if err := s.finishPending(ctx, existing, input.Content); err != nil {
				return nil, false, err
			}
			return existing, false, nil
		}
	}

	if input.Quota != nil && input.Source == SourceAgent && input.AgentID > 0 {
		count, bytes, err := s.store.CountAgentReportsSince(ctx, input.AgentID, time.Now().Add(-24*time.Hour))
		if err != nil {
			return nil, false, err
		}
		if count >= int64(input.Quota.DailyCount) || bytes+int64(len(input.Content)) > input.Quota.DailyBytes {
			return nil, false, common.Errorf(common.SizeExceeded,
				"the agent's daily report quota is spent (%d reports, %s of %s in the last day); try again tomorrow or split the report",
				count, humanBytes(bytes), humanBytes(input.Quota.DailyBytes))
		}
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to generate the report id")
	}
	sum := sha256.Sum256(input.Content)
	message, created, err := s.store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:           resourceID,
		WorkspaceID:          input.WorkspaceID,
		OwnerPrincipalID:     input.OwnerPrincipalID,
		CreatedByPrincipalID: input.CreatedByPrincipalID,
		AgentID:              input.AgentID,
		SessionID:            input.SessionID,
		Source:               string(input.Source),
		Title:                input.Title,
		Summary:              input.Summary,
		ContentType:          input.ContentType,
		SizeBytes:            int64(len(input.Content)),
		SHA256:               sum[:],
		BlobStore:            filestore.BackendPostgres,
		BlobKey:              resourceID,
		PeriodStart:          input.PeriodStart,
		PeriodEnd:            input.PeriodEnd,
		IdempotencyKey:       input.IdempotencyKey,
	})
	if err != nil {
		return nil, false, err
	}
	if !created {
		// A concurrent producer holding the same key won the insert after our own
		// lookup found nothing, so its row may still be PENDING (it is writing the
		// bytes now). Answering success for a report no read can open is a broken
		// retry: finish the write ourselves. The key names the same input, so either
		// writer's bytes are the right ones.
		if err := s.finishPending(ctx, message, input.Content); err != nil {
			return nil, false, err
		}
		return message, false, nil
	}
	if err := s.putContent(ctx, message.BlobStore, message.BlobKey, input.Content); err != nil {
		// The row is not readable without READY; remove it so a retry starts clean.
		if cleanupErr := s.store.DeletePendingReport(ctx, message.ID); cleanupErr != nil {
			return nil, false, errors.Wrap(err, "failed to store the report bytes and to clean up the pending report")
		}
		return nil, false, err
	}
	if err := s.store.MarkReportReady(ctx, message.ID); err != nil {
		return nil, false, err
	}
	message.ReadyAt = ptrTime(time.Now())
	s.metrics.ObserveReportCreated(string(input.Source))
	return message, true, nil
}

// finishPending completes the two-phase write an earlier or concurrent attempt
// left behind. The bytes are the same input, so writing them again is safe; a
// READY row is left alone.
func (s *Service) finishPending(ctx context.Context, message *store.ReportMessage, content []byte) error {
	if message == nil || message.ReadyAt != nil {
		return nil
	}
	if err := s.putContent(ctx, message.BlobStore, message.BlobKey, content); err != nil {
		return err
	}
	if err := s.store.MarkReportReady(ctx, message.ID); err != nil {
		return err
	}
	message.ReadyAt = ptrTime(time.Now())
	return nil
}

// PatrolReportIdempotencyKey is the dedupe key both the patrol runner and the
// legacy backfill use for a patrol report's artifact. The patrol row's resource
// id is the identity: the runner stores the artifact before it links the row (and
// before the transcript message), so a retry -- or the backfill after a crash in
// that window -- has to converge on that artifact instead of writing a second
// one. Two keys for the same row were what left unreclaimable SYSTEM orphans.
func PatrolReportIdempotencyKey(reportResourceID string) string {
	return "patrol:" + reportResourceID
}

// Get reads one report by resource id; nil means absent.
func (s *Service) Get(ctx context.Context, resourceID string) (*store.ReportMessage, error) {
	return s.store.GetReportByResourceID(ctx, resourceID)
}

// List reads READY, non-deleted reports.
func (s *Service) List(ctx context.Context, find *store.FindReportMessage) ([]*store.ReportMessage, error) {
	return s.store.ListReports(ctx, find)
}

// Content returns the exact bytes of one READY report. A missing blob is an
// internal failure, not NotFound: the caller already proved it may read the row.
func (s *Service) Content(ctx context.Context, message *store.ReportMessage) ([]byte, error) {
	if message == nil {
		return nil, common.Errorf(common.NotFound, "the report does not exist")
	}
	if message.ReadyAt == nil || message.DeletedAt != nil {
		return nil, common.Errorf(common.NotFound, "the report does not exist")
	}
	if s.fileStore == nil {
		return nil, common.Errorf(common.NotImplemented, "report storage is not configured")
	}
	backend, err := s.fileStore.For(message.BlobStore)
	if err != nil {
		return nil, errors.Wrap(err, "failed to resolve the report storage backend")
	}
	data, err := backend.Get(ctx, message.BlobKey)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the report bytes")
	}
	if int64(len(data)) != message.SizeBytes {
		return nil, errors.New("the stored report does not match its recorded size")
	}
	return data, nil
}

// CanView is the only read gate: a READY, live report is readable by its owner,
// an administrator, every signed-in member when workspace-visible, and a member
// the report is shared with (directly or through a group).
func CanView(message *store.ReportMessage, callerPrincipalID int32, callerIsAdmin, sharedWithCaller bool) bool {
	if message == nil || message.ReadyAt == nil || message.DeletedAt != nil {
		return false
	}
	if callerIsAdmin || message.WorkspaceVisible || sharedWithCaller {
		return true
	}
	return message.OwnerPrincipalID > 0 && message.OwnerPrincipalID == callerPrincipalID
}

func (s *Service) putContent(ctx context.Context, backendName, key string, content []byte) error {
	if s.fileStore == nil {
		return common.Errorf(common.NotImplemented, "report storage is not configured")
	}
	backend, err := s.fileStore.For(backendName)
	if err != nil {
		return errors.Wrap(err, "failed to resolve the report storage backend")
	}
	return backend.Put(ctx, key, content)
}

// ViewerOf maps a stored content type to the client viewer.
func ViewerOf(contentType string) Viewer {
	format, ok := FormatForContentType(contentType)
	if !ok {
		return ViewerDownload
	}
	return format.Viewer
}

func ptrTime(value time.Time) *time.Time {
	return &value
}

// humanBytes renders a byte count for a model-facing quota message.
func humanBytes(value int64) string {
	switch {
	case value >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(value)/(1<<30))
	case value >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(value)/(1<<20))
	case value >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(value)/(1<<10))
	default:
		return fmt.Sprintf("%d B", value)
	}
}
