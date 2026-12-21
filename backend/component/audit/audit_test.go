package audit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
)

// auditMarshal renders one message exactly as the interceptor does.
func auditMarshal(t *testing.T, message proto.Message) (*structpb.Struct, map[string]any) {
	t.Helper()
	structured, raw := MarshalAuditMessage(message)
	require.NotNil(t, structured)
	return structured, raw
}

// A numeric output budget is a setting, not a credential: the generic "token"
// marker must not hide it from the audit ledger.
func TestMaxOutputTokensIsNotASensitiveAuditField(t *testing.T) {
	t.Parallel()

	for _, field := range []string{"maxOutputTokens", "max_output_tokens"} {
		require.False(t, IsSensitiveAuditField(field), "expected %q to stay visible", field)
		raw := map[string]any{field: 4096}
		SanitizeAuditValue(raw)
		require.Equal(t, 4096, raw[field], "expected %q to stay visible", field)
	}
}

// The OAuth2 authorization-code flow carries its credentials under both
// camelCase protojson names and snake_case form names. Either spelling must be
// redacted before an audit row is persisted.
func TestSensitiveAuditFieldsAreRedacted(t *testing.T) {
	t.Parallel()

	for _, field := range []string{
		"codeVerifier", "code_verifier",
		"clientSecret", "client_secret",
		"authorizationCode", "authorizationcode", "authorization_code",
		"deviceCode", "password", "sslca", "ssl_ca",
		"requestBody", "request_body", "responseBody", "response_body",
		"htmlContent", "html_content",
		"messageBody", "message_body", "answers",
		"quote", "quotedText", "quoted_text",
		"appSecret", "app_secret", "linkCommand", "link_command",
	} {
		raw := map[string]any{
			"name":   "instances/i1",
			field:    "credential-value",
			"nested": map[string]any{field: "credential-value"},
		}
		SanitizeAuditValue(raw)

		require.True(t, IsSensitiveAuditField(field), "expected %q to be sensitive", field)
		require.Equal(t, RedactedValue, raw[field], "expected %q to be redacted", field)
		nested, ok := raw["nested"].(map[string]any)
		require.True(t, ok)
		require.Equal(t, RedactedValue, nested[field], "expected nested %q to be redacted", field)
		require.Equal(t, "instances/i1", raw["name"])
	}
}

// ExportQualityReport is audited as a bulk read, but the report body is derived
// from failed-sample data and must never enter the permanent ledger. The field
// name is the contract the redaction list is keyed on.
func TestMarshalAuditMessageRedactsReportHTML(t *testing.T) {
	t.Parallel()

	message := &v1pb.ExportQualityReportResponse{
		FileName:    "quality-report-2026-10-31.html",
		HtmlContent: "<html><body><td>ssn 123-45-6789</td></body></html>",
	}
	structured, raw := auditMarshal(t, message)
	require.Equal(t, RedactedValue, structured.GetFields()["htmlContent"].GetStringValue())
	require.Equal(t, RedactedValue, raw["htmlContent"])
	require.NotContains(t, fmt.Sprint(structured), "123-45-6789")
	require.Equal(t, "quality-report-2026-10-31.html", structured.GetFields()["fileName"].GetStringValue())
}

// A comment's anchor carries a slice of the report document, and the response
// echoes it as quoted_text. The ledger records who commented where, never the
// prose -- neither the comment body nor the quoted report text may be stored, in
// either spelling and at any nesting depth.
func TestMarshalAuditMessageRedactsCommentAnchorText(t *testing.T) {
	t.Parallel()

	const excerpt = "customer_id null rate is twelve percent"
	request := &v1pb.CreateReportCommentRequest{
		Parent:      "workspaces/ws/reports/r1",
		MessageBody: "where does this number come from?",
		Anchor: &v1pb.ReportAnchor{
			Kind:      "markdown",
			Quote:     excerpt,
			SectionId: "md-2-details",
		},
	}
	structured, raw := auditMarshal(t, request)
	require.Equal(t, RedactedValue, raw["messageBody"])
	anchor, ok := raw["anchor"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, RedactedValue, anchor["quote"], "the anchor excerpt is report content")
	require.Equal(t, "md-2-details", anchor["sectionId"], "the location stays visible")
	require.NotContains(t, fmt.Sprint(structured), excerpt)
	require.NotContains(t, fmt.Sprint(structured), "where does this number come from?")

	response := &v1pb.ReportComment{
		Name:        "workspaces/ws/reports/r1/comments/c1",
		MessageBody: "where does this number come from?",
		QuotedText:  excerpt,
		Anchor:      &v1pb.ReportAnchor{Kind: "markdown", Quote: excerpt},
	}
	responseStructured, responseRaw := auditMarshal(t, response)
	require.Equal(t, RedactedValue, responseRaw["quotedText"])
	require.Equal(t, RedactedValue, responseRaw["messageBody"])
	require.NotContains(t, fmt.Sprint(responseStructured), excerpt)
}

