package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	defaultHTTPTimeout  = 20 * time.Second
	tokenSafetyMargin   = 60 * time.Second
	tokenRequestTimeout = 20 * time.Second
	maxResponseBytes    = 1 << 20
	chatsPageSize       = 100
	maxChatsPages       = 20
)

// MaxUploadBytes is Feishu's upload limit for one file.
const MaxUploadBytes = 30 << 20

// Client calls the Feishu OpenAPI with a cached tenant access token.
type Client struct {
	cfg        Config
	baseDomain string
	httpClient *http.Client
	now        func() time.Time // replaced in tests to pin token expiry

	tokenMu     sync.Mutex
	token       string
	tokenExpiry time.Time
	tokenFetch  *tokenFetch
}

// tokenFetch is one in-flight tenant token request shared by its callers.
type tokenFetch struct {
	done  chan struct{}
	token string
	err   error
	// waiters counts callers that joined this fetch. It is guarded by tokenMu and
	// lets tests observe coalescing deterministically.
	waiters int
}

// NewClient returns a client for cfg. An empty BaseDomain uses the Feishu
// production domain; cfg.HTTPClient overrides the HTTP client.
func NewClient(cfg Config) *Client {
	cfg.normalize()
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &Client{
		cfg:        cfg,
		baseDomain: cfg.BaseDomain,
		httpClient: httpClient,
		now:        time.Now,
	}
}

func (c *Client) endpoint(path string, query url.Values) string {
	endpoint := c.baseDomain + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	return endpoint
}

// BotInfo returns the app bot's name, open_id and activation state.
func (c *Client) BotInfo(ctx context.Context) (*BotInfo, error) {
	var response struct {
		Bot *struct {
			AppName        string `json:"app_name"`
			OpenID         string `json:"open_id"`
			ActivateStatus int    `json:"activate_status"`
		} `json:"bot"`
	}
	if err := c.call(ctx, http.MethodGet, "/open-apis/bot/v3/info", nil, nil, &response); err != nil {
		return nil, err
	}
	if response.Bot == nil {
		return nil, &APIError{HTTPStatus: http.StatusOK, Msg: "bot info response has no bot"}
	}
	return &BotInfo{
		AppName:        response.Bot.AppName,
		OpenID:         response.Bot.OpenID,
		ActivateStatus: response.Bot.ActivateStatus,
	}, nil
}

// BotInfo is the bot identity returned by GET /open-apis/bot/v3/info.
type BotInfo struct {
	AppName        string
	OpenID         string
	ActivateStatus int
}

// ChatInfo returns the chat details needed to bind or reconcile a group.
func (c *Client) ChatInfo(ctx context.Context, chatID string) (*ChatInfo, error) {
	var response struct {
		Data *chatInfoPayload `json:"data"`
	}
	query := url.Values{"user_id_type": {"open_id"}}
	path := "/open-apis/im/v1/chats/" + url.PathEscape(chatID)
	if err := c.call(ctx, http.MethodGet, path, query, nil, &response); err != nil {
		return nil, err
	}
	if response.Data == nil {
		return nil, &APIError{HTTPStatus: http.StatusOK, Msg: "chat info response has no data"}
	}
	// GET /im/v1/chats/:chat_id does not echo chat_id; the caller supplied it.
	info := response.Data.toChatInfo(chatID)
	return &info, nil
}

