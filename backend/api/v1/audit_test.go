package v1

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/Ranxy/metaxisdata/backend/component/audit"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
)

func TestMarshalAuditMessageRedactsSensitiveFields(t *testing.T) {
	t.Parallel()

	message := &v1pb.LoginRequest{
		Email:    "alice@example.com",
		Password: "super-secret",
	}

	structured, _ := audit.MarshalAuditMessage(message)
	require.NotNil(t, structured)
	require.Equal(t, audit.RedactedValue, structured.GetFields()["password"].GetStringValue())
	require.Equal(t, "alice@example.com", structured.GetFields()["email"].GetStringValue())

	// The OAuth callback request carries the authorization code, which is a
	// credential until redeemed; the ledger must never persist it.
	callback, rawCallback := audit.MarshalAuditMessage(&v1pb.CompleteOAuthRequest{
		Code:  "oauth-code",
		State: "server-state",
	})
	require.NotNil(t, callback)
	require.Equal(t, audit.RedactedValue, rawCallback["code"])
	require.NotContains(t, rawCallback, "oauth-code")
}

// Credential-bearing payloads whose field names are not caught by a substring
// marker must still be redacted before they are persisted.
func TestMarshalAuditMessageRedactsSecrets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		message proto.Message
		assert  func(t *testing.T, raw map[string]any)
	}{
		{
			// CreateAPIKey promises the plaintext ingestion key is returned
			// only once; persisting it in audit_log.response breaks that.
			name:    "create api key response",
			message: &v1pb.CreateAPIKeyResponse{Key: "mt_ingestion_secret"},
			assert: func(t *testing.T, raw map[string]any) {
				require.Equal(t, audit.RedactedValue, raw["key"])
			},
		},
		{
			name: "data source credentials",
			message: &v1pb.DataSource{
				Name:          "instances/i1/dataSources/admin",
				SslCert:       "-----BEGIN CERTIFICATE-----",
				SslKey:        "-----BEGIN PRIVATE KEY-----",
				SshPrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----",
			},
			assert: func(t *testing.T, raw map[string]any) {
				require.Equal(t, audit.RedactedValue, raw["sslCert"])
				require.Equal(t, audit.RedactedValue, raw["sslKey"])
				require.Equal(t, audit.RedactedValue, raw["sshPrivateKey"])
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			structured, raw := audit.MarshalAuditMessage(tc.message)
			require.NotNil(t, structured)
			tc.assert(t, raw)
		})
	}
}

// deviceCode is the polling secret returned by CreateDeviceLogin. The audit
// interceptor records responses too, so it has to be redacted; userCode is what
// the user types and stays readable.
func TestMarshalAuditMessageRedactsTheDeviceLoginSecret(t *testing.T) {
	t.Parallel()

	structured, raw := audit.MarshalAuditMessage(&v1pb.CreateDeviceLoginResponse{
		DeviceCode:              "polling-secret",
		UserCode:                "7Q2X-9M4K",
		VerificationUri:         "https://mx.example.com/device",
		VerificationUriComplete: "https://mx.example.com/device?user_code=7Q2X-9M4K",
	})
	require.NotNil(t, structured)

	require.Equal(t, audit.RedactedValue, raw["deviceCode"])
	require.Equal(t, "7Q2X-9M4K", raw["userCode"])
	require.Equal(t, "https://mx.example.com/device", raw["verificationUri"])
}

// CreateReportShareLink returns the public link token exactly once. The ledger
// records the report it belongs to, never the credential: the field name token
// is what the redactor matches.
func TestMarshalAuditMessageRedactsTheReportShareLinkToken(t *testing.T) {
	t.Parallel()

	structured, raw := audit.MarshalAuditMessage(&v1pb.CreateReportShareLinkResponse{
		Token: "7fJt0Q-public-token",
		Report: &v1pb.Report{
			Name:  "workspaces/ws/reports/abc",
			Title: "Weekly quality",
		},
	})
	require.NotNil(t, structured)
	require.Equal(t, audit.RedactedValue, raw["token"])
	require.NotContains(t, raw, "7fJt0Q-public-token")
	report, ok := raw["report"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "workspaces/ws/reports/abc", report["name"])
}