// Every string in a payload is bounded, wherever it sits: truncating only the
// top-level fields would leave a nested object or a list free to carry a body
// into a ledger that is never pruned.
func TestMarshalAuditMessageBoundsLongFields(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("a", MaxAuditFieldBytes*4)
	message, err := structpb.NewStruct(map[string]any{
		"title":  long,
		"nested": map[string]any{"title": long},
		"list":   []any{long},
	})
	require.NoError(t, err)

	structured, raw := MarshalAuditMessage(message)
	require.NotNil(t, structured)

	bounded := strings.Repeat("a", MaxAuditFieldBytes) + auditTruncationSuffix
	require.Equal(t, bounded, structured.GetFields()["title"].GetStringValue())
	require.Equal(t, bounded, structured.GetFields()["nested"].GetStructValue().GetFields()["title"].GetStringValue())
	require.Equal(t, bounded, structured.GetFields()["list"].GetListValue().GetValues()[0].GetStringValue())

	// ResolveResource/ResolveActor copy out of this map, so it is bounded too.
	require.Equal(t, bounded, raw["title"])
	nested, ok := raw["nested"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, bounded, nested["title"])
}

// Truncating each field is not enough: a message with many bounded strings still
// serializes over the cap, and the row is replaced by a marker that keeps the
// method, actor and status the interceptor records around it.
func TestMarshalAuditMessageDropsAnOversizedPayload(t *testing.T) {
	t.Parallel()

	fields := make(map[string]any, 64)
	for i := range 64 {
		fields[fmt.Sprintf("field%d", i)] = strings.Repeat("a", MaxAuditFieldBytes)
	}
	message, err := structpb.NewStruct(fields)
	require.NoError(t, err)

	structured, raw := MarshalAuditMessage(message)
	require.NotNil(t, structured)
	require.Contains(t, structured.GetFields()["truncated"].GetStringValue(), "exceeded")
	require.NotContains(t, structured.GetFields(), "field0")
	// The raw map keeps every bounded field: it is what resource and actor are
	// resolved from, and each of them is a single field.
	require.Contains(t, raw, "field0")
}

// BoundAuditStruct is the MCP server's entry point into the same cap: tool
// arguments are attacker-shaped JSON, and a tool call may carry a megabyte of
// SQL into a ledger that is never pruned.
func TestBoundAuditStructBoundsMCPArguments(t *testing.T) {
	t.Parallel()

	require.Nil(t, BoundAuditStruct(nil))

	long := strings.Repeat("s", MaxAuditFieldBytes*2)
	payload, err := structpb.NewStruct(map[string]any{"arguments": map[string]any{"sql": long}})
	require.NoError(t, err)
	bounded := BoundAuditStruct(payload)
	require.Equal(t, strings.Repeat("s", MaxAuditFieldBytes)+auditTruncationSuffix,
		bounded.GetFields()["arguments"].GetStructValue().GetFields()["sql"].GetStringValue())

	// A multi-byte argument must be cut on a rune boundary: half a rune is
	// invalid UTF-8 and would have made BoundAuditStruct hand back the raw,
	// unbounded payload.
	multiByte, err := structpb.NewStruct(map[string]any{"arguments": map[string]any{"sql": strings.Repeat("名", 3000)}})
	require.NoError(t, err)
	sql := BoundAuditStruct(multiByte).GetFields()["arguments"].GetStructValue().GetFields()["sql"].GetStringValue()
	require.True(t, utf8.ValidString(sql))
	require.LessOrEqual(t, len(sql), MaxAuditFieldBytes+len(auditTruncationSuffix))

	arguments := make(map[string]any, 64)
	for i := range 64 {
		arguments[fmt.Sprintf("field%d", i)] = strings.Repeat("s", MaxAuditFieldBytes)
	}
	oversized, err := structpb.NewStruct(map[string]any{"arguments": arguments})
	require.NoError(t, err)
	require.Contains(t, BoundAuditStruct(oversized).GetFields()["truncated"].GetStringValue(), "exceeded")
}

