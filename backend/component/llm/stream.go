package llm

// This file is the provider transport: one streaming chat-completion request. The
// agent loop lives elsewhere and drives this seam; nothing here knows about turns,
// tools or conversation history.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/errors"
)

const (
	// llmResponseHeaderTimeout bounds the wait for the response headers.
	llmResponseHeaderTimeout = 30 * time.Second

	// llmIdleReadTimeout bounds the gap between two reads once the response has
	// started. There is deliberately no total timeout: a long answer must not
	// be cut off mid-stream, only a stalled one.
	llmIdleReadTimeout = 60 * time.Second

	// llmMaxResponseBytes caps one streaming response. Exceeding it is an error,
	// never a silent truncation.
	llmMaxResponseBytes = 32 << 20

	// llmMaxSSELineBytes allows large tool-call argument deltas.
	llmMaxSSELineBytes = 8 << 20

	// llmDebugBodyLimit caps only the copy of the response kept for the debug
	// log; the stream itself is bounded by llmMaxResponseBytes.
	llmDebugBodyLimit = 1 << 20

	// fallbackMaxOutputTokens is the output budget a provider is retried with when
	// it rejects the configured/default model budget as too large. Several models
	// cap output lower than the 32K server default (gpt-4-turbo accepts 4K) and
	// report it only as a 400/422 naming the limit (or with no body at all); one
	// retry keeps those models usable.
	fallbackMaxOutputTokens = 4096
)

// StreamRequest is one chat-completion request.
type StreamRequest struct {
	// Provider is the resolved provider profile and model.
	Provider ResolvedConfig
	// Messages is the request's message list.
	Messages []Message
	// Tools is the tool declarations the model may call.
	Tools []ToolDef
	// MaxTokens bounds the generated answer; zero falls back to the model budget.
	MaxTokens int
	// Temperature is the sampling temperature; nil leaves the provider's default.
	Temperature *float64
	// ResponseFormat asks for a structured response; nil leaves it to the provider.
	ResponseFormat *ResponseFormat
	// IncludeUsage asks the provider to report token usage in the stream.
	IncludeUsage bool
	// DebugLogger, when set, logs the request and response bodies.
	DebugLogger DebugLogger
}

// StreamChunk is one piece of a streaming response.
// errStreamResponseTooLarge is returned when a single response exceeds the cap.
var errStreamResponseTooLarge = errors.New("LLM response exceeded the size limit")

// llmHTTPClient is shared across requests so connections are pooled, instead of
// building a fresh client per call on top of http.DefaultTransport.
var llmHTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: llmResponseHeaderTimeout,
	},
	CheckRedirect: checkLLMRedirect,
}

// checkLLMRedirect keeps the Authorization header from following a redirect to
// another host. Go drops it for a different registrable domain, but a
// subdomain redirect would still forward it, and the profile's key is a bearer
// credential. A same-host https downgrade is refused for the same reason.
func checkLLMRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.Errorf("stopped after 10 redirects")
	}
	if len(via) == 0 {
		return nil
	}
	first := via[0]
	if first.URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.Errorf("refusing to follow a redirect from https to %s", req.URL.Scheme)
	}
	// Compare the effective origin: hostname plus the port that will actually be
	// dialed. A gateway that normalizes the default port (host vs host:443) is
	// the same service, while any other port is another one and must not receive
	// the key.
	if effectiveOrigin(req.URL) != effectiveOrigin(first.URL) {
		return errors.Errorf("refusing to follow a redirect to another origin %q", req.URL.Host)
	}
	return nil
}

// effectiveOrigin renders a URL's hostname and the port a client would dial,
// spelling the scheme default when the URL omits it.
func effectiveOrigin(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if port := u.Port(); port != "" {
		return host + ":" + port
	}
	switch u.Scheme {
	case "https":
		return host + ":443"
	case "http":
		return host + ":80"
	default:
		return host
	}
}

// sendStreamChunk delivers chunk, or gives up when ctx is cancelled.
func sendStreamChunk(ctx context.Context, ch chan<- StreamChunk, chunk StreamChunk) bool {
	select {
	case ch <- chunk:
		return true
	case <-ctx.Done():
		return false
	}
}

