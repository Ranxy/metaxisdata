package channel_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel"
)

type stubNetError struct {
	timeout   bool
	temporary bool
}

func (stubNetError) Error() string     { return "stub net error" }
func (e stubNetError) Timeout() bool   { return e.timeout }
func (e stubNetError) Temporary() bool { return e.temporary }

func TestErrorKindOfClassifiesAdapterAndTransportFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		err       error
		want      channel.ErrorKind
		retryable bool
	}{
		{name: "nil", err: nil, want: channel.ErrorKindUnknown},
		{name: "rate limited", err: &channel.APIError{Kind: channel.ErrorKindRateLimited}, want: channel.ErrorKindRateLimited, retryable: true},
		{name: "transient", err: &channel.APIError{Kind: channel.ErrorKindTransient}, want: channel.ErrorKindTransient, retryable: true},
		{name: "dlp", err: &channel.APIError{Kind: channel.ErrorKindDLP}, want: channel.ErrorKindDLP},
		{name: "permission", err: &channel.APIError{Kind: channel.ErrorKindPermission}, want: channel.ErrorKindPermission},
		{name: "thread unsupported", err: &channel.APIError{Kind: channel.ErrorKindThreadUnsupported}, want: channel.ErrorKindThreadUnsupported},
		{name: "invalid", err: &channel.APIError{Kind: channel.ErrorKindInvalid}, want: channel.ErrorKindInvalid},
		{name: "permanent", err: &channel.APIError{Kind: channel.ErrorKindPermanent}, want: channel.ErrorKindPermanent},
		{name: "chat removed", err: &channel.APIError{Kind: channel.ErrorKindChatRemoved}, want: channel.ErrorKindChatRemoved},
		{name: "chat dissolved", err: &channel.APIError{Kind: channel.ErrorKindChatDissolved}, want: channel.ErrorKindChatDissolved},
		{name: "wrapped dlp", err: fmt.Errorf("send: %w", &channel.APIError{Kind: channel.ErrorKindDLP}), want: channel.ErrorKindDLP},
		{name: "context deadline", err: context.DeadlineExceeded, want: channel.ErrorKindTransient, retryable: true},
		{name: "wrapped context canceled", err: fmt.Errorf("send: %w", context.Canceled), want: channel.ErrorKindTransient, retryable: true},
		{name: "truncated response", err: io.ErrUnexpectedEOF, want: channel.ErrorKindTransient, retryable: true},
		{name: "empty response", err: io.EOF, want: channel.ErrorKindTransient, retryable: true},
		{name: "net timeout", err: stubNetError{timeout: true}, want: channel.ErrorKindTransient, retryable: true},
		{name: "net temporary", err: stubNetError{temporary: true}, want: channel.ErrorKindTransient, retryable: true},
		{name: "url timeout", err: &url.Error{Op: "Post", URL: "https://open.feishu.cn", Err: stubNetError{timeout: true}}, want: channel.ErrorKindTransient, retryable: true},
		{name: "unclassified url error", err: &url.Error{Op: "Post", URL: "https://open.feishu.cn", Err: errors.New("connection refused")}, want: channel.ErrorKindUnknown},
		{name: "unknown error", err: errors.New("boom"), want: channel.ErrorKindUnknown},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, channel.ErrorKindOf(test.err))
			assert.Equal(t, test.retryable, channel.IsRetryable(test.err))
		})
	}
}

func TestRetryAfterReadsTheAdapterHint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want time.Duration
	}{
		{name: "api error", err: &channel.APIError{Kind: channel.ErrorKindRateLimited, RetryAfter: 3 * time.Second}, want: 3 * time.Second},
		{name: "wrapped api error", err: fmt.Errorf("send: %w", &channel.APIError{RetryAfter: 2 * time.Second}), want: 2 * time.Second},
		{name: "no hint", err: &channel.APIError{Kind: channel.ErrorKindRateLimited}, want: 0},
		{name: "negative hint", err: &channel.APIError{RetryAfter: -time.Second}, want: 0},
		{name: "nil", err: nil, want: 0},
		{name: "other error", err: errors.New("boom"), want: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, channel.RetryAfter(test.err))
		})
	}
}

