package feishu

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubNetError struct {
	timeout   bool
	temporary bool
}

func (stubNetError) Error() string     { return "stub net error" }
func (e stubNetError) Timeout() bool   { return e.timeout }
func (e stubNetError) Temporary() bool { return e.temporary }

func TestClassifyError(t *testing.T) {
	t.Parallel()
	apiErr := func(code, status int) *APIError {
		return &APIError{Code: code, HTTPStatus: status}
	}
	tests := []struct {
		name      string
		err       error
		want      ErrorKind
		retryable bool
	}{
		{name: "nil", err: nil, want: ErrorKindUnknown, retryable: false},
		{name: "http 429", err: apiErr(0, http.StatusTooManyRequests), want: ErrorKindRateLimited, retryable: true},
		{name: "rate limit code on 400", err: apiErr(99991400, http.StatusBadRequest), want: ErrorKindRateLimited, retryable: true},
		{name: "api rate limit code", err: apiErr(230020, http.StatusBadRequest), want: ErrorKindRateLimited, retryable: true},
		{name: "http 500", err: apiErr(0, http.StatusInternalServerError), want: ErrorKindTransient, retryable: true},
		{name: "http 502 with unknown code", err: apiErr(123456, http.StatusBadGateway), want: ErrorKindTransient, retryable: true},
		{name: "meta writing stopped", err: apiErr(232096, http.StatusBadRequest), want: ErrorKindTransient, retryable: true},
		{name: "hybrid tenant storage error", err: apiErr(234042, http.StatusBadRequest), want: ErrorKindTransient, retryable: true},
		{name: "hybrid tenant oss timeout", err: apiErr(234044, http.StatusBadRequest), want: ErrorKindTransient, retryable: true},
		{name: "dlp", err: apiErr(230028, http.StatusBadRequest), want: ErrorKindDLP, retryable: false},
		{name: "sensitive content", err: apiErr(230022, http.StatusBadRequest), want: ErrorKindDLP, retryable: false},
		{name: "wrapped dlp", err: fmt.Errorf("send: %w", apiErr(230028, http.StatusBadRequest)), want: ErrorKindDLP, retryable: false},
		{name: "group settings forbid", err: apiErr(230018, http.StatusBadRequest), want: ErrorKindPermission, retryable: false},
		{name: "send permission denied", err: apiErr(230035, http.StatusBadRequest), want: ErrorKindPermission, retryable: false},
		{name: "encrypted chat", err: apiErr(230075, http.StatusBadRequest), want: ErrorKindPermission, retryable: false},
		{name: "bot not in chat", err: apiErr(230002, http.StatusBadRequest), want: ErrorKindPermission, retryable: false},
		{name: "user outside availability scope", err: apiErr(230013, http.StatusBadRequest), want: ErrorKindPermission, retryable: false},
		{name: "missing scope code", err: apiErr(99991672, http.StatusBadRequest), want: ErrorKindPermission, retryable: false},
		{name: "upload unauthorized", err: apiErr(234002, http.StatusUnauthorized), want: ErrorKindPermission, retryable: false},
		{name: "bot capability disabled", err: apiErr(234007, http.StatusBadRequest), want: ErrorKindPermission, retryable: false},
		{name: "file resource not owned by bot", err: apiErr(230017, http.StatusBadRequest), want: ErrorKindPermission, retryable: false},
		{name: "http 401 without code", err: apiErr(0, http.StatusUnauthorized), want: ErrorKindPermission, retryable: false},
		{name: "http 403 without code", err: apiErr(0, http.StatusForbidden), want: ErrorKindPermission, retryable: false},
		{name: "thread unsupported", err: apiErr(230071, http.StatusBadRequest), want: ErrorKindThreadUnsupported, retryable: false},
		{name: "cross tenant dm", err: apiErr(230038, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "invalid open id", err: apiErr(99992351, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "invalid message id", err: apiErr(99992354, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "invalid chat id", err: apiErr(99992356, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "invalid container", err: apiErr(230001, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "content too long", err: apiErr(230025, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "chat dissolved", err: apiErr(232009, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "invalid upload request", err: apiErr(234001, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "file exceeds size limit", err: apiErr(234006, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "empty upload file", err: apiErr(234010, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "file type mismatch", err: apiErr(230055, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "unknown feishu code", err: apiErr(424242, http.StatusBadRequest), want: ErrorKindPermanent, retryable: false},
		{name: "http 400 without code", err: apiErr(0, http.StatusBadRequest), want: ErrorKindInvalid, retryable: false},
		{name: "http 404 without code", err: apiErr(0, http.StatusNotFound), want: ErrorKindPermanent, retryable: false},
		{name: "http 200 without code", err: apiErr(0, http.StatusOK), want: ErrorKindUnknown, retryable: false},
		{name: "context deadline", err: context.DeadlineExceeded, want: ErrorKindTransient, retryable: true},
		{name: "wrapped context canceled", err: fmt.Errorf("send: %w", context.Canceled), want: ErrorKindTransient, retryable: true},
		{name: "truncated response", err: io.ErrUnexpectedEOF, want: ErrorKindTransient, retryable: true},
		{name: "empty response", err: io.EOF, want: ErrorKindTransient, retryable: true},
		{name: "net timeout", err: stubNetError{timeout: true}, want: ErrorKindTransient, retryable: true},
		{name: "net temporary", err: stubNetError{temporary: true}, want: ErrorKindTransient, retryable: true},
		{name: "url timeout", err: &url.Error{Op: "Post", URL: "https://open.feishu.cn", Err: stubNetError{timeout: true}}, want: ErrorKindTransient, retryable: true},
		{name: "generic transport error", err: &url.Error{Op: "Post", URL: "https://open.feishu.cn", Err: errors.New("connection refused")}, want: ErrorKindUnknown, retryable: false},
		{name: "unknown error", err: errors.New("boom"), want: ErrorKindUnknown, retryable: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, ClassifyError(test.err))
			assert.Equal(t, test.retryable, IsRetryable(test.err))
		})
	}
}

func TestRetryAfter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want time.Duration
	}{
		{name: "api error", err: &APIError{Code: 99991400, RetryAfter: 3 * time.Second}, want: 3 * time.Second},
		{name: "wrapped api error", err: fmt.Errorf("send: %w", &APIError{RetryAfter: 2 * time.Second}), want: 2 * time.Second},
		{name: "no retry after", err: &APIError{Code: 230028}, want: 0},
		{name: "negative retry after", err: &APIError{RetryAfter: -time.Second}, want: 0},
		{name: "nil", err: nil, want: 0},
		{name: "other error", err: errors.New("boom"), want: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, RetryAfter(test.err))
		})
	}
}

func TestAPIErrorString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		err      *APIError
		contains []string
	}{
		{
			name:     "code and status",
			err:      &APIError{Code: 230028, Msg: "content blocked", HTTPStatus: http.StatusBadRequest},
			contains: []string{"230028", "content blocked", "400"},
		},
		{name: "code only", err: &APIError{Code: 230071, Msg: "thread unsupported"}, contains: []string{"230071", "thread unsupported"}},
		{name: "status only", err: &APIError{HTTPStatus: http.StatusBadGateway}, contains: []string{"502", "Bad Gateway"}},
		{name: "status text fallback", err: &APIError{Code: 1, HTTPStatus: http.StatusBadRequest}, contains: []string{"code=1", "Bad Request"}},
		{name: "empty", err: &APIError{}, contains: []string{"unknown API error"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			message := test.err.Error()
			for _, fragment := range test.contains {
				assert.Contains(t, message, fragment)
			}
		})
	}
}

func TestRetryAfterFromHeader(t *testing.T) {
	t.Parallel()
	now := time.Unix(1797748777, 0).UTC()
	headers := func(pairs ...string) http.Header {
		header := http.Header{}
		for index := 0; index+1 < len(pairs); index += 2 {
			header.Set(pairs[index], pairs[index+1])
		}
		return header
	}
	tests := []struct {
		name   string
		header http.Header
		want   time.Duration
	}{
		{name: "no headers", header: http.Header{}, want: 0},
		{name: "retry-after seconds", header: headers("Retry-After", "7"), want: 7 * time.Second},
		{name: "retry-after fractional", header: headers("Retry-After", "1.5"), want: 1500 * time.Millisecond},
		{name: "retry-after http date", header: headers("Retry-After", now.Add(5*time.Second).Format(http.TimeFormat)), want: 5 * time.Second},
		{name: "retry-after past date", header: headers("Retry-After", now.Add(-5*time.Second).Format(http.TimeFormat)), want: 0},
		{name: "retry-after garbage", header: headers("Retry-After", "soon"), want: 0},
		{name: "rate limit reset seconds", header: headers("x-ogw-ratelimit-reset", "3"), want: 3 * time.Second},
		{name: "rate limit reset fractional", header: headers("x-ogw-ratelimit-reset", "2.5"), want: 2500 * time.Millisecond},
		{name: "rate limit reset epoch seconds", header: headers("x-ogw-ratelimit-reset", "1797748787"), want: 10 * time.Second},
		{name: "rate limit reset epoch milliseconds", header: headers("x-ogw-ratelimit-reset", "1797748787000"), want: 10 * time.Second},
		{name: "rate limit reset in the past", header: headers("x-ogw-ratelimit-reset", "1797748770"), want: 0},
		{name: "rate limit reset zero", header: headers("x-ogw-ratelimit-reset", "0"), want: 0},
		{name: "rate limit reset garbage", header: headers("x-ogw-ratelimit-reset", "later"), want: 0},
		{name: "longer of both", header: headers("Retry-After", "2", "x-ogw-ratelimit-reset", "5"), want: 5 * time.Second},
		{name: "retry-after is longer", header: headers("Retry-After", "8", "x-ogw-ratelimit-reset", "3"), want: 8 * time.Second},
		{name: "header name case", header: headers("X-OGW-RATELIMIT-RESET", "4"), want: 4 * time.Second},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, retryAfterFromHeader(test.header, now))
		})
	}
}

func TestClassifyErrorKeepsWrappedAPIError(t *testing.T) {
	t.Parallel()
	wrapped := fmt.Errorf("resolve bot open id: %w", &APIError{Code: 99991400, HTTPStatus: http.StatusTooManyRequests, RetryAfter: time.Second})
	require.Error(t, wrapped)
	assert.Equal(t, ErrorKindRateLimited, ClassifyError(wrapped))
	assert.True(t, IsRetryable(wrapped))
	assert.Equal(t, time.Second, RetryAfter(wrapped))
	assert.True(t, strings.Contains(wrapped.Error(), "99991400"))
}
