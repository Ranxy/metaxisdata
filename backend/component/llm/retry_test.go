package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// retryProvider records the output budget of every request and answers with the
// configured statuses in order (the last one repeats). A 200 answer streams the
// fixed SSE body; a rejection carries the body at the same index of errorBodies
// (the last one repeats), or no body at all when that entry is empty.
type retryProvider struct {
	mu          sync.Mutex
	statuses    []int
	errorBodies []string
	sseBody     string
	budgets     []int
	requests    int
}

func (p *retryProvider) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var request map[string]any
	_ = json.Unmarshal(body, &request)

	p.mu.Lock()
	p.requests++
	status := p.statuses[min(p.requests-1, len(p.statuses)-1)]
	if budget, ok := request["max_tokens"].(float64); ok {
		p.budgets = append(p.budgets, int(budget))
	} else {
		p.budgets = append(p.budgets, 0)
	}
	p.mu.Unlock()

	if status != http.StatusOK {
		rejectionBody := "the output budget is too large"
		if len(p.errorBodies) > 0 {
			rejectionBody = p.errorBodies[min(p.requests-1, len(p.errorBodies)-1)]
		}
		if rejectionBody == "" {
			w.WriteHeader(status)
			return
		}
		http.Error(w, rejectionBody, status)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, p.sseBody)
}

func (p *retryProvider) snapshot() (requests int, budgets []int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests, append([]int(nil), p.budgets...)
}

const retrySSEBody = `data: {"choices":[{"delta":{"content":"{\"suggestions\":[]}"},"finish_reason":"stop"}]}
data: [DONE]
`

// collectRawStream drains one raw stream and returns the concatenated content and
// the first error chunk.
func collectRawStream(t *testing.T, stream <-chan StreamChunk) (string, error) {
	t.Helper()
	var (
		content string
		callErr error
	)
	for chunk := range stream {
		content += chunk.Content
		if chunk.Error != nil {
			callErr = chunk.Error
		}
	}
	return content, callErr
}

// A 400/422 rejection of an over-large budget is retried once with the fallback
// budget, and the successful second answer is returned.
func TestStreamRawRetriesARejectedOutputBudget(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()
			provider := &retryProvider{statuses: []int{status, http.StatusOK}, sseBody: retrySSEBody}
			server := httptest.NewServer(http.HandlerFunc(provider.handle))
			t.Cleanup(server.Close)

			cfg := StreamRequest{Provider: ResolvedConfig{
				BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
				MaxOutputTokens: DefaultMaxOutputTokens,
			}}
			content, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
			require.NoError(t, err)
			require.Contains(t, content, "suggestions")

			requests, budgets := provider.snapshot()
			require.Equal(t, 2, requests, "the request is retried exactly once")
			require.Equal(t, []int{DefaultMaxOutputTokens, fallbackMaxOutputTokens}, budgets)
		})
	}
}

// A rejection that names the context length is the same reservation problem: the
// provider counted the output budget inside its window, so a smaller one may fit.
func TestStreamRawRetriesARejectionThatNamesTheContextLength(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{
		statuses: []int{http.StatusBadRequest, http.StatusOK},
		errorBodies: []string{"This model's maximum context length is 8192 tokens. However, you requested " +
			"12288 tokens (8192 in the messages, 4096 in the completion)."},
		sseBody: retrySSEBody,
	}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{Provider: ResolvedConfig{
		BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
		MaxOutputTokens: DefaultMaxOutputTokens,
	}}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	require.NoError(t, err)

	requests, budgets := provider.snapshot()
	require.Equal(t, 2, requests)
	require.Equal(t, []int{DefaultMaxOutputTokens, fallbackMaxOutputTokens}, budgets)
}

// A status-only rejection is retried: some gateways give no more than the status,
// and one retry at the fallback is the accommodation for them.
func TestStreamRawRetriesAStatusOnlyRejection(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{
		statuses:    []int{http.StatusBadRequest, http.StatusOK},
		errorBodies: []string{""},
		sseBody:     retrySSEBody,
	}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{Provider: ResolvedConfig{
		BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
		MaxOutputTokens: DefaultMaxOutputTokens,
	}}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	require.NoError(t, err)

	requests, _ := provider.snapshot()
	require.Equal(t, 2, requests)
}