type StreamChunk struct {
	Content string
	// Reasoning is display-only model reasoning. It is never sent back to the
	// provider; a provider that does not return it simply emits none.
	Reasoning string
	ToolCalls []ToolCall
	// Usage is the token usage the provider reported for this turn, if any.
	Usage *Usage
	Done  bool
	Error error
}

func Stream(ctx context.Context, request StreamRequest) <-chan StreamChunk {
	ch := make(chan StreamChunk, 16)

	go func() {
		defer close(ch)
		if err := ValidateBaseURL(request.Provider.BaseURL); err != nil {
			sendStreamChunk(ctx, ch, StreamChunk{Error: err})
			return
		}
		endpoint := normalizeAPIBaseURL(request.Provider.BaseURL) + "/v1/chat/completions"

		maxTokens := request.MaxTokens
		if maxTokens <= 0 {
			maxTokens = request.Provider.MaxOutputTokens
		}
		reqCtx, cancel := context.WithCancel(ctx)
		defer cancel()

		// buildRequest is reused by the one-shot smaller-budget retry below: the
		// budget is part of the request body, so a retry must rebuild it.
		buildRequest := func(budget int) ([]byte, *http.Request, error) {
			body := chatRequest{
				Model:          request.Provider.ModelName,
				Messages:       request.Messages,
				Stream:         true,
				Temperature:    request.Temperature,
				MaxTokens:      budget,
				ResponseFormat: request.ResponseFormat,
			}
			if len(request.Tools) > 0 {
				body.Tools = request.Tools
			}
			// Usage is only reported in the stream when it is requested; the field is
			// opt-in because not every OpenAI-compatible gateway accepts it.
			if request.IncludeUsage {
				body.StreamOptions = &streamOptions{IncludeUsage: true}
			}

			reqBytes, err := json.Marshal(body)
			if err != nil {
				return nil, nil, errors.Wrap(err, "marshal request")
			}
			httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
			if err != nil {
				return nil, nil, errors.Wrap(err, "create request")
			}
			httpReq.Header.Set("Content-Type", "application/json")
			httpReq.Header.Set("Authorization", "Bearer "+request.Provider.APIKey)
			return reqBytes, httpReq, nil
		}

		reqBytes, httpReq, err := buildRequest(maxTokens)
		if err != nil {
			sendStreamChunk(ctx, ch, StreamChunk{Error: err})
			return
		}

		resp, err := llmHTTPClient.Do(httpReq)
		if err != nil {
			sendStreamChunk(ctx, ch, StreamChunk{Error: &ResponseError{Code: FailureProviderRequest, Err: errors.Wrap(err, "LLM request failed")}})
			return
		}

		// A model whose output cap is below the effective budget rejects the request
		// with 400/422 before any streaming starts. Read that body once, bounded, and
		// retry once with a conservative budget only when it names a limit (or gives
		// no body at all): it is both the budget signal and the provider's
		// explanation, and a rejection with another cause would fail again with the
		// same body while the log blamed the budget for it.
		var (
			rejectedBody     []byte
			rejectedBodyRead bool
		)
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
			rejectedBody, _ = io.ReadAll(io.LimitReader(resp.Body, 4096))
			rejectedBodyRead = true
			_ = resp.Body.Close()
			if shouldRetryWithSmallerOutputBudget(resp.StatusCode, maxTokens, rejectedBody) {
				slog.Warn("LLM provider rejected the output budget; retrying once with a smaller budget",
					"status", resp.StatusCode,
					"max_tokens", fallbackMaxOutputTokens,
					"original_max_tokens", maxTokens,
					"body", string(rejectedBody))
				maxTokens = fallbackMaxOutputTokens
				reqBytes, httpReq, err = buildRequest(maxTokens)
				if err != nil {
					sendStreamChunk(ctx, ch, StreamChunk{Error: err})
					return
				}
				resp, err = llmHTTPClient.Do(httpReq)
				if err != nil {
					sendStreamChunk(ctx, ch, StreamChunk{Error: &ResponseError{Code: FailureProviderRequest, Err: errors.Wrap(err, "LLM request failed")}})
					return
				}
				// A second rejection explains itself with its own body.
				rejectedBody, rejectedBodyRead = nil, false
			}
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			errBody := rejectedBody
			if !rejectedBodyRead {
				errBody, _ = io.ReadAll(io.LimitReader(resp.Body, 4096))
			}
			// The body is the provider's, and may echo request details; keep it
			// in the server log and return only the status to the caller.
			slog.Error("LLM provider returned a non-OK status", "status", resp.StatusCode, "body", string(errBody))
			code := FailureProviderStatus
			if isContextOverflowBody(errBody) {
				code = FailureContextOverflow
			}
			sendStreamChunk(ctx, ch, StreamChunk{Error: &ResponseError{
				Code:         code,
				StatusCode:   resp.StatusCode,
				OutputTokens: maxTokens,
				Err:          fmt.Errorf("LLM provider returned status %d", resp.StatusCode),
			}})
			return
		}

		// Stream the body as it arrives. The previous implementation buffered
		// the entire response with io.ReadAll before parsing, so nothing reached
		// the caller until the model had finished and any response over 1MiB was
		// silently truncated, dropping trailing tool-call arguments.
		idle := newIdleTimeoutReader(resp.Body, llmIdleReadTimeout, cancel)
		defer idle.stop()

		var debugBuf boundedBuffer
		stream := io.TeeReader(&maxBytesReader{r: idle, remaining: llmMaxResponseBytes}, &debugBuf)
		parseErr := parseStream(reqCtx, stream, ch)

		if request.DebugLogger != nil {
			request.DebugLogger(string(reqBytes), debugBuf.String())
		}
		if parseErr == nil {
			return
		}
		if idle.timedOut() {
			sendStreamChunk(ctx, ch, StreamChunk{Error: &ResponseError{
				Code:         FailureTimeout,
				OutputTokens: maxTokens,
				Err:          errors.Errorf("LLM response stalled: no data received for %s", llmIdleReadTimeout),
			}})
			return
		}
		sendStreamChunk(ctx, ch, StreamChunk{Error: withOutputTokens(parseErr, maxTokens)})
	}()

	return ch
}