// H6/M17: the User-Agent is client-chosen and had no bound of its own, so it was
// the same ledger bomb through a different door.
func TestBuildRequestMetadataTruncatesUserAgent(t *testing.T) {
	t.Parallel()

	header := http.Header{}
	header.Set("User-Agent", strings.Repeat("u", MaxUserAgentBytes*8))
	metadata := BuildRequestMetadata(header, "203.0.113.7:1234", nil)
	require.Equal(t, "203.0.113.7", metadata.GetIp())
	require.Equal(t, strings.Repeat("u", MaxUserAgentBytes)+auditTruncationSuffix, metadata.GetUserAgent())

	// The grpc-gateway forwards its own header name when User-Agent is absent.
	gatewayHeader := http.Header{}
	gatewayHeader.Set("grpcgateway-user-agent", strings.Repeat("g", MaxUserAgentBytes*8))
	metadata = BuildRequestMetadata(gatewayHeader, "203.0.113.7:1234", nil)
	require.Equal(t, strings.Repeat("g", MaxUserAgentBytes)+auditTruncationSuffix, metadata.GetUserAgent())

	// A short agent is recorded verbatim.
	shortHeader := http.Header{}
	shortHeader.Set("User-Agent", "curl/8.5.0")
	require.Equal(t, "curl/8.5.0", BuildRequestMetadata(shortHeader, "203.0.113.7:1234", nil).GetUserAgent())

	// A peer address that is not an address is still bounded, so a row stays
	// bounded whatever the transport hands over.
	metadata = BuildRequestMetadata(http.Header{}, strings.Repeat("x", MaxIPBytes*2), nil)
	require.Equal(t, strings.Repeat("x", MaxIPBytes)+auditTruncationSuffix, metadata.GetIp())
}

// M1: X-Forwarded-For is appended to by every hop, so the left end is whatever
// the caller sent and the right end is what the nearest trusted proxy observed.
// Reading it from the right is what keeps a caller from choosing its own audit IP
// and resetting its rate-limit bucket.
func TestClientAddressReadsTheForwardedChainFromTheRight(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		peer           string
		trustedProxies []string
		forwarded      string
		forwardedLines []string
		gatewayPeer    string
		forgedPeer     string
		want           string
	}{
		{
			name: "an untrusted peer is never taken from the header",
			peer: "203.0.113.5:4040",
			// The caller is not a proxy, so the header is not evidence at all.
			forwarded: "1.2.3.4",
			want:      "203.0.113.5",
		},
		{
			// Several header lines keep their order: grpc-gateway appends the peer
			// it saw as another line.
			name:           "several header lines keep their order",
			peer:           "10.0.0.1:5000",
			trustedProxies: []string{"10.0.0.1"},
			forwardedLines: []string{"1.2.3.4, 198.51.100.7", "10.0.0.1"},
			want:           "198.51.100.7",
		},
		{
			// A chain with no address in it is not evidence, so the peer stands.
			name:           "an unparseable chain falls back to the peer",
			peer:           "10.0.0.1:1234",
			trustedProxies: []string{"10.0.0.1"},
			forwarded:      strings.Repeat("1", MaxIPBytes*2),
			want:           "10.0.0.1",
		},
		{
			name:           "a forged leftmost entry is ignored",
			peer:           "10.0.0.1:5000",
			trustedProxies: []string{"10.0.0.1"},
			forwarded:      "1.2.3.4, 198.51.100.7",
			want:           "198.51.100.7",
		},
		{
			name:           "the chain is walked until the first untrusted hop",
			peer:           "10.0.0.1:5000",
			trustedProxies: []string{"10.0.0.0/8"},
			forwarded:      "1.2.3.4, 10.0.0.2, 10.0.0.1",
			want:           "1.2.3.4",
		},
		{
			name:           "a fully trusted chain falls back to its leftmost entry",
			peer:           "10.0.0.1:5000",
			trustedProxies: []string{"10.0.0.0/8"},
			forwarded:      "10.0.0.9, 10.0.0.2",
			want:           "10.0.0.9",
		},
		{
			name:           "an IPv6 chain entry is normalized",
			peer:           "10.0.0.1:5000",
			trustedProxies: []string{"10.0.0.1"},
			forwarded:      "[2001:db8::1]:4321, 10.0.0.1",
			want:           "2001:db8::1",
		},
		{
			name:           "non-address entries are skipped, not recorded",
			peer:           "10.0.0.1:5000",
			trustedProxies: []string{"10.0.0.1"},
			forwarded:      "garbage, 198.51.100.7",
			want:           "198.51.100.7",
		},
		{
			name:        "the REST gateway hop resolves to the outer peer",
			peer:        "127.0.0.1:5555",
			forwarded:   "9.9.9.9, 203.0.113.7",
			gatewayPeer: "203.0.113.7",
			want:        "203.0.113.7",
		},
		{
			name:        "a non-canonical gateway stamp is normalized",
			peer:        "127.0.0.1:5555",
			forwarded:   "2001:0db8:0000::1",
			gatewayPeer: "2001:0db8:0000::1",
			want:        "2001:db8::1",
		},
		{
			name:        "the REST gateway hop then follows the trusted chain",
			peer:        "127.0.0.1:5555",
			forwarded:   "9.9.9.9, 198.51.100.7, 10.0.0.1",
			gatewayPeer: "10.0.0.1",
			trustedProxies: []string{
				"10.0.0.1",
			},
			want: "198.51.100.7",
		},
		{
			// A caller that reaches the Connect handler itself can send the marker
			// header, but not the proof this process would have written for it.
			name:       "a forged stamp without the proof is ignored",
			peer:       "127.0.0.1:5555",
			forwarded:  "8.8.8.8",
			forgedPeer: "8.8.8.8",
			want:       "127.0.0.1",
		},
		{
			name:      "a loopback peer without the marker stays loopback",
			peer:      "127.0.0.1:5555",
			forwarded: "1.2.3.4",
			want:      "127.0.0.1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			header := http.Header{}
			if tc.forwarded != "" {
				header.Set("X-Forwarded-For", tc.forwarded)
			}
			for _, line := range tc.forwardedLines {
				header.Add("X-Forwarded-For", line)
			}
			if tc.gatewayPeer != "" {
				StampGatewayPeer(header, tc.gatewayPeer)
				throughGateway(header)
			}
			if tc.forgedPeer != "" {
				header.Set(GatewayPeerHeader, tc.forgedPeer)
				header.Set(GatewayProofHeader, "not-the-mac-this-process-would-write")
			}
			require.Equal(t, tc.want, ClientAddress(header, tc.peer, tc.trustedProxies))
		})
	}
}

