package agentrunner

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentcapability"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// maxRoomReplyFileBytes keeps a group reply file small enough that the model
	// can carry it in one tool call; the workspace quota can lower it further.
	maxRoomReplyFileBytes = 256 << 10
	// maxRoomReplyTotalBytes bounds all files one group reply may attach.
	maxRoomReplyTotalBytes = 512 << 10
)

// roomFileInput is one generated file a group reply attaches. The content is
// complete file text, so a Markdown or CSV export needs no workspace.
type roomFileInput struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// checkCollabFileDelivery reports whether the group lane may attach generated
// files. File replies use the same Sandbox workspace capability and switch as
// owner-conversation file delivery, even though the content is supplied inline.
func (e *Engine) checkCollabFileDelivery(agent *store.QualityAgentMessage, control *wakeControl) error {
	if control == nil || !control.fileDelivery {
		return common.Errorf(common.Invalid,
			"file replies are disabled while the Agent sandbox switch is off; the owner can send the file from the owner conversation")
	}
	if agent == nil || !slices.Contains(agent.Capabilities, agentcapability.Workspace) {
		return common.Errorf(common.Invalid,
			"file replies need the Sandbox workspace capability; the owner can send the file from the owner conversation")
	}
	if e.fileStore == nil {
		return common.Errorf(common.Invalid, "file delivery is not configured on this deployment")
	}
	return nil
}