// withOutputTokens records the output budget the failing request actually carried,
// so a diagnostic does not report a configured budget the final attempt never sent.
func withOutputTokens(err error, budget int) error {
	var responseErr *ResponseError
	if errors.As(err, &responseErr) && responseErr.OutputTokens == 0 {
		responseErr.OutputTokens = budget
	}
	return err
}

// shouldRetryWithSmallerOutputBudget reports whether a provider response is the
// signal to retry the same request once with a smaller output budget: only a
// 400/422 whose body names a limit qualifies, and never twice. A rejection with
// another cause would fail again identically.
func shouldRetryWithSmallerOutputBudget(status int, budget int, body []byte) bool {
	if budget <= fallbackMaxOutputTokens {
		return false
	}
	if status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		return false
	}
	return bodySuggestsOutputBudget(body)
}

// budgetSubjects are what a size rejection is about: the output token budget or
// the context window that contains it. budgetLimits turn the subject into a limit
// complaint. A body must name one of each; a validation error that names a
// different problem is surfaced instead of retried.
var (
	budgetSubjects = []string{"token", "budget", "output", "completion", "context"}
	budgetLimits   = []string{"max", "limit", "length", "exceed", "too large", "too long", "too many", "at most", "range", "cap"}
	// budgetNonSignals name a parameter the provider does not support at all, where
	// another value cannot help; retrying would only repeat the invalid request.
	budgetNonSignals = []string{"not supported", "unsupported", "unknown parameter", "unrecognized parameter"}
)

