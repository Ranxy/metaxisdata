package store

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func qualityAgentFileScanValues(readyAt sql.NullTime) []any {
	return []any{
		int64(11), "FileAbc12345", "ws", int64(4), int64(9), "details.csv", "text/csv",
		int64(2048), []byte{0xab, 0xcd}, "pg", "FileAbc12345", "upload:2:details.csv:abcd",
		readyAt, time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC),
	}
}

// A file row is the metadata the API renders and the download authorizes against,
// so the scan has to keep every stored column — the identity, the lifecycle mark,
// the blob address and the idempotency key.
func TestScanQualityAgentFileRoundTripsTheColumns(t *testing.T) {
	t.Parallel()

	readyAt := time.Date(2026, 11, 28, 9, 31, 0, 0, time.UTC)
	file, err := scanQualityAgentFile(&fakeScanner{values: qualityAgentFileScanValues(
		sql.NullTime{Time: readyAt, Valid: true})})
	require.NoError(t, err)
	require.Equal(t, int64(11), file.ID)
	require.Equal(t, "FileAbc12345", file.ResourceID)
	require.Equal(t, "ws", file.WorkspaceID)
	require.Equal(t, int64(4), file.AgentID)
	require.Equal(t, int64(9), file.SessionID)
	require.Equal(t, "details.csv", file.DisplayName)
	require.Equal(t, "text/csv", file.ContentType)
	require.Equal(t, int64(2048), file.SizeBytes)
	require.Equal(t, []byte{0xab, 0xcd}, file.SHA256)
	require.Equal(t, "pg", file.BlobStore)
	require.Equal(t, "FileAbc12345", file.BlobKey)
	require.Equal(t, "upload:2:details.csv:abcd", file.IdempotencyKey)
	require.NotNil(t, file.ReadyAt)
	require.Equal(t, readyAt, *file.ReadyAt)
	require.Equal(t, time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC), file.CreatedAt)
}

// An interrupted upload is a normal state the reclaimer and the delivery gate read:
// a NULL ready_at must read back as nil, not as the zero time.
func TestScanQualityAgentFileAcceptsAPendingRow(t *testing.T) {
	t.Parallel()

	file, err := scanQualityAgentFile(&fakeScanner{values: qualityAgentFileScanValues(sql.NullTime{})})
	require.NoError(t, err)
	require.Nil(t, file.ReadyAt)
}

// The attachment read prefixes each row with its message id; the message id and the
// file projection have to stay paired.
func TestScanQualityAgentMessageAttachmentKeepsTheMessageID(t *testing.T) {
	t.Parallel()

	readyAt := time.Date(2026, 11, 28, 9, 31, 0, 0, time.UTC)
	values := append([]any{int64(77)}, qualityAgentFileScanValues(
		sql.NullTime{Time: readyAt, Valid: true})...)
	messageID, file, err := scanQualityAgentMessageAttachment(&fakeScanner{values: values})
	require.NoError(t, err)
	require.Equal(t, int64(77), messageID)
	require.Equal(t, int64(11), file.ID)
	require.Equal(t, "details.csv", file.DisplayName)
	require.NotNil(t, file.ReadyAt)
}

// The store owns the file identity: the caller never passes a resource id, and the
// blob key defaults to it so the metadata row and the bytes share one name.
func TestCreateQualityAgentFileDefaultsTheBlobKey(t *testing.T) {
	t.Parallel()

	row, err := newQualityAgentFileRow(&CreateQualityAgentFileInput{
		WorkspaceID: "ws", AgentID: 4, SessionID: 9, DisplayName: "details.csv",
		ContentType: "text/csv", SizeBytes: 2048, BlobStore: "pg",
		IdempotencyKey: "upload:2:details.csv:abcd",
	})
	require.NoError(t, err)
	require.Len(t, row.ResourceID, 12)
	require.Equal(t, "pg", row.BlobStore)
	require.Equal(t, row.ResourceID, row.BlobKey)
	require.NotNil(t, row.SHA256)
	require.Empty(t, row.SHA256)
	require.Nil(t, row.ReadyAt, "a created file starts PENDING")
	require.Equal(t, "upload:2:details.csv:abcd", row.IdempotencyKey)
}