// ListChats returns every chat the app bot has joined, following page_token
// until has_more is false. Pagination stops after maxChatsPages pages and fails
// when a page reports has_more without a page_token.
func (c *Client) ListChats(ctx context.Context) ([]ChatInfo, error) {
	var chats []ChatInfo
	pageToken := ""
	for page := 0; page < maxChatsPages; page++ {
		query := url.Values{
			"page_size":    {strconv.Itoa(chatsPageSize)},
			"user_id_type": {"open_id"},
		}
		if pageToken != "" {
			query.Set("page_token", pageToken)
		}
		var response struct {
			Data *struct {
				Items     []chatInfoPayload `json:"items"`
				HasMore   bool              `json:"has_more"`
				PageToken string            `json:"page_token"`
			} `json:"data"`
		}
		if err := c.call(ctx, http.MethodGet, "/open-apis/im/v1/chats", query, nil, &response); err != nil {
			return nil, err
		}
		if response.Data == nil {
			return nil, &APIError{HTTPStatus: http.StatusOK, Msg: "list chats response has no data"}
		}
		for _, item := range response.Data.Items {
			chats = append(chats, item.toChatInfo(item.ChatID))
		}
		if !response.Data.HasMore {
			return chats, nil
		}
		nextToken := strings.TrimSpace(response.Data.PageToken)
		if nextToken == "" {
			return nil, &APIError{HTTPStatus: http.StatusOK, Msg: "list chats response has_more without page_token"}
		}
		pageToken = nextToken
	}
	return nil, &APIError{HTTPStatus: http.StatusOK, Msg: fmt.Sprintf("list chats exceeded %d pages", maxChatsPages)}
}

// ChatInfo is the chat metadata returned by GET /open-apis/im/v1/chats/{chat_id}
// and by ListChats.
type ChatInfo struct {
	ChatID     string
	Name       string
	ChatMode   string
	ChatType   string
	OwnerID    string
	External   bool
	UserCount  int
	BotCount   int
	ChatStatus string
}

// chatInfoPayload is the chat object shape shared by the single-chat and
// list-chat endpoints. GET /im/v1/chats/:chat_id does not echo chat_id; list
// items do.
type chatInfoPayload struct {
	ChatID     string  `json:"chat_id"`
	Name       string  `json:"name"`
	ChatMode   string  `json:"chat_mode"`
	ChatType   string  `json:"chat_type"`
	OwnerID    string  `json:"owner_id"`
	External   bool    `json:"external"`
	UserCount  flexInt `json:"user_count"`
	BotCount   flexInt `json:"bot_count"`
	ChatStatus string  `json:"chat_status"`
}

func (p chatInfoPayload) toChatInfo(chatID string) ChatInfo {
	return ChatInfo{
		ChatID:     chatID,
		Name:       p.Name,
		ChatMode:   p.ChatMode,
		ChatType:   p.ChatType,
		OwnerID:    p.OwnerID,
		External:   p.External,
		UserCount:  int(p.UserCount),
		BotCount:   int(p.BotCount),
		ChatStatus: p.ChatStatus,
	}
}

// flexInt decodes an integer that Feishu may encode as a JSON number or string.
type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	value := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if value == "" || value == "null" {
		*f = 0
		return nil
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("invalid integer %q: %w", value, err)
	}
	*f = flexInt(number)
	return nil
}

// SendText sends a text message to a chat. uuid is passed to Feishu as the
// idempotency key; the caller owns its determinism.
func (c *Client) SendText(ctx context.Context, chatID, text, uuid string) (messageID string, err error) {
	content, err := textContent(text)
	if err != nil {
		return "", err
	}
	return c.sendMessage(ctx, chatID, "text", content, uuid)
}

// SendPost sends a rich-text message whose body is Markdown. Feishu renders
// the md tag with CommonMark and GFM tables, links and code blocks.
func (c *Client) SendPost(ctx context.Context, chatID, markdown, uuid string) (messageID string, err error) {
	content, err := postContent(markdown)
	if err != nil {
		return "", err
	}
	return c.sendMessage(ctx, chatID, "post", content, uuid)
}

// SendCard sends an interactive card to a chat.
func (c *Client) SendCard(ctx context.Context, chatID, cardJSON, uuid string) (messageID string, err error) {
	return c.sendMessage(ctx, chatID, "interactive", cardJSON, uuid)
}