// A 400 that names another problem is not the budget signal: the same invalid
// request would fail again, so it is surfaced with its own status instead of being
// retried and logged as a budget rejection. This was the diagnostic for a message
// with neither content nor tool calls: it reported "rejected the output budget"
// twice while the provider had said "invalid message content type: <nil>".
func TestStreamRawDoesNotRetryAValidationRejection(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{
		statuses:    []int{http.StatusBadRequest},
		errorBodies: []string{`{"error":{"message":"invalid message content type: \u003cnil\u003e","type":"invalid_request_error"}}`},
		sseBody:     retrySSEBody,
	}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{Provider: ResolvedConfig{
		BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
		MaxOutputTokens: DefaultMaxOutputTokens,
	}}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	var responseErr *ResponseError
	require.ErrorAs(t, err, &responseErr)
	require.Equal(t, FailureProviderStatus, responseErr.Code)
	require.Equal(t, http.StatusBadRequest, responseErr.StatusCode)
	require.Equal(t, DefaultMaxOutputTokens, responseErr.OutputTokens,
		"no retry happened, so the configured budget was the one sent")

	requests, budgets := provider.snapshot()
	require.Equal(t, 1, requests, "an invalid request is not resent")
	require.Equal(t, []int{DefaultMaxOutputTokens}, budgets)
}

// A body that names the output limit without the literal word "token" is the same
// signal: many gateways answer with an error code such as max_output_exceeded.
func TestStreamRawRetriesARejectionThatNamesTheOutputLimit(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{
		statuses:    []int{http.StatusBadRequest, http.StatusOK},
		errorBodies: []string{`{"error":{"code":"max_output_exceeded","message":"output size exceeds the model's supported length"}}`},
		sseBody:     retrySSEBody,
	}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{Provider: ResolvedConfig{
		BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
		MaxOutputTokens: DefaultMaxOutputTokens,
	}}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	require.NoError(t, err)

	requests, budgets := provider.snapshot()
	require.Equal(t, 2, requests)
	require.Equal(t, []int{DefaultMaxOutputTokens, fallbackMaxOutputTokens}, budgets)
}

// A parameter the model does not support cannot be fixed by another value, so it is
// surfaced instead of retried even though the body names max_tokens.
func TestStreamRawDoesNotRetryAnUnsupportedParameterRejection(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{
		statuses:    []int{http.StatusBadRequest},
		errorBodies: []string{"Unsupported parameter: 'max_tokens' is not supported with this model. Use 'max_completion_tokens' instead."},
		sseBody:     retrySSEBody,
	}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{Provider: ResolvedConfig{
		BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
		MaxOutputTokens: DefaultMaxOutputTokens,
	}}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	var responseErr *ResponseError
	require.ErrorAs(t, err, &responseErr)
	require.Equal(t, FailureProviderStatus, responseErr.Code)

	requests, _ := provider.snapshot()
	require.Equal(t, 1, requests)
}

// The retried attempt is classified by its own body: a budget rejection followed by
// a context-length rejection is an overflow, not a provider status, and the budget
// reported is the one the second attempt carried.
func TestStreamRawClassifiesTheRetriedAttemptsOwnBody(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{
		statuses: []int{http.StatusBadRequest, http.StatusBadRequest},
		errorBodies: []string{
			"max_tokens is too large: 131072. This model supports at most 4096 completion tokens.",
			"This model's maximum context length is 8192 tokens. However, you requested 12288 tokens " +
				"(8192 in the messages, 4096 in the completion).",
		},
		sseBody: retrySSEBody,
	}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{Provider: ResolvedConfig{
		BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
		MaxOutputTokens: DefaultMaxOutputTokens,
	}}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	var responseErr *ResponseError
	require.ErrorAs(t, err, &responseErr)
	require.Equal(t, FailureContextOverflow, responseErr.Code)
	require.Equal(t, http.StatusBadRequest, responseErr.StatusCode)
	require.Equal(t, fallbackMaxOutputTokens, responseErr.OutputTokens)

	requests, budgets := provider.snapshot()
	require.Equal(t, 2, requests)
	require.Equal(t, []int{DefaultMaxOutputTokens, fallbackMaxOutputTokens}, budgets)
}