func TestChatUnavailableSeparatesRemovalDissolutionAndRetryableFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		err             error
		wantReason      channel.ErrorKind
		wantUnavailable bool
	}{
		{name: "dissolved", err: &channel.APIError{Kind: channel.ErrorKindChatDissolved}, wantReason: channel.ErrorKindChatDissolved, wantUnavailable: true},
		{name: "wrapped dissolved", err: fmt.Errorf("chat info: %w", &channel.APIError{Kind: channel.ErrorKindChatDissolved}), wantReason: channel.ErrorKindChatDissolved, wantUnavailable: true},
		{name: "explicitly removed", err: &channel.APIError{Kind: channel.ErrorKindChatRemoved}, wantReason: channel.ErrorKindChatRemoved, wantUnavailable: true},
		{name: "invalid chat address is removed", err: &channel.APIError{Kind: channel.ErrorKindInvalid}, wantReason: channel.ErrorKindChatRemoved, wantUnavailable: true},
		{name: "unknown api rejection is removed", err: &channel.APIError{Kind: channel.ErrorKindPermanent}, wantReason: channel.ErrorKindChatRemoved, wantUnavailable: true},
		{name: "permission is retried", err: &channel.APIError{Kind: channel.ErrorKindPermission}, wantReason: channel.ErrorKindUnknown},
		{name: "rate limit is retried", err: &channel.APIError{Kind: channel.ErrorKindRateLimited}, wantReason: channel.ErrorKindUnknown},
		{name: "transient is retried", err: &channel.APIError{Kind: channel.ErrorKindTransient}, wantReason: channel.ErrorKindUnknown},
		{name: "dlp is not a chat outcome", err: &channel.APIError{Kind: channel.ErrorKindDLP}, wantReason: channel.ErrorKindUnknown},
		{name: "thread unsupported is not a chat outcome", err: &channel.APIError{Kind: channel.ErrorKindThreadUnsupported}, wantReason: channel.ErrorKindUnknown},
		{name: "deadline is retried", err: context.DeadlineExceeded, wantReason: channel.ErrorKindUnknown},
		{name: "unclassified transport error is retried", err: errors.New("connection refused"), wantReason: channel.ErrorKindUnknown},
		{name: "nil", err: nil, wantReason: channel.ErrorKindUnknown},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			reason, unavailable := channel.ChatUnavailable(test.err)
			assert.Equal(t, test.wantReason, reason)
			assert.Equal(t, test.wantUnavailable, unavailable)
		})
	}
}

func TestAPIErrorRendersTheProviderDiagnosticText(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  *channel.APIError
		want string
	}{
		{
			name: "code message and status",
			err:  &channel.APIError{Provider: channel.ProviderFeishu, Code: "230028", Message: "sensitive content", HTTPStatus: http.StatusBadRequest},
			want: "feishu: code=230028 msg=sensitive content (http 400)",
		},
		{
			name: "code and message",
			err:  &channel.APIError{Provider: channel.ProviderFeishu, Code: "230028", Message: "sensitive content"},
			want: "feishu: code=230028 msg=sensitive content",
		},
		{
			name: "status falls back to the HTTP text",
			err:  &channel.APIError{Provider: channel.ProviderFeishu, HTTPStatus: http.StatusBadRequest},
			want: "feishu: http 400: Bad Request",
		},
		{
			name: "message only",
			err:  &channel.APIError{Provider: channel.ProviderFeishu, Message: "boom"},
			want: "feishu: boom",
		},
		{
			name: "neutral rejection",
			err:  &channel.APIError{Kind: channel.ErrorKindInvalid, Message: "a send request needs a chat id"},
			want: "channel: a send request needs a chat id",
		},
		{
			name: "empty rejection",
			err:  &channel.APIError{},
			want: "channel: unknown API error",
		},
		{
			name: "nil receiver",
			err:  nil,
			want: "channel: nil APIError",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, test.err.Error())
		})
	}
}

func TestSendRequestValidateAcceptsExactlyOneBody(t *testing.T) {
	t.Parallel()
	card := &channel.CardSpec{Title: "Approval"}
	file := &channel.FileUpload{Name: "report.md", Data: []byte("report")}
	tests := []struct {
		name    string
		request channel.SendRequest
		wantErr bool
	}{
		{name: "text", request: channel.SendRequest{ChatID: "oc_1", Text: "hello"}, wantErr: false},
		{name: "card", request: channel.SendRequest{ChatID: "oc_1", Card: card}, wantErr: false},
		{name: "file", request: channel.SendRequest{ChatID: "oc_1", File: file}, wantErr: false},
		{name: "reply with thread", request: channel.SendRequest{ChatID: "oc_1", ReplyTo: "om_1", InThread: true, Text: "hello"}, wantErr: false},
		{name: "missing chat", request: channel.SendRequest{Text: "hello"}, wantErr: true},
		{name: "blank chat", request: channel.SendRequest{ChatID: "  ", Text: "hello"}, wantErr: true},
		{name: "no body", request: channel.SendRequest{ChatID: "oc_1"}, wantErr: true},
		{name: "text and card", request: channel.SendRequest{ChatID: "oc_1", Text: "hello", Card: card}, wantErr: true},
		{name: "card and file", request: channel.SendRequest{ChatID: "oc_1", Card: card, File: file}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := test.request.Validate()
			if !test.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, channel.ErrorKindInvalid, channel.ErrorKindOf(err))
			assert.False(t, channel.IsRetryable(err))
			assert.Zero(t, channel.RetryAfter(err))
		})
	}
}

func TestCardUpdateValidateRequiresATargetMessage(t *testing.T) {
	t.Parallel()
	valid := channel.CardUpdate{MessageID: "om_1", Card: channel.CardSpec{Title: "Updated"}}
	require.NoError(t, valid.Validate())

	for _, messageID := range []string{"", "  "} {
		err := channel.CardUpdate{MessageID: messageID}.Validate()
		require.Error(t, err)
		assert.Equal(t, channel.ErrorKindInvalid, channel.ErrorKindOf(err))
		assert.False(t, channel.IsRetryable(err))
	}
}