// SendFile sends a file message to a chat. fileKey comes from UploadFile.
func (c *Client) SendFile(ctx context.Context, chatID, fileKey, uuid string) (messageID string, err error) {
	content, err := fileContent(fileKey)
	if err != nil {
		return "", err
	}
	return c.sendMessage(ctx, chatID, "file", content, uuid)
}

// ReplyText replies to a message, optionally inside its thread.
func (c *Client) ReplyText(ctx context.Context, messageID, text, uuid string, inThread bool) (newMessageID string, err error) {
	content, err := textContent(text)
	if err != nil {
		return "", err
	}
	return c.replyMessage(ctx, messageID, "text", content, uuid, inThread)
}

// ReplyPost replies with a Markdown rich-text message, optionally inside the
// parent's thread.
func (c *Client) ReplyPost(ctx context.Context, messageID, markdown, uuid string, inThread bool) (newMessageID string, err error) {
	content, err := postContent(markdown)
	if err != nil {
		return "", err
	}
	return c.replyMessage(ctx, messageID, "post", content, uuid, inThread)
}

// ReplyCard replies with an interactive card, optionally inside the thread.
func (c *Client) ReplyCard(ctx context.Context, messageID, cardJSON, uuid string, inThread bool) (newMessageID string, err error) {
	return c.replyMessage(ctx, messageID, "interactive", cardJSON, uuid, inThread)
}

// ReplyFile replies with a file message, optionally inside the thread.
func (c *Client) ReplyFile(ctx context.Context, messageID, fileKey, uuid string, inThread bool) (newMessageID string, err error) {
	content, err := fileContent(fileKey)
	if err != nil {
		return "", err
	}
	return c.replyMessage(ctx, messageID, "file", content, uuid, inThread)
}

// UpdateCard replaces the content of an interactive card the bot already sent.
// Feishu answers the PATCH without a message id; the target keeps its id.
func (c *Client) UpdateCard(ctx context.Context, messageID, cardJSON string) error {
	if strings.TrimSpace(messageID) == "" {
		return &APIError{HTTPStatus: http.StatusBadRequest, Msg: "update card needs a message id"}
	}
	request := struct {
		Content string `json:"content"`
	}{Content: cardJSON}
	path := "/open-apis/im/v1/messages/" + url.PathEscape(messageID)
	return c.call(ctx, http.MethodPatch, path, nil, request, nil)
}

// BatchUpdateURLPreview asks Feishu to refresh existing link previews for the
// given preview tokens, targeting openIDs when non-empty. The caller owns the
// API limits (1-10 tokens, at most 100 open ids, 5 requests/s, one update per
// token every 5s); omitting openIDs updates every member of the link's chat.
// At least one non-empty token is required.
func (c *Client) BatchUpdateURLPreview(ctx context.Context, previewTokens, openIDs []string) error {
	if len(previewTokens) == 0 {
		return &APIError{HTTPStatus: http.StatusBadRequest, Msg: "batch update url preview needs at least one preview token"}
	}
	tokens := make([]string, 0, len(previewTokens))
	for _, token := range previewTokens {
		trimmed := strings.TrimSpace(token)
		if trimmed == "" {
			return &APIError{HTTPStatus: http.StatusBadRequest, Msg: "preview token is empty"}
		}
		tokens = append(tokens, trimmed)
	}
	request := struct {
		PreviewTokens []string `json:"preview_tokens"`
		OpenIDs       []string `json:"open_ids,omitempty"`
	}{PreviewTokens: tokens, OpenIDs: openIDs}
	return c.call(ctx, http.MethodPost, "/open-apis/im/v2/url_previews/batch_update", nil, request, nil)
}