// The audited OAuth callback must not persist the server-issued state, the
// account-choice provider email claim, the user's email and phone, or the raw
// provider identity the test outcome reports. The authorization code and the
// choice token are redacted by the generic field-name rules.
func TestOAuthAuditRedaction(t *testing.T) {
	t.Parallel()

	t.Run("the callback request state is cleared", func(t *testing.T) {
		t.Parallel()

		original := &v1pb.CompleteOAuthRequest{Code: "oauth-code", State: "server-state"}
		_, raw := audit.MarshalAuditMessage(redactAuditRequest(original))
		require.Equal(t, audit.RedactedValue, raw["code"])
		require.NotEqual(t, "server-state", raw["state"], "the OAuth state must not enter the ledger")
		require.NotContains(t, raw, "oauth-code")
		require.Equal(t, "server-state", original.GetState(), "the handler still receives the original request")
	})

	t.Run("the login user contact and choice email are cleared", func(t *testing.T) {
		t.Parallel()

		original := &v1pb.CompleteOAuthResponse{
			Outcome: &v1pb.CompleteOAuthResponse_Login{Login: &v1pb.OAuthLoginOutcome{
				User:           &v1pb.User{Name: "users/1", Email: "alice@example.com", Phone: "+8613800000000"},
				AccountClaimed: true,
				Redirect:       "/",
				AccountChoice: &v1pb.OAuthAccountChoice{
					Token:         "choice-token",
					ProviderTitle: "Feishu",
					DisplayName:   "Alice",
					Email:         "alice@example.com",
				},
			}},
		}
		_, raw := audit.MarshalAuditMessage(redactAuditResponse(original))
		login, ok := raw["login"].(map[string]any)
		require.True(t, ok)
		require.Equal(t, true, login["accountClaimed"])
		require.Equal(t, "/", login["redirect"])
		user, ok := login["user"].(map[string]any)
		require.True(t, ok)
		require.NotContains(t, user, "email", "the user email must not enter the ledger")
		require.NotContains(t, user, "phone", "the user phone must not enter the ledger")
		choice, ok := login["accountChoice"].(map[string]any)
		require.True(t, ok)
		require.Equal(t, audit.RedactedValue, choice["token"])
		require.NotContains(t, choice, "email", "the provider email claim must not enter the ledger")
		require.Equal(t, "alice@example.com", original.GetLogin().GetAccountChoice().GetEmail(),
			"the handler still returns the original response")
		require.Equal(t, "alice@example.com", original.GetLogin().GetUser().GetEmail(),
			"the handler still returns the original user")
	})

	t.Run("the created account user contact is cleared", func(t *testing.T) {
		t.Parallel()

		original := &v1pb.CreateAccountFromOAuthResponse{
			User:           &v1pb.User{Name: "users/2", Email: "bob@example.com", Phone: "+8613900000000"},
			Redirect:       "/",
			EmailGenerated: false,
		}
		_, raw := audit.MarshalAuditMessage(redactAuditResponse(original))
		user, ok := raw["user"].(map[string]any)
		require.True(t, ok)
		require.NotContains(t, user, "email")
		require.NotContains(t, user, "phone")
		require.Equal(t, "bob@example.com", original.GetUser().GetEmail(),
			"the handler still returns the original user")
	})

	t.Run("the test outcome raw identity is cleared", func(t *testing.T) {
		t.Parallel()

		original := &v1pb.CompleteOAuthResponse{
			Outcome: &v1pb.CompleteOAuthResponse_Test{Test: &v1pb.OAuthTestOutcome{
				UserInfo: &v1pb.IdentityProviderUserInfo{
					Identifier:  "ou_1",
					Subject:     "on_1",
					DisplayName: "Alice",
				},
			}},
		}
		_, raw := audit.MarshalAuditMessage(redactAuditResponse(original))
		test, ok := raw["test"].(map[string]any)
		require.True(t, ok)
		require.NotContains(t, test, "userInfo", "raw provider identifiers must not enter the ledger")
		require.NotNil(t, original.GetTest().GetUserInfo(), "the handler still returns the original response")
	})
}

func TestIsSensitiveAuditField(t *testing.T) {
	t.Parallel()

	for _, field := range []string{"key", "sslKey", "sslCert", "passwd", "pwd", "bearer", "jwt", "session", "password", "apiKey", "accessKeyId", "sshPrivateKey", "deviceCode", "device_code", "requestBody", "responseBody", "endpoint"} {
		require.True(t, audit.IsSensitiveAuditField(field), "expected %q to be redacted", field)
	}
	for _, field := range []string{"email", "name", "host", "port", "description", "userCode"} {
		require.False(t, audit.IsSensitiveAuditField(field), "expected %q to be kept", field)
	}
	// The marker list redacts anything whose name contains "password" or
	// "session", which is why the flag an email-claimed OAuth login reports is
	// named accountClaimed: renaming it after either of them would erase the claim
	// from the ledger.
	require.False(t, audit.IsSensitiveAuditField("accountClaimed"))
	require.True(t, audit.IsSensitiveAuditField("passwordInvalidated"), "the name a password-named flag would have had")
}

func TestIsNilConnectValue(t *testing.T) {
	t.Parallel()

	var typedNilResponse *connect.Response[v1pb.LoginResponse]
	var anyResponse connect.AnyResponse = typedNilResponse

	require.True(t, isNilConnectValue(nil))
	require.True(t, isNilConnectValue(anyResponse))
	require.False(t, isNilConnectValue(connect.NewResponse(&v1pb.LoginResponse{})))
}

// A streaming audit row must carry the origin of the call. This branch used to
// pass an empty peer address, so every audited stream recorded a row with no IP
// at all — invisible today because the only streaming RPC is not audited, and a
// silent loss the moment one is.
func TestStreamingAuditMetadataCarriesThePeerAddress(t *testing.T) {
	t.Parallel()

	metadata := streamingRequestMetadata(&fakeStreamingConn{procedure: "/p", peerAddr: "203.0.113.5:4040"}, nil)
	require.Equal(t, "203.0.113.5", metadata.GetIp())
}

