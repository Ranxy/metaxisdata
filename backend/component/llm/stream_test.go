package llm

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// collectStream drains parseStream into a slice. The channel is buffered well
// past what each test produces, so parseStream never blocks.
func collectStream(t *testing.T, body string) ([]StreamChunk, error) {
	t.Helper()
	ch := make(chan StreamChunk, 64)
	err := parseStream(context.Background(), strings.NewReader(body), ch)
	close(ch)

	var chunks []StreamChunk
	for chunk := range ch {
		chunks = append(chunks, chunk)
	}
	return chunks, err
}

func TestParseStreamEmitsContentAndDone(t *testing.T) {
	t.Parallel()

	chunks, err := collectStream(t, `data: {"choices":[{"delta":{"content":"Hello"}}]}
data: {"choices":[{"delta":{"content":" world"}}]}
data: {"choices":[{"delta":{},"finish_reason":"stop"}]}
data: [DONE]
`)
	require.NoError(t, err)
	require.Len(t, chunks, 3)
	require.Equal(t, "Hello", chunks[0].Content)
	require.Equal(t, " world", chunks[1].Content)
	require.True(t, chunks[2].Done)
}

func TestParseStreamKeepsToolCallsWithNonContiguousIndexes(t *testing.T) {
	t.Parallel()

	// Providers are not required to start at index 0 or keep indexes
	// contiguous; the old 0..len-1 walk dropped these.
	chunks, err := collectStream(t, `data: {"choices":[{"delta":{"tool_calls":[{"index":2,"id":"call_b","type":"function","function":{"name":"second","arguments":"{}"}}]}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"first","arguments":"{\"x\":"}}]}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}}]}}]}
data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}
`)
	require.NoError(t, err)

	var calls []ToolCall
	done := false
	for _, chunk := range chunks {
		if len(chunk.ToolCalls) > 0 {
			calls = chunk.ToolCalls
		}
		if chunk.Done {
			done = true
		}
	}
	require.True(t, done)
	require.Len(t, calls, 2)
	require.Equal(t, "first", calls[0].Function.Name)
	require.Equal(t, `{"x":1}`, calls[0].Function.Arguments)
	require.Equal(t, "second", calls[1].Function.Name)
}

func TestParseStreamAcceptsDoneWithoutFinishReason(t *testing.T) {
	t.Parallel()

	// Some OpenAI-compatible providers end with [DONE] and never set a
	// finish_reason; that is an explicit end, not a dropped stream.
	chunks, err := collectStream(t, `data: {"choices":[{"delta":{"content":"Hi"}}]}
data: [DONE]
`)
	require.NoError(t, err)
	require.Len(t, chunks, 2)
	require.Equal(t, "Hi", chunks[0].Content)
	require.True(t, chunks[1].Done)
}

func TestParseStreamRejectsTruncatedAndIncompleteResponses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "finish_reason length",
			body: "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n",
			want: "truncated",
		},
		{
			name: "no finish reason",
			body: "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n",
			want: "without a finish_reason",
		}, {
			name: "malformed chunk",
			body: "data: {not json}\n",
			want: "malformed SSE",
		},
		{
			name: "unexpected finish reason",
			body: "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"content_filter\"}]}\n",
			want: "unexpected finish_reason",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := collectStream(t, tt.body)
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestParseStreamPropagatesReadErrors(t *testing.T) {
	t.Parallel()

	ch := make(chan StreamChunk, 8)
	err := parseStream(context.Background(), &maxBytesReader{r: strings.NewReader("0123456789"), remaining: 4}, ch)
	require.ErrorContains(t, err, "LLM response exceeded")
}

func TestMaxBytesReaderFailsInsteadOfTruncating(t *testing.T) {
	t.Parallel()

	r := &maxBytesReader{r: strings.NewReader("0123456789"), remaining: 4}
	buf := make([]byte, 10)

	n, err := r.Read(buf)
	require.NoError(t, err)
	require.Equal(t, 4, n)
	require.Equal(t, "0123", string(buf[:n]))

	_, err = r.Read(buf)
	require.ErrorIs(t, err, errStreamResponseTooLarge)
}

func TestBoundedBufferCapsDebugCopyOnly(t *testing.T) {
	t.Parallel()

	b := &boundedBuffer{limit: 4}
	n, err := b.Write([]byte("0123456789"))
	require.NoError(t, err)
	require.Equal(t, 10, n, "a short return value would surface as an io error to TeeReader")
	require.Equal(t, "0123", b.String())
}

func TestIdleTimeoutReaderCancelsAStalledStream(t *testing.T) {
	t.Parallel()

	cancelled := make(chan struct{})
	ir := newIdleTimeoutReader(strings.NewReader(""), 10*time.Millisecond, func() { close(cancelled) })
	defer ir.stop()

	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("idle timeout did not cancel the request")
	}
	require.True(t, ir.timedOut())
}

