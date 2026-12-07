package v1

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/audit"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestShouldSkipAuditHonorsValidateOnly(t *testing.T) {
	t.Parallel()

	require.False(t, shouldSkipAudit(nil))
	require.False(t, shouldSkipAudit(&v1pb.CreateInstanceRequest{}))
	require.True(t, shouldSkipAudit(&v1pb.CreateInstanceRequest{ValidateOnly: true}))
	// Messages without the field must never be skipped.
	require.False(t, shouldSkipAudit(&v1pb.UpdateInstanceRequest{}))
	require.False(t, shouldSkipAudit(&v1pb.GetInstanceRequest{}))
}

func TestResolveParentPrefersTheRequestThenTheResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		request       map[string]any
		response      map[string]any
		defaultParent string
		want          string
	}{
		{"request parent", map[string]any{"parent": "instances/i1"}, nil, "workspaces/ws", "instances/i1"},
		{"response parent", nil, map[string]any{"parent": "instances/i1"}, "workspaces/ws", "instances/i1"},
		{"request wins over response", map[string]any{"parent": "instances/i1"}, map[string]any{"parent": "instances/i2"}, "workspaces/ws", "instances/i1"},
		{"wildcard request parent falls back", map[string]any{"parent": "workspaces/-"}, nil, "workspaces/ws", "workspaces/ws"},
		{"wildcard response parent falls back", nil, map[string]any{"parent": "workspaces/-"}, "workspaces/ws", "workspaces/ws"},
		{"default", nil, nil, "workspaces/ws", "workspaces/ws"},
		{"non-string parent falls back", map[string]any{"parent": map[string]any{}}, nil, "workspaces/ws", "workspaces/ws"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, audit.ResolveParent(tt.defaultParent, tt.request, tt.response))
		})
	}
}

func TestResolveResourcePrefersTheResponseName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		request  map[string]any
		response map[string]any
		want     string
	}{
		{"response name", map[string]any{"name": "instances/i1"}, map[string]any{"name": "instances/i2"}, "instances/i2"},
		{"response user name", nil, map[string]any{"user": map[string]any{"name": "users/1"}}, "users/1"},
		{"request name", map[string]any{"name": "instances/i1"}, nil, "instances/i1"},
		{"request user name", map[string]any{"user": map[string]any{"name": "users/2"}}, nil, "users/2"},
		{"response user email", nil, map[string]any{"user": map[string]any{"email": "a@example.com"}}, "a@example.com"},
		{"request email", map[string]any{"email": "b@example.com"}, nil, "b@example.com"},
		{"nested user is not an object", nil, map[string]any{"user": "not-an-object"}, ""},
		{"nothing", nil, nil, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, audit.ResolveResource(tt.request, tt.response))
		})
	}
}

func TestResolveActorPrefersTheAuthenticatedUser(t *testing.T) {
	t.Parallel()

	require.Equal(t, "", audit.ResolveActor(context.Background(), nil, nil))
	// An anonymous request controls these fields, so they must not become the
	// ledger's actor; the source address and the request detail carry the facts.
	require.Equal(t, "", audit.ResolveActor(context.Background(), map[string]any{
		"user": map[string]any{"name": "users/7"},
	}, nil))
	require.Equal(t, "", audit.ResolveActor(context.Background(), map[string]any{
		"email": "c@example.com",
	}, nil))

	// The authenticated user must win over request/response fields, which a
	// caller controls.
	ctx := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: 42})
	require.Equal(t, common.FormatUserUID(42), audit.ResolveActor(ctx, map[string]any{
		"user": map[string]any{"name": "users/999"},
	}, map[string]any{"name": "users/998"}))
}

func TestMapSeveritySeparatesClientAndServerErrors(t *testing.T) {
	t.Parallel()

	require.Equal(t, storepb.AuditLogSeverity_INFO, audit.MapSeverity(nil))
	// CodeCanceled is a client walking away from a stream, not a server failure:
	// a large download a user closes must not add an error row per attempt.
	for _, code := range []connect.Code{
		connect.CodeUnauthenticated,
		connect.CodePermissionDenied,
		connect.CodeInvalidArgument,
		connect.CodeNotFound,
		connect.CodeAlreadyExists,
		connect.CodeCanceled,
	} {
		require.Equalf(t, storepb.AuditLogSeverity_WARNING, audit.MapSeverity(connect.NewError(code, errors.New("nope"))), "code %v", code)
	}
	for _, code := range []connect.Code{
		connect.CodeInternal,
		connect.CodeUnknown,
		connect.CodeUnavailable,
		connect.CodeDeadlineExceeded,
	} {
		require.Equalf(t, storepb.AuditLogSeverity_ERROR, audit.MapSeverity(connect.NewError(code, errors.New("boom"))), "code %v", code)
	}
	require.Equal(t, storepb.AuditLogSeverity_ERROR, audit.MapSeverity(errors.New("plain error")))
}

