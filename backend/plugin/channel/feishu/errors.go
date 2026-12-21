package feishu

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrorKind classifies an OpenAPI or transport failure for retry decisions.
type ErrorKind int

const (
	ErrorKindUnknown ErrorKind = iota
	ErrorKindRateLimited
	ErrorKindTransient
	ErrorKindDLP
	ErrorKindPermission
	ErrorKindThreadUnsupported
	ErrorKindInvalid
	ErrorKindPermanent
)

// APIError is a non-success Feishu OpenAPI response.
type APIError struct {
	Code       int
	Msg        string
	HTTPStatus int
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	if e == nil {
		return "feishu: nil APIError"
	}
	message := e.Msg
	if message == "" {
		message = http.StatusText(e.HTTPStatus)
	}
	if message == "" {
		message = "unknown API error"
	}
	switch {
	case e.Code != 0 && e.HTTPStatus != 0:
		return fmt.Sprintf("feishu: code=%d msg=%s (http %d)", e.Code, message, e.HTTPStatus)
	case e.Code != 0:
		return fmt.Sprintf("feishu: code=%d msg=%s", e.Code, message)
	case e.HTTPStatus != 0:
		return fmt.Sprintf("feishu: http %d: %s", e.HTTPStatus, message)
	default:
		return "feishu: " + message
	}
}

// errorKindsByCode maps the error codes B0 and the OpenAPI reference identified.
// An unlisted code is permanent so an unknown rejection is never retried
// forever.
var errorKindsByCode = map[int]ErrorKind{
	99991400: ErrorKindRateLimited,
	230020:   ErrorKindRateLimited,

	232096: ErrorKindTransient, // app metadata writes paused
	234042: ErrorKindTransient, // hybrid tenant storage error
	234044: ErrorKindTransient, // hybrid tenant object storage timeout

	230022: ErrorKindDLP, // sensitive content
	230028: ErrorKindDLP,

	230002:   ErrorKindPermission, // bot not in the chat
	230006:   ErrorKindPermission, // bot capability disabled
	230013:   ErrorKindPermission, // user outside the app's availability scope
	230017:   ErrorKindPermission, // bot is not the file owner
	230018:   ErrorKindPermission, // chat settings forbid the bot from speaking
	230027:   ErrorKindPermission, // missing permission
	230035:   ErrorKindPermission, // send permission denied
	230053:   ErrorKindPermission, // user stopped the bot
	230075:   ErrorKindPermission, // encrypted chat rejects bot messages
	234002:   ErrorKindPermission, // file upload unauthorized
	234007:   ErrorKindPermission, // bot capability disabled
	99991672: ErrorKindPermission, // missing app scope
	99991679: ErrorKindPermission, // missing user scope

	230071: ErrorKindThreadUnsupported,

	230001:   ErrorKindInvalid, // invalid container id
	230025:   ErrorKindInvalid, // content too long
	230029:   ErrorKindInvalid, // user resigned
	230034:   ErrorKindInvalid, // invalid receive_id
	230038:   ErrorKindInvalid, // cross-tenant DM forbidden
	230055:   ErrorKindInvalid, // uploaded file type does not match the message type
	232009:   ErrorKindInvalid, // chat dissolved
	234001:   ErrorKindInvalid, // invalid upload request
	234006:   ErrorKindInvalid, // file exceeds the size limit
	234010:   ErrorKindInvalid, // file size is zero
	99992351: ErrorKindInvalid, // invalid open_id
	99992354: ErrorKindInvalid, // invalid open_message_id
	99992356: ErrorKindInvalid, // invalid open_chat_id
}

func classifyAPIError(apiErr *APIError) ErrorKind {
	if kind, ok := errorKindsByCode[apiErr.Code]; ok {
		return kind
	}
	switch {
	case apiErr.HTTPStatus == http.StatusTooManyRequests:
		return ErrorKindRateLimited
	case apiErr.HTTPStatus >= http.StatusInternalServerError:
		return ErrorKindTransient
	case apiErr.HTTPStatus == http.StatusUnauthorized || apiErr.HTTPStatus == http.StatusForbidden:
		return ErrorKindPermission
	case apiErr.Code != 0:
		return ErrorKindPermanent
	case apiErr.HTTPStatus >= http.StatusOK && apiErr.HTTPStatus < http.StatusMultipleChoices:
		return ErrorKindUnknown
	case apiErr.HTTPStatus == http.StatusBadRequest:
		return ErrorKindInvalid
	case apiErr.HTTPStatus == 0:
		return ErrorKindUnknown
	default:
		return ErrorKindPermanent
	}
}

// ClassifyError classifies an error from this package, including wrapped ones.
// Non-API errors are transient only when they are context deadlines or
// cancellations, a truncated response, or a temporary/timeout transport error.
func ClassifyError(err error) ErrorKind {
	if err == nil {
		return ErrorKindUnknown
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr != nil {
		return classifyAPIError(apiErr)
	}
	if isTransientError(err) {
		return ErrorKindTransient
	}
	return ErrorKindUnknown
}

func isTransientError(err error) bool {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return true
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		// Temporary is deprecated, but it is the only signal separating a transient
		// transport failure from a permanent one.
		return netErr.Timeout() || netErr.Temporary() //nolint:staticcheck // Temporary is deprecated but required here
	}
	return false
}

// IsRetryable reports whether retrying the same operation can succeed.
func IsRetryable(err error) bool {
	kind := ClassifyError(err)
	return kind == ErrorKindRateLimited || kind == ErrorKindTransient
}

// RetryAfter returns the server-requested delay before retrying err, or zero.
func RetryAfter(err error) time.Duration {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr != nil && apiErr.RetryAfter > 0 {
		return apiErr.RetryAfter
	}
	return 0
}

const (
	headerRateLimitReset = "x-ogw-ratelimit-reset"
	epochThreshold       = 1e6
	millisecondThreshold = 1e12
)

// retryAfterFromHeader picks the longer of Retry-After and Feishu's
// x-ogw-ratelimit-reset.
func retryAfterFromHeader(header http.Header, now time.Time) time.Duration {
	var longest time.Duration
	if value := strings.TrimSpace(header.Get("Retry-After")); value != "" {
		if delay, ok := parseRetryAfter(value, now); ok && delay > longest {
			longest = delay
		}
	}
	if value := strings.TrimSpace(header.Get(headerRateLimitReset)); value != "" {
		if delay, ok := parseRateLimitReset(value, now); ok && delay > longest {
			longest = delay
		}
	}
	return longest
}

func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	if seconds, err := strconv.ParseFloat(value, 64); err == nil {
		if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
			return 0, false
		}
		if seconds <= 0 {
			return 0, true
		}
		return time.Duration(seconds * float64(time.Second)), true
	}
	when, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	delay := when.Sub(now)
	if delay < 0 {
		delay = 0
	}
	return delay, true
}

func parseRateLimitReset(value string, now time.Time) (time.Duration, bool) {
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	switch {
	case number > epochThreshold:
		// Large values are Unix epochs: milliseconds when clearly too large for
		// seconds, seconds otherwise.
		var reset time.Time
		if number >= millisecondThreshold {
			reset = time.UnixMilli(int64(number))
		} else {
			reset = time.Unix(int64(number), 0)
		}
		delay := reset.Sub(now)
		if delay < 0 {
			delay = 0
		}
		return delay, true
	case number <= 0:
		return 0, true
	default:
		return time.Duration(number * float64(time.Second)), true
	}
}