// bodySuggestsOutputBudget reports whether a rejected request's body names a token
// or context limit, the words an OpenAI-compatible provider uses when it refuses an
// over-large output budget or a request whose reserved output no longer fits the
// context window. A status-only rejection is retried too: some gateways give no more
// than the status, and one retry is the accommodation for them.
func bodySuggestsOutputBudget(body []byte) bool {
	lowered := strings.ToLower(strings.TrimSpace(string(body)))
	if lowered == "" {
		return true
	}
	for _, marker := range budgetNonSignals {
		if strings.Contains(lowered, marker) {
			return false
		}
	}
	hasSubject := false
	for _, marker := range budgetSubjects {
		if strings.Contains(lowered, marker) {
			hasSubject = true
			break
		}
	}
	if !hasSubject {
		return false
	}
	for _, marker := range budgetLimits {
		if strings.Contains(lowered, marker) {
			return true
		}
	}
	return false
}

// parseStream decodes an OpenAI-compatible response as it is read. It handles the
// SSE stream a compliant provider sends and the single completion object a gateway
// that ignored stream=true sends instead.
//
// The scan keeps going after finish_reason: the usage object arrives in a chunk of
// its own after the final choice, so a parser that stops at finish_reason never
// sees it. The stream still ends at [DONE] or at EOF after a finish_reason; an EOF
// without either is a dropped stream. It returns an error for a malformed chunk, a
// truncated response (finish_reason=length), a stream that ends without a
// finish_reason, and a read failure.
func parseStream(ctx context.Context, body io.Reader, ch chan<- StreamChunk) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), llmMaxSSELineBytes)

	toolCallBufs := make(map[int]*toolCallAccum)
	// A gateway may answer with one non-streaming completion object instead of SSE
	// lines. Such a body is buffered here and decoded after it ends; only JSON
	// lines are kept, so an SSE comment or an error page is not mistaken for one.
	var nonStreaming strings.Builder
	bufferingNonStreaming := false
	sawSSE := false
	var finishReason *string

	// finish emits the accumulated tool calls (for a tool_calls finish) and the
	// explicit end of stream, exactly once.
	finish := func() error {
		if finishReason != nil && *finishReason == "tool_calls" {
			if !sendStreamChunk(ctx, ch, StreamChunk{ToolCalls: buildAccumulatedToolCalls(toolCallBufs)}) {
				return ctx.Err()
			}
		}
		if !sendStreamChunk(ctx, ch, StreamChunk{Done: true}) {
			return ctx.Err()
		}
		return nil
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		// "[DONE]" is an explicit end of stream: the provider finished, even if
		// it never set a finish_reason. An EOF without it is a dropped stream.
		if line == "data: [DONE]" {
			return finish()
		}
		if !strings.HasPrefix(line, "data: ") {
			if !sawSSE && nonStreaming.Len() < llmMaxResponseBytes {
				// The first line that looks like JSON starts the body; the rest of
				// a pretty-printed object is buffered after it, continuation lines
				// included.
				if bufferingNonStreaming || strings.HasPrefix(line, "{") || strings.HasPrefix(line, "[") {
					bufferingNonStreaming = true
					_, _ = nonStreaming.WriteString(line)
					_ = nonStreaming.WriteByte('\n')
				}
			}
			continue
		}
		sawSSE = true

		var chunk chatStreamChunk
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &chunk); err != nil {
			return &ResponseError{Code: FailureMalformed, Err: errors.Wrap(err, "malformed SSE data chunk")}
		}

		for _, choice := range chunk.Choices {
			if choice.Delta.Content != "" {
				if !sendStreamChunk(ctx, ch, StreamChunk{Content: choice.Delta.Content}) {
					return ctx.Err()
				}
			}
			if reasoning := reasoningText(choice.Delta.ReasoningContent, choice.Delta.Reasoning); reasoning != "" {
				if !sendStreamChunk(ctx, ch, StreamChunk{Reasoning: reasoning}) {
					return ctx.Err()
				}
			}
			for _, tc := range choice.Delta.ToolCalls {
				acc := toolCallBufs[tc.Index]
				if acc == nil {
					acc = &toolCallAccum{}
					toolCallBufs[tc.Index] = acc
				}
				if tc.ID != "" {
					acc.ID = tc.ID
					acc.Type = tc.Type
				}
				if tc.Function.Name != "" {
					acc.Name = tc.Function.Name
				}
				_, _ = acc.ArgsBuf.WriteString(tc.Function.Arguments)
			}

			if choice.FinishReason == nil {
				continue
			}
			switch *choice.FinishReason {
			case "length":
				return &ResponseError{
					Code:         FailureTruncated,
					FinishReason: "length",
					Err:          errors.New("LLM response was truncated by the provider (finish_reason=length)"),
				}
			case "stop", "tool_calls":
				if finishReason == nil {
					reason := *choice.FinishReason
					finishReason = &reason
				}
			default:
				return &ResponseError{
					Code:         FailureUnexpectedFinish,
					FinishReason: *choice.FinishReason,
					Err:          errors.Errorf("unexpected finish_reason %q from the LLM provider", *choice.FinishReason),
				}
			}
		}

		// The usage object arrives in a chunk with no choices, after the choice
		// that carries the finish_reason.
		if usage := chunk.Usage.usage(); usage != nil {
			if !sendStreamChunk(ctx, ch, StreamChunk{Usage: usage}) {
				return ctx.Err()
			}
		}
	}

	if err := scanner.Err(); err != nil {
		if errors.Is(err, errStreamResponseTooLarge) {
			return &ResponseError{
				Code: FailureResponseTooLarge,
				Err:  errors.Errorf("LLM response exceeded %d bytes", llmMaxResponseBytes),
			}
		}
		return &ResponseError{Code: FailureProviderRequest, Err: errors.Wrap(err, "failed to read the LLM response stream")}
	}
	if finishReason != nil {
		// A provider that closes the connection without [DONE] has still finished.
		return finish()
	}
	if !sawSSE && nonStreaming.Len() > 0 {
		return parseNonStreamingCompletion(ctx, nonStreaming.String(), ch)
	}
	return &ResponseError{
		Code: FailureStreamIncomplete,
		Err:  errors.New("LLM response stream ended without a finish_reason or [DONE]"),
	}
}