// UploadFile uploads data as a stream file and returns its file_key. Caller
// mistakes are reported as an *APIError with HTTP 400 so the outbox treats
// them as invalid and permanent.
func (c *Client) UploadFile(ctx context.Context, fileName string, data []byte) (fileKey string, err error) {
	name, err := validateUploadFile(fileName, data)
	if err != nil {
		return "", err
	}
	payload, contentType, err := fileUploadPayload(name, data)
	if err != nil {
		return "", err
	}
	var response struct {
		Data *struct {
			FileKey string `json:"file_key"`
		} `json:"data"`
	}
	request := &requestPayload{contentType: contentType, data: payload}
	if err := c.callWithPayload(ctx, http.MethodPost, "/open-apis/im/v1/files", nil, request, &response); err != nil {
		return "", err
	}
	if response.Data == nil || response.Data.FileKey == "" {
		return "", &APIError{HTTPStatus: http.StatusOK, Msg: "file upload response has no file_key"}
	}
	return response.Data.FileKey, nil
}

func validateUploadFile(fileName string, data []byte) (string, error) {
	name := strings.TrimSpace(fileName)
	if name == "" {
		return "", &APIError{HTTPStatus: http.StatusBadRequest, Msg: "upload file name is required"}
	}
	if strings.IndexFunc(fileName, unicode.IsControl) >= 0 {
		return "", &APIError{HTTPStatus: http.StatusBadRequest, Msg: "upload file name contains control characters"}
	}
	if len(data) == 0 {
		return "", &APIError{HTTPStatus: http.StatusBadRequest, Msg: "upload file is empty"}
	}
	if len(data) > MaxUploadBytes {
		return "", &APIError{HTTPStatus: http.StatusBadRequest, Msg: fmt.Sprintf("upload file is %d bytes, over the %d-byte limit", len(data), MaxUploadBytes)}
	}
	return name, nil
}

func fileUploadPayload(fileName string, data []byte) ([]byte, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("file_type", "stream"); err != nil {
		return nil, "", fmt.Errorf("feishu: encode upload form: %w", err)
	}
	if err := writer.WriteField("file_name", fileName); err != nil {
		return nil, "", fmt.Errorf("feishu: encode upload form: %w", err)
	}
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil {
		return nil, "", fmt.Errorf("feishu: encode upload form: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return nil, "", fmt.Errorf("feishu: encode upload form: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("feishu: encode upload form: %w", err)
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}

type createMessageRequest struct {
	ReceiveID string `json:"receive_id"`
	MsgType   string `json:"msg_type"`
	Content   string `json:"content"`
	UUID      string `json:"uuid,omitempty"`
}

type replyMessageRequest struct {
	MsgType       string `json:"msg_type"`
	Content       string `json:"content"`
	UUID          string `json:"uuid,omitempty"`
	ReplyInThread bool   `json:"reply_in_thread"`
}

type messageResponse struct {
	Data *struct {
		MessageID string `json:"message_id"`
	} `json:"data"`
}

func (c *Client) sendMessage(ctx context.Context, chatID, msgType, content, uuid string) (string, error) {
	request := createMessageRequest{ReceiveID: chatID, MsgType: msgType, Content: content, UUID: uuid}
	query := url.Values{"receive_id_type": {"chat_id"}}
	var response messageResponse
	if err := c.call(ctx, http.MethodPost, "/open-apis/im/v1/messages", query, request, &response); err != nil {
		return "", err
	}
	return responseMessageID(response)
}

func (c *Client) replyMessage(ctx context.Context, messageID, msgType, content, uuid string, inThread bool) (string, error) {
	request := replyMessageRequest{MsgType: msgType, Content: content, UUID: uuid, ReplyInThread: inThread}
	path := "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reply"
	var response messageResponse
	if err := c.call(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return "", err
	}
	return responseMessageID(response)
}

func responseMessageID(response messageResponse) (string, error) {
	if response.Data == nil || response.Data.MessageID == "" {
		return "", &APIError{HTTPStatus: http.StatusOK, Msg: "message response has no message_id"}
	}
	return response.Data.MessageID, nil
}

func textContent(text string) (string, error) {
	encoded, err := json.Marshal(struct {
		Text string `json:"text"`
	}{Text: text})
	if err != nil {
		return "", fmt.Errorf("feishu: encode text content: %w", err)
	}
	return string(encoded), nil
}

// postContent encodes one Markdown body as a Feishu rich-text post. The md tag
// must occupy its own paragraph and no other node may share that paragraph.
func postContent(markdown string) (string, error) {
	type node struct {
		Tag  string `json:"tag"`
		Text string `json:"text"`
	}
	type locale struct {
		Content [][]node `json:"content"`
	}
	encoded, err := json.Marshal(map[string]locale{
		"zh_cn": {Content: [][]node{{{Tag: "md", Text: markdown}}}},
	})
	if err != nil {
		return "", fmt.Errorf("feishu: encode post content: %w", err)
	}
	return string(encoded), nil
}

func fileContent(fileKey string) (string, error) {
	key := strings.TrimSpace(fileKey)
	if key == "" {
		return "", &APIError{HTTPStatus: http.StatusBadRequest, Msg: "file message needs a file key"}
	}
	encoded, err := json.Marshal(struct {
		FileKey string `json:"file_key"`
	}{FileKey: key})
	if err != nil {
		return "", fmt.Errorf("feishu: encode file content: %w", err)
	}
	return string(encoded), nil
}

// requestPayload is an encoded request body and the Content-Type describing
// it. A token-refresh retry resends the same bytes and type, so a multipart
// boundary stays intact.
type requestPayload struct {
	contentType string
	data        []byte
}

func jsonRequestPayload(data []byte) *requestPayload {
	return &requestPayload{contentType: "application/json; charset=utf-8", data: data}
}

// call executes one authenticated request and retries it once with a fresh
// token when Feishu rejects the token that was used.
func (c *Client) call(ctx context.Context, method, path string, query url.Values, body, out any) error {
	var payload *requestPayload
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("feishu: encode request: %w", err)
		}
		payload = jsonRequestPayload(encoded)
	}
	return c.callWithPayload(ctx, method, path, query, payload, out)
}