// A row without a backend could never be served: the store refuses it instead of
// guessing a name that may not be registered.
func TestCreateQualityAgentFileRejectsAMissingBlobBackend(t *testing.T) {
	t.Parallel()

	_, err := newQualityAgentFileRow(&CreateQualityAgentFileInput{
		WorkspaceID: "ws", AgentID: 4, SessionID: 9, DisplayName: "details.csv",
	})
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

// A non-PostgreSQL backend names its own blob key; the resource id still comes from
// the store.
func TestCreateQualityAgentFileHonorsAnExplicitBlobAddress(t *testing.T) {
	t.Parallel()

	row, err := newQualityAgentFileRow(&CreateQualityAgentFileInput{
		WorkspaceID: "ws", AgentID: 4, SessionID: 9, DisplayName: "details.csv",
		SizeBytes: 1, BlobStore: "s3", BlobKey: "objects/details.csv",
	})
	require.NoError(t, err)
	require.Len(t, row.ResourceID, 12)
	require.Equal(t, "s3", row.BlobStore)
	require.Equal(t, "objects/details.csv", row.BlobKey)
}

func TestCreateQualityAgentFileRejectsIncompleteInput(t *testing.T) {
	t.Parallel()

	valid := func() *CreateQualityAgentFileInput {
		return &CreateQualityAgentFileInput{
			WorkspaceID: "ws", AgentID: 4, SessionID: 9, DisplayName: "details.csv",
			BlobStore: "pg",
		}
	}
	tests := []struct {
		name  string
		input *CreateQualityAgentFileInput
	}{
		{name: "nil input", input: nil},
		{name: "missing workspace", input: func() *CreateQualityAgentFileInput {
			input := valid()
			input.WorkspaceID = ""
			return input
		}()},
		{name: "missing agent", input: func() *CreateQualityAgentFileInput {
			input := valid()
			input.AgentID = 0
			return input
		}()},
		{name: "missing session", input: func() *CreateQualityAgentFileInput {
			input := valid()
			input.SessionID = 0
			return input
		}()},
		{name: "missing display name", input: func() *CreateQualityAgentFileInput {
			input := valid()
			input.DisplayName = ""
			return input
		}()},
		{name: "negative size", input: func() *CreateQualityAgentFileInput {
			input := valid()
			input.SizeBytes = -1
			return input
		}()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := newQualityAgentFileRow(tt.input)
			require.Error(t, err)
			require.Equal(t, common.Invalid, common.ErrorCode(err))
		})
	}
}

// A retried upload must return the row the first call wrote, READY or PENDING, not
// write a second file: the partial unique index is the conflict target and the
// follow-up read is keyed by the same pair.
func TestCreateQualityAgentFileIsIdempotentOnTheSessionKey(t *testing.T) {
	t.Parallel()

	require.Contains(t, createQualityAgentFileQuery,
		"ON CONFLICT (session_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING")
	require.Contains(t, createQualityAgentFileQuery, "RETURNING ")
	require.Contains(t, qualityAgentFileBySessionKeyQuery,
		"session_id = $1 AND idempotency_key = $2")
}

// The attachment lookup is the delivery gate, not the caller: the query is what
// refuses a file another session uploaded. The error message must not leak which
// attachment failed.
func TestAppendTranscriptRejectsForeignSessionFile(t *testing.T) {
	t.Parallel()

	require.Contains(t, qualityAgentFileAttachmentLookupQuery, "id = ANY($1)")
	require.Contains(t, qualityAgentFileAttachmentLookupQuery, "session_id = $2")
	require.Contains(t, qualityAgentFileAttachmentLookupQuery, "FOR SHARE")
}