// parseNonStreamingCompletion decodes one complete chat completion into the same
// chunk stream the SSE path emits. A provider that ignores stream=true used to
// have its whole answer reported as a dropped stream.
func parseNonStreamingCompletion(ctx context.Context, body string, ch chan<- StreamChunk) error {
	var response chatCompletionResponse
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		return &ResponseError{Code: FailureMalformed,
			Err: errors.Wrap(err, "the LLM provider returned neither an SSE stream nor a completion object")}
	}
	if len(response.Choices) == 0 {
		return &ResponseError{Code: FailureMalformed, Err: errors.New("the LLM provider returned no choices")}
	}
	choice := response.Choices[0]
	if choice.FinishReason != nil {
		switch *choice.FinishReason {
		case "length":
			return &ResponseError{
				Code:         FailureTruncated,
				FinishReason: "length",
				Err:          errors.New("LLM response was truncated by the provider (finish_reason=length)"),
			}
		case "stop", "tool_calls":
		default:
			return &ResponseError{
				Code:         FailureUnexpectedFinish,
				FinishReason: *choice.FinishReason,
				Err:          errors.Errorf("unexpected finish_reason %q from the LLM provider", *choice.FinishReason),
			}
		}
	}
	if choice.Message.Content != "" {
		if !sendStreamChunk(ctx, ch, StreamChunk{Content: choice.Message.Content}) {
			return ctx.Err()
		}
	}
	if reasoning := reasoningText(choice.Message.ReasoningContent, choice.Message.Reasoning); reasoning != "" {
		if !sendStreamChunk(ctx, ch, StreamChunk{Reasoning: reasoning}) {
			return ctx.Err()
		}
	}
	if len(choice.Message.ToolCalls) > 0 {
		// A non-streaming response carries complete tool calls, so there is
		// nothing to accumulate across chunks.
		calls := make([]ToolCall, 0, len(choice.Message.ToolCalls))
		for _, tc := range choice.Message.ToolCalls {
			call := ToolCall{ID: tc.ID, Type: tc.Type}
			call.Function.Name = tc.Function.Name
			call.Function.Arguments = tc.Function.Arguments
			calls = append(calls, call)
		}
		if !sendStreamChunk(ctx, ch, StreamChunk{ToolCalls: calls}) {
			return ctx.Err()
		}
	}
	if usage := response.Usage.usage(); usage != nil {
		if !sendStreamChunk(ctx, ch, StreamChunk{Usage: usage}) {
			return ctx.Err()
		}
	}
	if !sendStreamChunk(ctx, ch, StreamChunk{Done: true}) {
		return ctx.Err()
	}
	return nil
}

