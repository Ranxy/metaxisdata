package v1

import (
	"context"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
)

// DownloadQualityAgentFile streams one delivered file's bytes.
//
// The delivery surface (the file rows, the filestore backend and the message
// attachments) lands with the file delivery feature; until it is wired the RPC
// answers Unimplemented rather than pretending the file does not exist.
func (*DataQualityService) DownloadQualityAgentFile(
	_ context.Context,
	_ *connect.Request[v1pb.DownloadQualityAgentFileRequest],
	_ *connect.ServerStream[v1pb.DownloadQualityAgentFileResponse],
) error {
	return connect.NewError(connect.CodeUnimplemented, errors.New("quality agent file download is not available yet"))
}