// createRoomReplyFiles stores each generated file and returns the durable rows,
// the number of new uploads for the wake counter, and a cleanup for a reply that
// did not commit. Files are intentionally not attached to the product transcript:
// the group reply's outbox rows reference them, and the reclaimer may remove the
// unreferenced rows after its orphan grace window.
func (e *Engine) createRoomReplyFiles(
	ctx context.Context,
	session *store.QualityAgentSessionMessage,
	room *store.QualityAgentConversationMessage,
	specs []roomFileInput,
	control *wakeControl,
) ([]*store.QualityAgentFile, int, func(), error) {
	if len(specs) == 0 {
		return nil, 0, func() {}, nil
	}
	if control == nil {
		return nil, 0, nil, common.Errorf(common.Invalid, "file replies need an active wake")
	}
	limits := control.agentFileLimits()
	if len(specs) > limits.MaxAttachmentsPerMessage {
		return nil, 0, nil, common.Errorf(common.Invalid,
			"a reply can carry at most %d files", limits.MaxAttachmentsPerMessage)
	}
	perFileLimit := int64(maxRoomReplyFileBytes)
	if limits.MaxBytes > 0 && limits.MaxBytes < perFileLimit {
		perFileLimit = limits.MaxBytes
	}
	backend, err := e.fileStore.For(filestore.BackendPostgres)
	if err != nil {
		return nil, 0, nil, common.Errorf(common.Invalid, "file delivery is not available on this deployment")
	}
	type plannedFile struct {
		displayName string
		contentType string
		key         string
		data        []byte
		sum         []byte
		existing    *store.QualityAgentFile
	}
	planned := make([]plannedFile, 0, len(specs))
	var (
		totalBytes int64
		newCount   int
		newBytes   int64
	)
	for index, spec := range specs {
		if strings.TrimSpace(spec.Name) == "" {
			return nil, 0, nil, common.Errorf(common.Invalid, "file %d needs a name", index+1)
		}
		displayName := sanitizeDisplayName(spec.Name)
		if len(spec.Content) == 0 {
			return nil, 0, nil, common.Errorf(common.Invalid, "file %q has no content", displayName)
		}
		if int64(len(spec.Content)) > perFileLimit {
			return nil, 0, nil, common.Errorf(common.SizeExceeded,
				"file %q is %s; a group file may be at most %s", displayName,
				humanBytes(int64(len(spec.Content))), humanBytes(perFileLimit))
		}
		totalBytes += int64(len(spec.Content))
		if totalBytes > maxRoomReplyTotalBytes {
			return nil, 0, nil, common.Errorf(common.SizeExceeded,
				"the reply's files total more than %s", humanBytes(maxRoomReplyTotalBytes))
		}
		data := []byte(spec.Content)
		sum := sha256.Sum256(data)
		keySum := sha256.Sum256([]byte(displayName + "\x00" + spec.Content))
		key := fmt.Sprintf("room-reply:%d:%x", room.ID, keySum)
		existing, findErr := e.store.GetQualityAgentFileBySessionKey(ctx, session.ID, key)
		if findErr != nil {
			slog.Error("Failed to read a group reply file's retry key",
				slog.Int64("sessionID", session.ID), log.WithError(findErr))
			return nil, 0, nil, common.Errorf(common.Internal, "the file could not be recorded; try the reply again")
		}
		if existing != nil && existing.ReadyAt == nil {
			return nil, 0, nil, common.Errorf(common.Invalid,
				"a file with this name and content is still being stored; try the reply again")
		}
		if existing == nil {
			newCount++
			newBytes += int64(len(data))
		}
		planned = append(planned, plannedFile{
			displayName: displayName,
			contentType: deriveContentType(displayName, displayName, data),
			key:         key,
			data:        data,
			sum:         sum[:],
			existing:    existing,
		})
	}
	if control.uploads+newCount > limits.MaxUploadsPerWake {
		return nil, 0, nil, common.Errorf(common.SizeExceeded,
			"this wake already used its file upload allowance (%d files)", limits.MaxUploadsPerWake)
	}
	if newCount > 0 {
		count, bytes, countErr := e.store.CountQualityAgentFilesSince(ctx, session.AgentID, e.now().Add(-24*time.Hour))
		if countErr != nil {
			slog.Error("Failed to check the group reply file upload quota",
				slog.Int64("agentID", session.AgentID), log.WithError(countErr))
			return nil, 0, nil, common.Errorf(common.Internal, "the upload budget could not be checked; try the reply again")
		}
		if count+int64(newCount) > int64(limits.DailyFiles) || bytes+newBytes > limits.DailyBytes {
			return nil, 0, nil, common.Errorf(common.SizeExceeded,
				"the agent's daily upload quota is spent; try again tomorrow")
		}
	}
	files := make([]*store.QualityAgentFile, 0, len(planned))
	created := make([]*store.QualityAgentFile, 0, newCount)
	for _, plan := range planned {
		if plan.existing != nil {
			files = append(files, plan.existing)
			continue
		}
		row, createErr := e.store.CreateQualityAgentFile(ctx, &store.CreateQualityAgentFileInput{
			WorkspaceID:    session.WorkspaceID,
			AgentID:        session.AgentID,
			SessionID:      session.ID,
			DisplayName:    plan.displayName,
			ContentType:    plan.contentType,
			SizeBytes:      int64(len(plan.data)),
			SHA256:         plan.sum,
			BlobStore:      filestore.BackendPostgres,
			IdempotencyKey: plan.key,
		})
		if createErr != nil {
			cleanupRoomReplyFiles(ctx, e, created)
			slog.Error("Failed to record a group reply file",
				slog.Int64("sessionID", session.ID), log.WithError(createErr))
			return nil, 0, nil, common.Errorf(common.Internal, "the file could not be recorded; try the reply again")
		}
		if row.ReadyAt != nil {
			files = append(files, row)
			continue
		}
		created = append(created, row)
		if putErr := backend.Put(ctx, row.BlobKey, plan.data); putErr != nil {
			cleanupRoomReplyFiles(ctx, e, created)
			slog.Error("Failed to store a group reply file's bytes",
				slog.Int64("fileID", row.ID), log.WithError(putErr))
			return nil, 0, nil, common.Errorf(common.Internal, "the file could not be stored; try the reply again")
		}
		if readyErr := e.store.MarkQualityAgentFileReady(ctx, row.ID, e.now()); readyErr != nil {
			cleanupRoomReplyFiles(ctx, e, created)
			slog.Error("Failed to mark a group reply file ready",
				slog.Int64("fileID", row.ID), log.WithError(readyErr))
			return nil, 0, nil, common.Errorf(common.Internal, "the file could not be stored; try the reply again")
		}
		files = append(files, row)
	}
	cleanup := func() {
		cleanupRoomReplyFiles(ctx, e, created)
	}
	return files, newCount, cleanup, nil
}

// cleanupRoomReplyFiles removes the rows and bytes created for a reply that
// conflicted or failed before commit. A row another message already references
// is left alone by the store's reclaim check.
func cleanupRoomReplyFiles(ctx context.Context, e *Engine, files []*store.QualityAgentFile) {
	if len(files) == 0 || e == nil || e.fileStore == nil {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	for _, file := range files {
		if file == nil {
			continue
		}
		deleted, err := e.store.ReclaimUnreferencedQualityAgentFile(cleanupCtx, file.ID)
		if err != nil {
			slog.Warn("failed to reclaim a cancelled group reply file",
				slog.Int64("file", file.ID), log.WithError(err))
			continue
		}
		if deleted == nil {
			continue
		}
		backend, backendErr := e.fileStore.For(deleted.BlobStore)
		if backendErr != nil {
			slog.Warn("failed to resolve the storage backend for a cancelled group reply file",
				slog.Int64("file", deleted.ID), log.WithError(backendErr))
			continue
		}
		if deleteErr := backend.Delete(cleanupCtx, deleted.BlobKey); deleteErr != nil {
			slog.Warn("failed to delete the bytes of a cancelled group reply file",
				slog.Int64("file", deleted.ID), log.WithError(deleteErr))
		}
	}
}
