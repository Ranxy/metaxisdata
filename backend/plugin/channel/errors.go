package channel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// ErrorKind classifies an adapter failure for retry and binding decisions.
type ErrorKind int

const (
	// ErrorKindUnknown means the adapter could not classify the failure.
	ErrorKindUnknown ErrorKind = iota
	// ErrorKindRateLimited means the provider throttled the request.
	ErrorKindRateLimited
	// ErrorKindTransient means retrying the same operation can succeed.
	ErrorKindTransient
	// ErrorKindDLP means the provider refused the content under its data
	// protection policy.
	ErrorKindDLP
	// ErrorKindPermission means the app, bot or user lacks access; a scope or
	// configuration problem must never revoke a binding on its own.
	ErrorKindPermission
	// ErrorKindThreadUnsupported means the target chat cannot hold threads; the
	// caller may retry the same message as a top-level message.
	ErrorKindThreadUnsupported
	// ErrorKindInvalid means the request or its addressing was rejected.
	ErrorKindInvalid
	// ErrorKindPermanent means the provider rejected the operation for a reason
	// that will not change on retry.
	ErrorKindPermanent
	// ErrorKindChatRemoved means the bot is no longer in the chat or the chat id
	// no longer resolves; a binding must be revoked.
	ErrorKindChatRemoved
	// ErrorKindChatDissolved means the chat was dissolved; a binding must be
	// revoked.
	ErrorKindChatDissolved
)

// APIError is a provider API rejection. Adapters classify it into a neutral
// ErrorKind and keep the provider's diagnostic fields so stored failure text
// stays actionable.
type APIError struct {
	// Provider prefixes Error() when set, e.g. "feishu".
	Provider   Provider
	Kind       ErrorKind
	Code       string
	Message    string
	HTTPStatus int
	RetryAfter time.Duration
}

// Error renders the rejection in the provider's established diagnostic shape.
func (e *APIError) Error() string {
	if e == nil {
		return "channel: nil APIError"
	}
	prefix := "channel"
	if e.Provider != "" {
		prefix = string(e.Provider)
	}
	message := e.Message
	if message == "" {
		message = http.StatusText(e.HTTPStatus)
	}
	if message == "" {
		message = "unknown API error"
	}
	switch {
	case e.Code != "" && e.HTTPStatus != 0:
		return fmt.Sprintf("%s: code=%s msg=%s (http %d)", prefix, e.Code, message, e.HTTPStatus)
	case e.Code != "":
		return fmt.Sprintf("%s: code=%s msg=%s", prefix, e.Code, message)
	case e.HTTPStatus != 0:
		return fmt.Sprintf("%s: http %d: %s", prefix, e.HTTPStatus, message)
	default:
		return prefix + ": " + message
	}
}

// ErrorKindOf classifies err, unwrapping it to find the adapter's APIError.
// Transport failures that are provably transient (a context deadline, a
// truncated response, a timeout or temporary network error) are Transient;
// everything else the adapter did not classify is Unknown, so an unknown
// rejection is never retried blindly.
func ErrorKindOf(err error) ErrorKind {
	if err == nil {
		return ErrorKindUnknown
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr != nil {
		return apiErr.Kind
	}
	if isTransientTransport(err) {
		return ErrorKindTransient
	}
	return ErrorKindUnknown
}

// IsRetryable reports whether retrying the same operation can succeed.
func IsRetryable(err error) bool {
	switch ErrorKindOf(err) {
	case ErrorKindRateLimited, ErrorKindTransient:
		return true
	case ErrorKindUnknown, ErrorKindDLP, ErrorKindPermission, ErrorKindThreadUnsupported,
		ErrorKindInvalid, ErrorKindPermanent, ErrorKindChatRemoved, ErrorKindChatDissolved:
		return false
	default:
		return false
	}
}

// RetryAfter returns the server-requested delay before retrying err, or zero.
func RetryAfter(err error) time.Duration {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr != nil && apiErr.RetryAfter > 0 {
		return apiErr.RetryAfter
	}
	return 0
}

// ChatUnavailable reports whether err means the chat can no longer carry a
// binding. It returns ErrorKindChatRemoved for a chat id that no longer resolves
// (an invalid or permanent API failure) and ErrorKindChatDissolved for a
// provider-confirmed disband. Transient, permission and rate-limit failures
// return false so a bad scope or a blip never revokes a binding.
func ChatUnavailable(err error) (reason ErrorKind, unavailable bool) {
	switch ErrorKindOf(err) {
	case ErrorKindChatRemoved, ErrorKindInvalid, ErrorKindPermanent:
		return ErrorKindChatRemoved, true
	case ErrorKindChatDissolved:
		return ErrorKindChatDissolved, true
	case ErrorKindUnknown, ErrorKindRateLimited, ErrorKindTransient, ErrorKindDLP, ErrorKindPermission,
		ErrorKindThreadUnsupported:
		return ErrorKindUnknown, false
	default:
		return ErrorKindUnknown, false
	}
}

func isTransientTransport(err error) bool {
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