// A second failure is surfaced with the second status.
func TestStreamRawReportsTheSecondStatusWhenTheFallbackAlsoFails(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{statuses: []int{http.StatusBadRequest, http.StatusUnprocessableEntity}, sseBody: retrySSEBody}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{Provider: ResolvedConfig{
		BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
		MaxOutputTokens: DefaultMaxOutputTokens,
	}}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	var responseErr *ResponseError
	require.ErrorAs(t, err, &responseErr)
	require.Equal(t, FailureProviderStatus, responseErr.Code)
	require.Equal(t, http.StatusUnprocessableEntity, responseErr.StatusCode)
	require.Equal(t, fallbackMaxOutputTokens, responseErr.OutputTokens,
		"the diagnostic must report the budget the final attempt was sent with")

	requests, _ := provider.snapshot()
	require.Equal(t, 2, requests, "no third attempt")
}

// A stream failure after the retry reports the budget the retried request carried,
// not the configured one: truncation is the common case.
func TestStreamRawRecordsTheAttemptedBudgetOnStreamFailures(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{
		statuses: []int{http.StatusBadRequest, http.StatusOK},
		sseBody:  "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n",
	}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{Provider: ResolvedConfig{
		BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
		MaxOutputTokens: DefaultMaxOutputTokens,
	}}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	var responseErr *ResponseError
	require.ErrorAs(t, err, &responseErr)
	require.Equal(t, FailureTruncated, responseErr.Code)
	require.Equal(t, fallbackMaxOutputTokens, responseErr.OutputTokens)

	requests, budgets := provider.snapshot()
	require.Equal(t, 2, requests)
	require.Equal(t, []int{DefaultMaxOutputTokens, fallbackMaxOutputTokens}, budgets)
}

// A stream failure with no retry reports the configured budget that was sent.
func TestStreamRawRecordsTheConfiguredBudgetWithoutARetry(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{
		statuses: []int{http.StatusOK},
		sseBody:  "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n",
	}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{Provider: ResolvedConfig{
		BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
		MaxOutputTokens: 8192,
	}}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	var responseErr *ResponseError
	require.ErrorAs(t, err, &responseErr)
	require.Equal(t, FailureTruncated, responseErr.Code)
	require.Equal(t, 8192, responseErr.OutputTokens)
}

// A budget already at the fallback is not retried: the provider rejected the exact
// value that would be sent again.
func TestStreamRawDoesNotRetryABudgetAtTheFallback(t *testing.T) {
	t.Parallel()

	provider := &retryProvider{statuses: []int{http.StatusBadRequest}, sseBody: retrySSEBody}
	server := httptest.NewServer(http.HandlerFunc(provider.handle))
	t.Cleanup(server.Close)

	cfg := StreamRequest{
		Provider:  ResolvedConfig{BaseURL: server.URL, ModelName: "test-model", APIKey: "key"},
		MaxTokens: fallbackMaxOutputTokens,
	}
	_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
	var responseErr *ResponseError
	require.ErrorAs(t, err, &responseErr)
	require.Equal(t, FailureProviderStatus, responseErr.Code)
	require.Equal(t, fallbackMaxOutputTokens, responseErr.OutputTokens)
	requests, _ := provider.snapshot()
	require.Equal(t, 1, requests)
}

// Only 400/422 are budget signals; other statuses surface immediately.
func TestStreamRawDoesNotRetryOtherStatuses(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusUnauthorized, http.StatusInternalServerError, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()
			provider := &retryProvider{statuses: []int{status}, sseBody: retrySSEBody}
			server := httptest.NewServer(http.HandlerFunc(provider.handle))
			t.Cleanup(server.Close)

			cfg := StreamRequest{Provider: ResolvedConfig{
				BaseURL: server.URL, ModelName: "test-model", APIKey: "key",
				MaxOutputTokens: DefaultMaxOutputTokens,
			}}
			_, err := collectRawStream(t, Stream(context.Background(), streamRequestForTest(cfg, []Message{{Role: "user", Content: "hi"}})))
			var responseErr *ResponseError
			require.ErrorAs(t, err, &responseErr)
			require.Equal(t, FailureProviderStatus, responseErr.Code)
			require.Equal(t, status, responseErr.StatusCode)
			require.Equal(t, DefaultMaxOutputTokens, responseErr.OutputTokens,
				"no retry happened, so the configured budget was the one sent")
			requests, _ := provider.snapshot()
			require.Equal(t, 1, requests)
		})
	}
}