// receiveStreamingConn is the minimum a server-streaming call does before the
// service method runs: it receives the one request message off the wire.
type receiveStreamingConn struct {
	fakeStreamingConn
	message proto.Message
}

func (c *receiveStreamingConn) Receive(message any) error {
	target, ok := message.(proto.Message)
	if !ok {
		return connect.NewError(connect.CodeInternal, nil)
	}
	proto.Merge(target, c.message)
	return nil
}

// The audit interceptor wraps the handler connection, so the request message the
// service method receives is the same one the audit row sees. This pins the
// capture: without it a streamed export row says a download happened but not what
// was selected.
func TestRecordingStreamingConnCapturesTheRequest(t *testing.T) {
	t.Parallel()

	recorder := audit.NewStreamRecorder()
	conn := &recordingStreamingHandlerConn{
		StreamingHandlerConn: &receiveStreamingConn{
			fakeStreamingConn: fakeStreamingConn{procedure: "/p"},
			message:           &v1pb.ExportQualityExecutionsRequest{Parent: "workspaces/-", MaxRows: 25},
		},
		recorder: recorder,
	}

	var received v1pb.ExportQualityExecutionsRequest
	require.NoError(t, conn.Receive(&received))
	require.Equal(t, "workspaces/-", received.GetParent())

	request, ok := recorder.Request().(*v1pb.ExportQualityExecutionsRequest)
	require.True(t, ok)
	require.Equal(t, "workspaces/-", request.GetParent())
	require.Equal(t, int32(25), request.GetMaxRows())
}

// A handler reports its outcome through the context the interceptor installed;
// the recorder keeps it for the audit row.
func TestStreamingAuditKeepsTheHandlerResult(t *testing.T) {
	t.Parallel()

	recorder := audit.NewStreamRecorder()
	ctx := audit.WithStreamRecorder(t.Context(), recorder)
	conn := &recordingStreamingHandlerConn{
		StreamingHandlerConn: &receiveStreamingConn{
			fakeStreamingConn: fakeStreamingConn{procedure: "/p"},
			message:           &v1pb.ExportQualityExecutionsRequest{Parent: "workspaces/-"},
		},
		recorder: recorder,
	}

	handler := func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		var request v1pb.ExportQualityExecutionsRequest
		if err := conn.Receive(&request); err != nil {
			return err
		}
		audit.RecordStreamResult(ctx, map[string]any{"exportedRows": int64(41), "maxRows": int64(100000)})
		return nil
	}

	require.NoError(t, handler(ctx, conn))
	require.Equal(t, int64(41), recorder.Result()["exportedRows"])
	require.Equal(t, int64(100000), recorder.Result()["maxRows"])
}

// A connection whose receive failed has no request to record; the audit row must
// still be written, just without a request payload.
func TestRecordingStreamingConnDoesNotRecordAFailedReceive(t *testing.T) {
	t.Parallel()

	recorder := audit.NewStreamRecorder()
	conn := &recordingStreamingHandlerConn{
		StreamingHandlerConn: &failingStreamingConn{},
		recorder:             recorder,
	}

	var received v1pb.ExportQualityExecutionsRequest
	require.Error(t, conn.Receive(&received))
	require.Nil(t, recorder.Request())
}

// failingStreamingConn is a handler connection whose receive always fails.
type failingStreamingConn struct {
	fakeStreamingConn
}

func (*failingStreamingConn) Receive(_ any) error {
	return connect.NewError(connect.CodeCanceled, nil)
}

func TestRedactAuditResponseKeepsProseOutOfTheLedger(t *testing.T) {
	t.Parallel()

	message := &v1pb.QualityAgentSessionMessage{
		Name:      "workspaces/ws/qualityAgentSessions/s/messages/1",
		Seq:       1,
		Content:   "customer secret pasted into the chat",
		Reasoning: "the model's private reasoning",
		ToolCalls: []*v1pb.QualityToolCall{
			{Id: "call-1", Name: "get_scope_summary", Arguments: `{"secret":"x"}`},
		},
	}
	redacted, ok := redactAuditResponse(message).(*v1pb.QualityAgentSessionMessage)
	require.True(t, ok)
	require.Empty(t, redacted.GetContent())
	require.Empty(t, redacted.GetReasoning())
	require.Empty(t, redacted.GetToolCalls())
	require.Equal(t, "customer secret pasted into the chat", message.GetContent(), "the response returned to the client is not mutated")

	list := &v1pb.ListQualityAgentSessionMessagesResponse{
		QualityAgentSessionMessages: []*v1pb.QualityAgentSessionMessage{message},
	}
	redactedList, ok := redactAuditResponse(list).(*v1pb.ListQualityAgentSessionMessagesResponse)
	require.True(t, ok)
	require.Empty(t, redactedList.GetQualityAgentSessionMessages()[0].GetContent())
	require.Empty(t, redactedList.GetQualityAgentSessionMessages()[0].GetReasoning())
}