// buildAccumulatedToolCalls returns the accumulated tool calls ordered by their
// stream index. Providers are not required to start at index 0 or to keep the
// indexes contiguous, so the map keys are sorted rather than walked 0..len-1.
func buildAccumulatedToolCalls(bufs map[int]*toolCallAccum) []ToolCall {
	indexes := make([]int, 0, len(bufs))
	for index := range bufs {
		indexes = append(indexes, index)
	}
	slices.Sort(indexes)

	calls := make([]ToolCall, 0, len(indexes))
	for _, index := range indexes {
		acc := bufs[index]
		if acc == nil {
			continue
		}
		calls = append(calls, ToolCall{
			ID:   acc.ID,
			Type: acc.Type,
			Function: struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			}{
				Name:      acc.Name,
				Arguments: acc.ArgsBuf.String(),
			},
		})
	}
	return calls
}

// toolCallAccum accumulates incremental tool call arguments across SSE chunks.
type toolCallAccum struct {
	ID      string
	Type    string
	Name    string
	ArgsBuf strings.Builder
}

// idleTimeoutReader cancels the request when no bytes arrive for the timeout.
// It bounds a stalled stream without capping the total generation time.
type idleTimeoutReader struct {
	r       io.Reader
	timeout time.Duration
	timer   *time.Timer
	expired atomic.Bool
}

func newIdleTimeoutReader(r io.Reader, timeout time.Duration, cancel context.CancelFunc) *idleTimeoutReader {
	ir := &idleTimeoutReader{r: r, timeout: timeout}
	ir.timer = time.AfterFunc(timeout, func() {
		ir.expired.Store(true)
		cancel()
	})
	return ir
}

func (ir *idleTimeoutReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if err == nil {
		ir.timer.Reset(ir.timeout)
	}
	return n, err
}

func (ir *idleTimeoutReader) stop()          { ir.timer.Stop() }
func (ir *idleTimeoutReader) timedOut() bool { return ir.expired.Load() }

// maxBytesReader fails instead of truncating once the cap is reached.
type maxBytesReader struct {
	r         io.Reader
	remaining int64
}

func (m *maxBytesReader) Read(p []byte) (int, error) {
	if m.remaining <= 0 {
		return 0, errStreamResponseTooLarge
	}
	if int64(len(p)) > m.remaining {
		p = p[:m.remaining]
	}
	n, err := m.r.Read(p)
	m.remaining -= int64(n)
	return n, err
}

// boundedBuffer keeps at most limit bytes. It only backs the debug log copy.
type boundedBuffer struct {
	buf   strings.Builder
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	total := len(p)
	limit := b.limit
	if limit <= 0 {
		limit = llmDebugBodyLimit
	}
	if b.buf.Len() < limit {
		room := limit - b.buf.Len()
		if len(p) > room {
			p = p[:room]
		}
		_, _ = b.buf.Write(p)
	}
	return total, nil
}

func (b *boundedBuffer) String() string { return b.buf.String() }

// reasoningText reads the display-only reasoning a provider returned. The
// DeepSeek-compatible name is `reasoning_content`; some gateways use
// `reasoning`. Both are kept as raw JSON and only a non-empty string is used, so
// an unexpected object cannot fail the whole chunk.
func reasoningText(values ...json.RawMessage) string {
	for _, raw := range values {
		if len(raw) == 0 {
			continue
		}
		var text string
		if err := json.Unmarshal(raw, &text); err == nil && text != "" {
			return text
		}
	}
	return ""
}