func TestBuildAuditStatus(t *testing.T) {
	t.Parallel()

	ok := audit.BuildAuditStatus(nil)
	require.Equal(t, "ok", ok.GetMessage())
	require.Equal(t, int32(0), ok.GetCode())

	connectStatus := audit.BuildAuditStatus(connect.NewError(connect.CodeNotFound, errors.New("instance not found")))
	require.Equal(t, int32(connect.CodeNotFound), connectStatus.GetCode())
	require.Equal(t, "instance not found", connectStatus.GetMessage())

	plainStatus := audit.BuildAuditStatus(errors.New("plain failure"))
	require.Equal(t, int32(connect.CodeUnknown), plainStatus.GetCode())
	require.Equal(t, "plain failure", plainStatus.GetMessage())
}

func TestBuildRequestMetadata(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		headers        map[string]string
		peerAddr       string
		trustedProxies []string
		wantIP         string
		wantAgent      string
	}{
		{
			name: "forwarded for is ignored from an untrusted peer", headers: map[string]string{"X-Forwarded-For": " 203.0.113.7 , 10.0.0.1"},
			peerAddr: "10.1.2.3:54321", wantIP: "10.1.2.3",
		},
		{
			// M1: the chain is read from the right, so the entry a trusted proxy
			// appended wins over the one the caller prepended.
			name: "forwarded for is read from the right from a trusted peer", headers: map[string]string{"X-Forwarded-For": " 203.0.113.7 , 10.0.0.1"},
			peerAddr: "10.1.2.3:54321", trustedProxies: []string{"10.1.2.3"}, wantIP: "10.0.0.1",
		},
		{
			name: "forwarded for from a trusted CIDR peer", headers: map[string]string{"X-Forwarded-For": "203.0.113.9"},
			peerAddr: "10.1.2.3:54321", trustedProxies: []string{"10.1.2.0/24"}, wantIP: "203.0.113.9",
		},
		{
			name: "trusted exact ip without a port", headers: map[string]string{"X-Forwarded-For": "203.0.113.7"},
			peerAddr: "10.1.2.3", trustedProxies: []string{"10.1.2.3"}, wantIP: "203.0.113.7",
		},
		{name: "peer address host", peerAddr: "10.1.2.3:54321", wantIP: "10.1.2.3"},
		{name: "peer address without port", peerAddr: "10.1.2.3", wantIP: "10.1.2.3"},
		{name: "user agent", headers: map[string]string{"User-Agent": "curl/8"}, wantAgent: "curl/8"},
		{name: "gateway user agent", headers: map[string]string{"grpcgateway-user-agent": "grpc-go/1"}, wantAgent: "grpc-go/1"},
		{
			// A malformed proxy entry trusts nobody: the peer is then not a
			// configured proxy, so the header it forwards is not evidence.
			name: "malformed trusted-proxy entries trust nobody", headers: map[string]string{"X-Forwarded-For": "203.0.113.9"},
			peerAddr: "10.1.2.3:54321", trustedProxies: []string{"", "10.1.2.0/33"}, wantIP: "10.1.2.3",
		},
		{
			// A configured CIDR that does not contain the peer leaves it untrusted,
			// rather than matching every address.
			name: "a trusted CIDR that does not contain the peer leaves it untrusted", headers: map[string]string{"X-Forwarded-For": "203.0.113.9"},
			peerAddr: "10.1.3.4:54321", trustedProxies: []string{"10.1.2.0/24"}, wantIP: "10.1.3.4",
		},
		{
			// A peer that is not an address cannot match any entry, so a forwarded
			// header cannot choose the recorded address.
			name: "a peer that is not an address is never a trusted proxy", headers: map[string]string{"X-Forwarded-For": "203.0.113.9"},
			peerAddr: "not-an-ip", trustedProxies: []string{"10.1.2.3"}, wantIP: "not-an-ip",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			metadata := audit.BuildRequestMetadata(headerFromMap(tt.headers), tt.peerAddr, tt.trustedProxies)
			require.Equal(t, tt.wantIP, metadata.GetIp())
			require.Equal(t, tt.wantAgent, metadata.GetUserAgent())
		})
	}
}

// Sanitizing a stored payload is what keeps pre-fix audit rows from handing
// plaintext credentials back to a reader.
func TestSanitizeAuditStructRedactsHistoricalPayloads(t *testing.T) {
	t.Parallel()

	payload, err := structpb.NewStruct(map[string]any{
		"key":      "ol_plaintext",
		"password": "hunter2",
		"nested":   map[string]any{"sslKey": "private", "title": "keep me"},
	})
	require.NoError(t, err)

	sanitized := audit.SanitizeAuditStruct(payload)
	raw := sanitized.AsMap()
	require.Equal(t, audit.RedactedValue, raw["key"])
	require.Equal(t, audit.RedactedValue, raw["password"])
	nested, ok := raw["nested"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, audit.RedactedValue, nested["sslKey"])
	require.Equal(t, "keep me", nested["title"])

	require.Nil(t, audit.SanitizeAuditStruct(nil))
}

// headerFromMap builds a real http.Header: Set canonicalizes the keys the same
// way the HTTP server does, which matters for the grpc-gateway fallbacks.
func headerFromMap(values map[string]string) http.Header {
	header := http.Header{}
	for key, value := range values {
		header.Set(key, value)
	}
	return header
}