// throughGateway emulates what grpc-gateway does with the stamped headers: it
// strips the "Grpc-Metadata-" prefix, so the Connect handler sees the metadata
// keys the resolver reads.
func throughGateway(header http.Header) {
	header.Set(GatewayPeerHeader, header.Get(gatewayPeerForwardHeader))
	header.Set(GatewayProofHeader, header.Get(gatewayProofForwardHeader))
	header.Del(gatewayPeerForwardHeader)
	header.Del(gatewayProofForwardHeader)
}

// The gateway middleware overwrites rather than appends, so a caller cannot
// smuggle its own value into the marker the resolver reads; the proof is a MAC
// over the stamped address, so moving it under another address does not validate.
func TestStampGatewayPeerOverwritesACallerSuppliedValue(t *testing.T) {
	t.Parallel()

	header := http.Header{}
	header.Set(gatewayPeerForwardHeader, "1.2.3.4")
	header.Set(gatewayProofForwardHeader, "bogus")
	StampGatewayPeer(header, "203.0.113.7:4040")
	require.Equal(t, "203.0.113.7", header.Get(gatewayPeerForwardHeader))
	require.NotEqual(t, "bogus", header.Get(gatewayProofForwardHeader))

	// A missing peer leaves neither header behind, so nothing is believed.
	empty := http.Header{}
	empty.Set(gatewayPeerForwardHeader, "1.2.3.4")
	empty.Set(gatewayProofForwardHeader, "bogus")
	StampGatewayPeer(empty, "")
	require.Empty(t, empty.Get(gatewayPeerForwardHeader))
	require.Empty(t, empty.Get(gatewayProofForwardHeader))

	// Replacing the address while keeping a genuine proof stops it from being
	// believed: the resolver falls back to the loopback peer.
	stamped := http.Header{}
	StampGatewayPeer(stamped, "203.0.113.7:4040")
	throughGateway(stamped)
	forged := http.Header{}
	forged.Set(GatewayPeerHeader, "8.8.8.8")
	forged.Set(GatewayProofHeader, stamped.Get(GatewayProofHeader))
	require.Equal(t, "127.0.0.1", ClientAddress(forged, "127.0.0.1:5555", nil))
}