func (c *Client) callWithPayload(ctx context.Context, method, path string, query url.Values, payload *requestPayload, out any) error {
	endpoint := c.endpoint(path, query)
	usedToken, err := c.sendOnce(ctx, method, endpoint, payload, out)
	if err == nil {
		return nil
	}
	if usedToken == "" || !needsTokenRefresh(err) {
		return err
	}
	c.invalidateToken(usedToken)
	_, err = c.sendOnce(ctx, method, endpoint, payload, out)
	return err
}

func (c *Client) sendOnce(ctx context.Context, method, endpoint string, payload *requestPayload, out any) (string, error) {
	token, err := c.tenantToken(ctx)
	if err != nil {
		return "", err
	}
	result, err := c.do(ctx, method, endpoint, payload, token)
	if err != nil {
		return token, err
	}
	return token, c.checkResult(result, out)
}

// needsTokenRefresh reports whether err means the token used for the request is
// no longer accepted by Feishu.
func needsTokenRefresh(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr == nil {
		return false
	}
	if apiErr.HTTPStatus == http.StatusUnauthorized {
		return true
	}
	switch apiErr.Code {
	case 99991663, 99991671: // tenant/access token invalid
		return true
	default:
		return false
	}
}

// tenantToken returns a valid cached token, joining an in-flight fetch when one
// exists so concurrent sends make a single token request.
func (c *Client) tenantToken(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.tokenMu.Lock()
	if c.token != "" && c.now().Before(c.tokenExpiry) {
		token := c.token
		c.tokenMu.Unlock()
		return token, nil
	}
	if inFlight := c.tokenFetch; inFlight != nil {
		inFlight.waiters++
		c.tokenMu.Unlock()
		select {
		case <-inFlight.done:
			return inFlight.token, inFlight.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	fetch := &tokenFetch{done: make(chan struct{})}
	c.tokenFetch = fetch
	c.tokenMu.Unlock()

	// The fetch outlives the caller that started it: one caller canceled while
	// waiting must not fail the others sharing the request. Its own timeout and
	// the HTTP client bound it instead.
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tokenRequestTimeout)
	token, expiry, err := c.fetchToken(fetchCtx)
	cancel()

	fetch.token, fetch.err = token, err
	c.tokenMu.Lock()
	if err == nil {
		c.token = token
		c.tokenExpiry = expiry
	}
	c.tokenFetch = nil
	c.tokenMu.Unlock()
	close(fetch.done)
	return token, err
}

func (c *Client) invalidateToken(used string) {
	c.tokenMu.Lock()
	if c.token == used {
		c.token = ""
		c.tokenExpiry = time.Time{}
	}
	c.tokenMu.Unlock()
}

func (c *Client) fetchToken(ctx context.Context) (string, time.Time, error) {
	if c.cfg.AppID == "" || c.cfg.AppSecret == "" {
		return "", time.Time{}, errors.New("feishu: app id and app secret are required")
	}
	payload, err := json.Marshal(struct {
		AppID     string `json:"app_id"`
		AppSecret string `json:"app_secret"`
	}{AppID: c.cfg.AppID, AppSecret: c.cfg.AppSecret})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("feishu: encode token request: %w", err)
	}
	endpoint := c.endpoint("/open-apis/auth/v3/tenant_access_token/internal", nil)
	result, err := c.do(ctx, http.MethodPost, endpoint, jsonRequestPayload(payload), "")
	if err != nil {
		return "", time.Time{}, err
	}
	var response struct {
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int    `json:"expire"`
	}
	if err := c.checkResult(result, &response); err != nil {
		return "", time.Time{}, err
	}
	if response.TenantAccessToken == "" {
		return "", time.Time{}, &APIError{HTTPStatus: result.status, Msg: "tenant token response has no token"}
	}
	// Refresh before the token expires, but never let the margin outlive half
	// of a short-lived token.
	ttl := time.Duration(response.Expire) * time.Second
	margin := tokenSafetyMargin
	if ttl/2 < margin {
		margin = ttl / 2
	}
	if margin < 0 {
		margin = 0
	}
	return response.TenantAccessToken, c.now().Add(ttl - margin), nil
}