func TestParseStreamEmitsReasoningWithoutMixingItIntoContent(t *testing.T) {
	t.Parallel()

	chunks, err := collectStream(t, `data: {"choices":[{"delta":{"reasoning_content":"think "}}]}
data: {"choices":[{"delta":{"reasoning":"more"}}]}
data: {"choices":[{"delta":{"content":"answer"}}]}
data: {"choices":[{"delta":{},"finish_reason":"stop"}]}
data: [DONE]
`)
	require.NoError(t, err)
	require.Equal(t, "think ", chunks[0].Reasoning)
	require.Equal(t, "more", chunks[1].Reasoning)
	require.Equal(t, "answer", chunks[2].Content)
	require.Empty(t, chunks[2].Reasoning)
}

func TestParseStreamIgnoresAnObjectShapedReasoningField(t *testing.T) {
	t.Parallel()

	chunks, err := collectStream(t, `data: {"choices":[{"delta":{"reasoning":{"summary":"object"},"content":"answer"}}]}
data: {"choices":[{"delta":{},"finish_reason":"stop"}]}
data: [DONE]
`)
	require.NoError(t, err)
	require.Equal(t, "answer", chunks[0].Content)
	require.Empty(t, chunks[0].Reasoning)
}

func TestParseNonStreamingCompletionEmitsReasoning(t *testing.T) {
	t.Parallel()

	ch := make(chan StreamChunk, 8)
	require.NoError(t, parseNonStreamingCompletion(context.Background(), `{
		"choices": [{
			"message": {"content": "answer", "reasoning_content": "thought"},
			"finish_reason": "stop"
		}]
	}`, ch))
	close(ch)

	var content, reasoning string
	for chunk := range ch {
		if chunk.Content != "" {
			content = chunk.Content
		}
		if chunk.Reasoning != "" {
			reasoning = chunk.Reasoning
		}
	}
	require.Equal(t, "answer", content)
	require.Equal(t, "thought", reasoning)
}

// The profile's API key rides on the Authorization header, so a redirect may
// not hand it to a different host, and an https endpoint may not be downgraded.
func TestLLMRedirectStaysOnTheSameHost(t *testing.T) {
	t.Parallel()

	newRequest := func(raw string) *http.Request {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, raw, http.NoBody)
		require.NoError(t, err)
		return req
	}

	tests := []struct {
		name    string
		initial string
		target  string
		wantErr bool
	}{
		{name: "same host", initial: "https://api.example.com/v1/chat", target: "https://api.example.com/v1/chat/2"},
		{name: "same host different port", initial: "https://api.example.com/v1", target: "https://api.example.com:8443/v1", wantErr: true},
		{name: "default https port spelled explicitly", initial: "https://api.example.com/v1", target: "https://api.example.com:443/v1"},
		{name: "default https port omitted", initial: "https://api.example.com:443/v1", target: "https://api.example.com/v1"},
		{name: "another host", initial: "https://api.example.com/v1", target: "https://evil.example.net/collect", wantErr: true},
		{name: "https downgrade", initial: "https://api.example.com/v1", target: "http://api.example.com/v1", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := checkLLMRedirect(newRequest(tc.target), []*http.Request{newRequest(tc.initial)})
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}

	via := make([]*http.Request, 10)
	for i := range via {
		via[i] = newRequest("https://api.example.com/v1")
	}
	require.Error(t, checkLLMRedirect(newRequest("https://api.example.com/v1"), via), "expected the redirect cap to stop the chain")
}
