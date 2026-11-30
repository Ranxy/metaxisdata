package v1

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// recordingFileChunkSender captures the slices a download would stream.
type recordingFileChunkSender struct {
	chunks []*v1pb.DownloadQualityAgentFileResponse
	err    error
}

func (s *recordingFileChunkSender) Send(chunk *v1pb.DownloadQualityAgentFileResponse) error {
	if s.err != nil {
		return s.err
	}
	s.chunks = append(s.chunks, chunk)
	return nil
}

// document concatenates every slice, the way a client rebuilds the file.
func (s *recordingFileChunkSender) document() []byte {
	document := []byte{}
	for _, chunk := range s.chunks {
		document = append(document, chunk.GetData()...)
	}
	return document
}

// A file name is exactly workspaces/{workspace}/qualityAgentFiles/{file}; anything
// else is InvalidArgument rather than a lookup with a truncated key.
func TestParseQualityAgentFileName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		request       string
		wantWorkspace string
		wantResource  string
		wantErr       bool
	}{
		{
			name:          "a canonical name",
			request:       "workspaces/ws/qualityAgentFiles/f1",
			wantWorkspace: "ws",
			wantResource:  "f1",
		},
		{
			name:          "the wildcard workspace still parses",
			request:       "workspaces/-/qualityAgentFiles/f1",
			wantWorkspace: "-",
			wantResource:  "f1",
		},
		{name: "empty", request: "", wantErr: true},
		{name: "a bare resource id", request: "f1", wantErr: true},
		{name: "the wrong collection", request: "workspaces/ws/qualityAgentSessions/s1", wantErr: true},
		{name: "the wrong prefix", request: "workspace/ws/qualityAgentFiles/f1", wantErr: true},
		{name: "a missing workspace", request: "workspaces//qualityAgentFiles/f1", wantErr: true},
		{name: "a missing resource id", request: "workspaces/ws/qualityAgentFiles/", wantErr: true},
		{name: "a nested path", request: "workspaces/ws/qualityAgentFiles/f1/extra", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			workspace, resource, err := parseQualityAgentFileName(tt.request)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantWorkspace, workspace)
			require.Equal(t, tt.wantResource, resource)
		})
	}
}

// The stream is a sequence of at most 256 KiB slices whose concatenation is the file
// and whose received_bytes is the cumulative count: the last slice always reports the
// exact file size, and every slice but the last is a full chunk.
func TestQualityAgentFileChunking(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		size       int
		wantChunks int
	}{
		{name: "an empty file sends nothing", size: 0, wantChunks: 0},
		{name: "under one chunk", size: 1, wantChunks: 1},
		{name: "exactly one chunk", size: qualityAgentFileChunkBytes, wantChunks: 1},
		{name: "one byte over a chunk", size: qualityAgentFileChunkBytes + 1, wantChunks: 2},
		{name: "several chunks", size: 2*qualityAgentFileChunkBytes + 17, wantChunks: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			payload := bytes.Repeat([]byte{0xab}, tt.size)
			stream := &recordingFileChunkSender{}
			require.NoError(t, streamQualityAgentFile(stream, payload))
			require.Len(t, stream.chunks, tt.wantChunks)
			for i, chunk := range stream.chunks {
				require.LessOrEqual(t, len(chunk.GetData()), qualityAgentFileChunkBytes)
				if i < len(stream.chunks)-1 {
					require.Len(t, chunk.GetData(), qualityAgentFileChunkBytes)
				}
				sent := (i + 1) * qualityAgentFileChunkBytes
				if i == len(stream.chunks)-1 {
					sent = tt.size
				}
				require.Equal(t, int64(sent), chunk.GetReceivedBytes())
			}
			require.Equal(t, payload, stream.document())
		})
	}
}

// A client that walked away ends the stream at the first failed send: the handler
// must not keep writing into a broken stream.
func TestQualityAgentFileStreamStopsOnASendError(t *testing.T) {
	t.Parallel()

	stream := &recordingFileChunkSender{err: errors.New("client went away")}
	err := streamQualityAgentFile(stream, bytes.Repeat([]byte{1}, qualityAgentFileChunkBytes+1))
	require.Error(t, err)
	require.Empty(t, stream.chunks)
}

// The attachment projection carries the resource name the download takes, the display
// fields and create_time; it deliberately exposes no blob key or hash.
func TestConvertQualityAgentFileToV1(t *testing.T) {
	t.Parallel()

	created := time.Unix(1_700_000_000, 0).UTC()
	file := convertQualityAgentFileToV1("ws", &store.QualityAgentFile{
		ResourceID:  "f1",
		DisplayName: "report.csv",
		ContentType: "text/csv",
		SizeBytes:   42,
		BlobKey:     "internal-key",
		CreatedAt:   created,
	})
	require.Equal(t, "workspaces/ws/qualityAgentFiles/f1", file.GetName())
	require.Equal(t, "report.csv", file.GetDisplayName())
	require.Equal(t, "text/csv", file.GetContentType())
	require.Equal(t, int64(42), file.GetSizeBytes())
	require.Equal(t, created, file.GetCreateTime().AsTime())

	require.Nil(t, convertQualityAgentFileToV1("ws", nil))
}

// A message's attachments keep the render order the model supplied, and a message
// without files leaves the proto field absent rather than an empty list.
func TestConvertQualityAgentFilesToV1PreservesOrder(t *testing.T) {
	t.Parallel()

	require.Nil(t, convertQualityAgentFilesToV1("ws", nil))

	files := convertQualityAgentFilesToV1("ws", []*store.QualityAgentFile{
		{ResourceID: "f2", DisplayName: "second.png"},
		{ResourceID: "f1", DisplayName: "first.csv"},
	})
	require.Len(t, files, 2)
	require.Equal(t, "workspaces/ws/qualityAgentFiles/f2", files[0].GetName())
	require.Equal(t, "workspaces/ws/qualityAgentFiles/f1", files[1].GetName())
}

// With no filestore wired the download answers Unavailable before it reads anything:
// an unwired feature is not a missing file, and a client must be able to tell them
// apart. The nil stream is deliberate — the guard runs before the stream is used.
func TestDownloadQualityAgentFileIsUnavailableWithoutAFileStore(t *testing.T) {
	t.Parallel()

	err := (&DataQualityService{}).DownloadQualityAgentFile(context.Background(),
		connect.NewRequest(&v1pb.DownloadQualityAgentFileRequest{Name: "workspaces/ws/qualityAgentFiles/f1"}),
		nil)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeUnavailable, connectErr.Code())
}