// An attachment entry that names no stored row is a caller bug, not a delivery.
func TestAppendTranscriptRejectsAnUnnamedAttachment(t *testing.T) {
	t.Parallel()

	for _, files := range [][]*QualityAgentFile{{nil}, {{ID: 0}}} {
		_, err := validateQualityAgentAttachments(
			storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
			storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
			files,
		)
		require.Error(t, err)
		require.Equal(t, common.Invalid, common.ErrorCode(err))
	}
}

// A file whose bytes never landed (ready_at is NULL) must not be delivered; the
// lookup query is where that is enforced, in the same transaction as the message.
func TestAppendTranscriptRejectsUnreadyFile(t *testing.T) {
	t.Parallel()

	require.Contains(t, qualityAgentFileAttachmentLookupQuery, "ready_at IS NOT NULL")
}

// Delivery is a publication act: only the row the owner reads may carry files. The
// tool path satisfies this by construction; the store check is what keeps a future
// writer from bypassing it.
func TestAppendTranscriptRejectsAttachmentsOnInternalRow(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		role     storepb.QualityAgentMessageRole
		audience storepb.QualityAgentMessageAudience
	}{
		{name: "assistant internal", role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT, audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL},
		{name: "tool owner", role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL, audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER},
		{name: "user owner", role: storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER, audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := validateQualityAgentAttachments(tt.role, tt.audience, []*QualityAgentFile{{ID: 3}})
			require.Error(t, err)
			require.Equal(t, common.Invalid, common.ErrorCode(err))
		})
	}

	files, err := validateQualityAgentAttachments(
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		[]*QualityAgentFile{{ID: 3}},
	)
	require.NoError(t, err)
	require.Len(t, files, 1)
}

// The tool may resolve the same file twice (two names for one id); the message must
// carry it once, in the first position it was named.
func TestAppendTranscriptDedupesRepeatedFile(t *testing.T) {
	t.Parallel()

	files, err := validateQualityAgentAttachments(
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		[]*QualityAgentFile{{ID: 5}, {ID: 6}, {ID: 5}},
	)
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.Equal(t, int64(5), files[0].ID)
	require.Equal(t, int64(6), files[1].ID)
}

// The hard ceiling is the store's own defense; the workspace setting can be lower
// but never raises it.
func TestAppendTranscriptRefusesMoreThanTheAttachmentCeiling(t *testing.T) {
	t.Parallel()

	attachments := make([]*QualityAgentFile, 0, MaxQualityAgentMessageAttachments+1)
	for index := range MaxQualityAgentMessageAttachments + 1 {
		attachments = append(attachments, &QualityAgentFile{ID: int64(index + 1)})
	}
	_, err := validateQualityAgentAttachments(
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		attachments,
	)
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))

	files, err := validateQualityAgentAttachments(
		storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		attachments[:MaxQualityAgentMessageAttachments],
	)
	require.NoError(t, err)
	require.Len(t, files, MaxQualityAgentMessageAttachments)
}

// The page read is one query for every message in it, and it renders a message's
// files in the order the model supplied, skipping files that never became READY.
func TestAttachmentReadOrdersByOrdinal(t *testing.T) {
	t.Parallel()

	require.Contains(t, qualityAgentMessageAttachmentsQuery, "a.message_id = ANY($1)")
	require.Contains(t, qualityAgentMessageAttachmentsQuery, "f.ready_at IS NOT NULL")
	require.Contains(t, qualityAgentMessageAttachmentsQuery, "ORDER BY a.message_id, a.ordinal")
}

// Resolving the delivery tool's file names is scoped to the uploading session, so a
// resource id from another conversation cannot be attached.
func TestListQualityAgentFilesByResourceIDsScopesToTheSession(t *testing.T) {
	t.Parallel()

	require.Contains(t, qualityAgentFileByResourceIDsQuery,
		"session_id = $1 AND resource_id = ANY($2)")
}

// Ready is a one-way lifecycle step; a retried upload must not move the file's age.
func TestMarkQualityAgentFileReadyKeepsTheFirstReadyTime(t *testing.T) {
	t.Parallel()

	require.Contains(t, markQualityAgentFileReadyQuery, "SET ready_at = COALESCE(ready_at, $2)")
	require.Contains(t, markQualityAgentFileReadyQuery, "WHERE id = $1")
}

