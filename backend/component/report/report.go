package report

import (
	"context"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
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
}

// Service stores and reads report artifacts.
type Service struct {
	store     *store.Store
	fileStore *filestore.Registry
}

// NewService wires the report component.
func NewService(stores *store.Store, fileStore *filestore.Registry) *Service {
	return &Service{store: stores, fileStore: fileStore}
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
	if input.ContentType == "text/html" {
		if err := ValidateStaticHTML(input.Content); err != nil {
			return nil, false, common.Errorf(common.Invalid, "%s", err)
		}
	}
	if input.Title == "" {
		input.Title = titleFromContent(input.Content, input.ContentType)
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
		if existing != nil {
			// A retried publish may find the row a crashed previous attempt left
			// PENDING. The bytes are the same input, so finish the two-phase write
			// instead of returning an unreadable artifact.
			if existing.ReadyAt == nil {
				if err := s.putContent(ctx, existing.BlobStore, existing.BlobKey, input.Content); err != nil {
					return nil, false, err
				}
				if err := s.store.MarkReportReady(ctx, existing.ID); err != nil {
					return nil, false, err
				}
				existing.ReadyAt = ptrTime(time.Now())
			}
			return existing, false, nil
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
	return message, true, nil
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

// titleFromContent derives a fallback title from the document itself. It is
// deliberately forgiving: the agent's title parameter is optional.
func titleFromContent(content []byte, contentType string) string {
	if contentType != "text/markdown" {
		return ""
	}
	lines := splitLines(content)
	for _, line := range lines {
		trimmed := trimSpace(string(line))
		if len(trimmed) > 2 && trimmed[0] == '#' {
			text := trimSpace(strings.TrimLeft(trimmed, "#"))
			if text != "" {
				return text
			}
		}
	}
	return ""
}