// A status message is built by a handler out of the request (an address, a
// name), so it is bounded like every other string in the row.
func TestBuildAuditStatusBoundsTheMessage(t *testing.T) {
	t.Parallel()

	require.Equal(t, "ok", BuildAuditStatus(nil).GetMessage())

	long := strings.Repeat("e", MaxAuditFieldBytes*2)
	bounded := strings.Repeat("e", MaxAuditFieldBytes) + auditTruncationSuffix

	connectStatus := BuildAuditStatus(connect.NewError(connect.CodeInvalidArgument, errors.New(long)))
	require.Equal(t, int32(connect.CodeInvalidArgument), connectStatus.GetCode())
	require.Equal(t, bounded, connectStatus.GetMessage())
	require.Equal(t, bounded, BuildAuditStatus(errors.New(long)).GetMessage())
}

// A cut must land between runes. Half a rune is invalid UTF-8, which structpb and
// protojson reject outright, so a byte-wise cut would drop the whole row — an
// anonymous caller could then erase its own audit record with a CJK field or a
// crafted User-Agent header, no body needed.
func TestBoundAuditValuesStayValidUTF8(t *testing.T) {
	t.Parallel()

	// 3000 three-byte runes: MaxAuditFieldBytes lands mid-rune.
	multiByte := strings.Repeat("名", 3000)
	message, err := structpb.NewStruct(map[string]any{"title": multiByte})
	require.NoError(t, err)

	structured, raw := MarshalAuditMessage(message)
	title := structured.GetFields()["title"].GetStringValue()
	require.True(t, utf8.ValidString(title))
	require.LessOrEqual(t, len(title), MaxAuditFieldBytes+len(auditTruncationSuffix))
	require.True(t, strings.HasSuffix(title, auditTruncationSuffix))
	require.True(t, utf8.ValidString(raw["title"].(string)))

	header := http.Header{}
	header.Set("User-Agent", strings.Repeat("名", 100))
	metadata := BuildRequestMetadata(header, "203.0.113.7:1234", nil)
	require.True(t, utf8.ValidString(metadata.GetUserAgent()))
	require.LessOrEqual(t, len(metadata.GetUserAgent()), MaxUserAgentBytes+len(auditTruncationSuffix))

	status := BuildAuditStatus(connect.NewError(connect.CodeInvalidArgument, errors.New(multiByte)))
	require.True(t, utf8.ValidString(status.GetMessage()))

	// The row itself is what CreateAuditLog writes, so it has to serialize.
	encoded, err := protojson.Marshal(&storepb.AuditLog{Request: structured, RequestMetadata: metadata, Status: status})
	require.NoError(t, err)
	require.NotEmpty(t, encoded)
}

// A message the encoder cannot render still leaves a row: the binary protocol
// accepts string fields that are not UTF-8 at all, and a dropped row is worse
// than a row whose detail became a marker.
func TestMarshalAuditMessageMarksAnUnencodablePayload(t *testing.T) {
	t.Parallel()

	message := &v1pb.CreateUserRequest{User: &v1pb.User{Title: string([]byte{0xff, 0xfe, 0xfd})}}
	structured, raw := MarshalAuditMessage(message)
	require.NotNil(t, structured)
	require.Nil(t, raw)
	require.Contains(t, structured.GetFields()["truncated"].GetStringValue(), "could not be encoded")
}

// A client that walks away from a download is not a server failure: the ledger
// records it as a warning, while a real read/write failure stays an error.
func TestMapSeverityTreatsClientCancellationAsWarning(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		context.Canceled,
		fmt.Errorf("stream ended: %w", context.Canceled),
		io.EOF,
		net.ErrClosed,
		connect.NewError(connect.CodeCanceled, errors.New("client canceled")),
	} {
		require.Equalf(t, storepb.AuditLogSeverity_WARNING, MapSeverity(err), "error %v", err)
	}

	require.Equal(t, storepb.AuditLogSeverity_INFO, MapSeverity(nil))
	require.Equal(t, storepb.AuditLogSeverity_ERROR, MapSeverity(errors.New("the store failed")))
	require.Equal(t, storepb.AuditLogSeverity_ERROR,
		MapSeverity(connect.NewError(connect.CodeInternal, errors.New("boom"))))
}