type httpResult struct {
	status int
	header http.Header
	body   []byte
}

func (c *Client) do(ctx context.Context, method, endpoint string, payload *requestPayload, token string) (*httpResult, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload.data)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("feishu: build request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	if payload != nil {
		request.Header.Set("Content-Type", payload.contentType)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("feishu: request %s %s: %w", method, endpoint, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("feishu: read response: %w", err)
	}
	return &httpResult{status: response.StatusCode, header: response.Header.Clone(), body: raw}, nil
}

type apiEnvelope struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

// checkResult accepts only a 2xx response whose JSON `code` is zero and decodes
// it into out; everything else becomes an *APIError with the headers' retry
// hint attached.
func (c *Client) checkResult(result *httpResult, out any) error {
	retryAfter := retryAfterFromHeader(result.header, c.now())
	var envelope apiEnvelope
	decodeErr := json.Unmarshal(result.body, &envelope)
	successStatus := result.status >= http.StatusOK && result.status < http.StatusMultipleChoices
	if successStatus && decodeErr == nil && envelope.Code == 0 {
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(result.body, out); err != nil {
			return &APIError{HTTPStatus: result.status, Msg: "decode response: " + err.Error(), RetryAfter: retryAfter}
		}
		return nil
	}
	apiErr := &APIError{HTTPStatus: result.status, RetryAfter: retryAfter}
	switch {
	case decodeErr == nil:
		apiErr.Code = envelope.Code
		apiErr.Msg = envelope.Msg
	case successStatus:
		apiErr.Msg = "response is not valid JSON"
	default:
		apiErr.Msg = fmt.Sprintf("response is not valid JSON (HTTP %d)", result.status)
	}
	if apiErr.Msg == "" {
		apiErr.Msg = http.StatusText(result.status)
	}
	return apiErr
}