// The prune list is the only query allowed to delete a file's metadata: a file any
// message references must never be selected, whatever its age.
func TestPruneListExcludesReferencedFiles(t *testing.T) {
	t.Parallel()

	require.Contains(t, qualityAgentFilePruneQuery, "NOT EXISTS")
	require.Contains(t, qualityAgentFilePruneQuery,
		"SELECT 1 FROM quality_agent_message_attachment a WHERE a.file_id = f.id")
}

// The reclaimer locks the candidate before it re-checks the delivery reference: the
// lock is what serializes it against an append, and the delete runs only after the
// check in the same transaction.
func TestReclaimLocksTheRowBeforeReCheckingTheReference(t *testing.T) {
	t.Parallel()

	require.Contains(t, qualityAgentFileReclaimLockQuery, "WHERE id = $1 FOR UPDATE")
	require.Contains(t, qualityAgentFileReclaimReferenceQuery, "SELECT 1 FROM quality_agent_message_attachment WHERE file_id = $1")
	require.Contains(t, qualityAgentFileReclaimDeleteQuery, "DELETE FROM quality_agent_file WHERE id = $1")
}

// A group reply file has no product attachment; its pending file message is the
// only reference, so the prune list and the reclaimer must keep it until that
// outbox row reaches a terminal state.
func TestPendingFileOutboxReferenceKeepsAGroupFile(t *testing.T) {
	t.Parallel()

	require.Contains(t, qualityAgentFilePruneQuery, "quality_agent_outbound_message o")
	require.Contains(t, qualityAgentFilePruneQuery, "o.content = f.resource_id")
	require.Contains(t, qualityAgentFilePruneQuery, "o.kind = $4")
	require.Contains(t, qualityAgentFilePruneQuery, "o.state IN ($5, $6)")
	require.Contains(t, qualityAgentFileReclaimReferenceQuery, "quality_agent_outbound_message o")
	require.Contains(t, qualityAgentFileReclaimReferenceQuery, "JOIN quality_agent_file f ON f.resource_id = o.content")
	require.Contains(t, qualityAgentFileReclaimReferenceQuery, "f.id = $1")
	require.Contains(t, qualityAgentFileReclaimReferenceQuery, "o.kind = $2")
	require.Contains(t, qualityAgentFileReclaimReferenceQuery, "o.state IN ($3, $4)")

	require.Equal(t, []any{
		int16(storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE),
		int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING),
		int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENDING),
	}, qualityAgentFileOutboundReferenceArgs())
}

// The two reclamation windows read different lifecycle ages: an aborted upload dies
// after pendingBefore, an undelivered file after orphanBefore.
func TestPruneListUsesThePendingAndOrphanWindows(t *testing.T) {
	t.Parallel()

	require.Contains(t, qualityAgentFilePruneQuery, "f.ready_at IS NULL AND f.created_at < $1")
	require.Contains(t, qualityAgentFilePruneQuery, "f.ready_at IS NOT NULL AND f.ready_at < $2")
	require.Contains(t, qualityAgentFilePruneQuery, "LIMIT $3")
}

// Download authorization is "an owner-visible assistant message delivers it", not
// "the owner can read the agent" and not "the file is READY".
func TestQualityAgentFileDeliveredRequiresAnOwnerAssistantRow(t *testing.T) {
	t.Parallel()

	require.Contains(t, qualityAgentFileDeliveredQuery, "a.file_id = $1")
	require.Contains(t, qualityAgentFileDeliveredQuery, "m.role = $2")
	require.Contains(t, qualityAgentFileDeliveredQuery, "m.audience = $3")

	args := qualityAgentFileDeliveredArgs(42)
	require.Len(t, args, 3)
	require.Equal(t, int64(42), args[0])
	require.Equal(t, int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT), args[1])
	require.Equal(t, int16(storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER), args[2])
}
