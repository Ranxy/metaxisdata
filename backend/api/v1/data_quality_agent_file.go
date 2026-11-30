package v1

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	clog "github.com/Ranxy/metaxisdata/backend/common/log"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// qualityAgentFileChunkBytes is the largest slice one download response carries,
// matching the CSV export chunk so a streamed file behaves the same everywhere.
const qualityAgentFileChunkBytes = 256 << 10

// DownloadQualityAgentFile streams one delivered file's bytes. Only the agent's
// owner and workspace administrators may call it, and only once an owner-visible
// message attaches the file; every other case is NotFound, so a caller who may not
// read the file cannot tell whether it exists. The download is a read and is not
// audited.
func (s *DataQualityService) DownloadQualityAgentFile(
	ctx context.Context,
	req *connect.Request[v1pb.DownloadQualityAgentFileRequest],
	stream *connect.ServerStream[v1pb.DownloadQualityAgentFileResponse],
) error {
	// Without a registered filestore nothing can serve bytes, and this is a wiring
	// state of the server, not a fact about the file.
	if s.fileStore == nil {
		return connect.NewError(connect.CodeUnavailable, errors.New("file storage is not configured"))
	}
	workspaceID, resourceID, err := parseQualityAgentFileName(req.Msg.GetName())
	if err != nil {
		return connectErrorInvalid("%v", err)
	}
	workspaceID, err = s.canonicalAgentWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	if err := s.validateResourceWorkspace(ctx, workspaceID); err != nil {
		return err
	}
	file, err := s.store.GetQualityAgentFileByResourceID(ctx, resourceID)
	if err != nil {
		if common.ErrorCode(err) != common.NotFound {
			return err
		}
		return qualityAgentFileNotFound(resourceID)
	}
	// The name's workspace and the row's workspace must agree. They do on a
	// single-workspace server, but resolving by a globally unique id must not become
	// a cross-workspace read if the row and the address ever disagree.
	if file.WorkspaceID != workspaceID {
		return qualityAgentFileNotFound(resourceID)
	}
	// Ownership is checked before the file's state so a non-owner never learns
	// whether the row exists, is still being stored or was ever delivered.
	allowed, err := s.callerCanReadQualityAgent(ctx, file.AgentID)
	if err != nil {
		return err
	}
	if !allowed {
		return qualityAgentFileNotFound(resourceID)
	}
	if file.ReadyAt == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the file is still being stored"))
	}
	delivered, err := s.store.QualityAgentFileIsDelivered(ctx, file.ID)
	if err != nil {
		return err
	}
	if !delivered {
		return qualityAgentFileNotFound(resourceID)
	}
	data, err := s.qualityAgentFileBytes(ctx, file)
	if err != nil {
		return err
	}
	return streamQualityAgentFile(stream, data)
}

// qualityAgentFileNotFound is the one reply a caller gets for a missing, foreign or
// undelivered file: the three are deliberately indistinguishable.
func qualityAgentFileNotFound(resourceID string) error {
	return connect.NewError(connect.CodeNotFound, errors.Errorf("quality agent file %q not found", resourceID))
}

// parseQualityAgentFileName parses workspaces/{workspace}/qualityAgentFiles/{file}.
func parseQualityAgentFileName(name string) (workspaceID, resourceID string, err error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, common.QualityAgentFilePrefix)
	if err != nil {
		return "", "", errors.Wrap(err, "invalid quality agent file name")
	}
	return tokens[0], tokens[1], nil
}

// qualityAgentFileBytes reads one file's bytes through the backend its row names. A
// missing or corrupt blob is Internal and never NotFound: the caller already proved
// it may read the file, and a broken deployment must not look like a vanished file.
func (s *DataQualityService) qualityAgentFileBytes(ctx context.Context, file *store.QualityAgentFile) ([]byte, error) {
	backend, err := s.fileStore.For(file.BlobStore)
	if err != nil {
		slog.Error("Failed to resolve the quality agent file's storage backend",
			slog.Int64("fileID", file.ID), clog.WithError(err))
		return nil, connect.NewError(connect.CodeInternal, errors.New("the file storage backend is not available"))
	}
	data, err := backend.Get(ctx, file.BlobKey)
	if err != nil {
		slog.Error("Failed to read the quality agent file's bytes",
			slog.Int64("fileID", file.ID), clog.WithError(err))
		return nil, connect.NewError(connect.CodeInternal, errors.New("the file's bytes could not be read"))
	}
	if int64(len(data)) != file.SizeBytes {
		slog.Error("The stored quality agent file does not match its recorded size",
			slog.Int64("fileID", file.ID),
			slog.Int64("sizeBytes", file.SizeBytes),
			slog.Int("storedBytes", len(data)))
		return nil, connect.NewError(connect.CodeInternal, errors.New("the stored file is corrupt"))
	}
	return data, nil
}

// qualityAgentFileChunkSender is the part of the download stream the handler uses; a
// pointer to connect.ServerStream implements it.
type qualityAgentFileChunkSender interface {
	Send(*v1pb.DownloadQualityAgentFileResponse) error
}

// streamQualityAgentFile sends data in slices of at most qualityAgentFileChunkBytes;
// received_bytes is the cumulative count, so the last slice carries the file size.
// The document is the concatenation of every slice, and a slice may split a
// multi-byte sequence.
func streamQualityAgentFile(stream qualityAgentFileChunkSender, data []byte) error {
	for offset := 0; offset < len(data); offset += qualityAgentFileChunkBytes {
		end := min(offset+qualityAgentFileChunkBytes, len(data))
		if err := stream.Send(&v1pb.DownloadQualityAgentFileResponse{
			Data:          data[offset:end],
			ReceivedBytes: int64(end),
		}); err != nil {
			return err
		}
	}
	return nil
}

// convertQualityAgentFileToV1 renders one delivered file's metadata projection. The
// bytes stay behind DownloadQualityAgentFile.
func convertQualityAgentFileToV1(workspaceID string, file *store.QualityAgentFile) *v1pb.QualityAgentFile {
	if file == nil {
		return nil
	}
	return &v1pb.QualityAgentFile{
		Name:        common.FormatQualityAgentFile(workspaceID, file.ResourceID),
		DisplayName: file.DisplayName,
		ContentType: file.ContentType,
		SizeBytes:   file.SizeBytes,
		CreateTime:  timestamppb.New(file.CreatedAt),
	}
}

// convertQualityAgentFilesToV1 renders one message's delivered files in render order.
// No files stays nil so the proto field is absent rather than an empty list.
func convertQualityAgentFilesToV1(workspaceID string, files []*store.QualityAgentFile) []*v1pb.QualityAgentFile {
	if len(files) == 0 {
		return nil
	}
	converted := make([]*v1pb.QualityAgentFile, 0, len(files))
	for _, file := range files {
		converted = append(converted, convertQualityAgentFileToV1(workspaceID, file))
	}
	return converted
}

// qualityAgentMessageAttachments loads the delivered files of one page of messages in
// a single read keyed by message id. An empty page costs no query.
func (s *DataQualityService) qualityAgentMessageAttachments(ctx context.Context, messages []*store.QualityAgentTranscriptMessage) (map[int64][]*store.QualityAgentFile, error) {
	ids := make([]int64, 0, len(messages))
	for _, message := range messages {
		if message != nil && message.ID > 0 {
			ids = append(ids, message.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	attachments, err := s.store.ListQualityAgentMessageAttachments(ctx, ids)
	if err != nil {
		return nil, err
	}
	return attachments, nil
}
