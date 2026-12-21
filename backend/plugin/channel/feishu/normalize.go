package feishu

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	eventTypeMessage    = "im.message.receive_v1"
	eventTypeCardAction = "card.action.trigger"

	eventTypeChatMemberUserAdded     = "im.chat.member.user.added_v1"
	eventTypeChatMemberUserDeleted   = "im.chat.member.user.deleted_v1"
	eventTypeChatMemberUserWithdrawn = "im.chat.member.user.withdrawn_v1"
)

// EventKind is the normalized event class the product handles.
type EventKind string

const (
	EventMessage       EventKind = "message"
	EventChatLifecycle EventKind = "chat_lifecycle"
	EventCardAction    EventKind = "card_action"
	EventUnknown       EventKind = "unknown"
)

// Mention is one @mention attached to a message.
type Mention struct {
	Key           string
	OpenID        string
	UnionID       string
	Name          string
	MentionedType string
}

// MessageEvent is the normalized form of im.message.receive_v1.
type MessageEvent struct {
	MessageID     string
	ChatID        string
	ChatType      string // "p2p" or "group"
	MessageType   string // "text", "post", ...
	Text          string // human-readable text, mentions replaced with @name
	RawContent    string
	ThreadID      string
	RootID        string
	ParentID      string
	SenderOpenID  string
	SenderUnionID string
	SenderType    string // "user" / "bot"
	Mentions      []Mention
	MentionedBot  bool
	CreateTime    time.Time
}

// CardAction is the normalized form of card.action.trigger.
type CardAction struct {
	OperatorOpenID  string
	OperatorUnionID string
	OpenMessageID   string
	OpenChatID      string
	ActionValue     map[string]any
	Tag             string
}

// ChatLifecycle is the normalized form of an im.chat.* event. Feishu includes
// only the fields relevant to the specific event type, so every field is
// optional; a lifecycle event without chat_id yields an empty ChatID rather
// than a normalization error.
type ChatLifecycle struct {
	EventType          string
	ChatID             string
	OperatorOpenID     string
	OperatorUnionID    string
	Name               string
	ChatMode           string
	ChatType           string
	External           *bool
	AddedUserOpenIDs   []string
	RemovedUserOpenIDs []string
}

// Event is a normalized raw event or card callback. Raw keeps the original
// body exactly; the caller bounds it before storage.
type Event struct {
	EventID   string
	EventType string
	AppID     string
	TenantKey string
	Kind      EventKind
	Message   *MessageEvent
	Card      *CardAction
	Chat      *ChatLifecycle
	Raw       []byte
}

// Normalize parses a raw event or card callback body. eventType selects the
// normalization path; when empty, header.event_type is used. Event types we do
// not process yield EventUnknown with the header fields and Raw preserved.
// Malformed JSON, or a message, card, or chat lifecycle event without an event
// object, is an error.
//
// MentionedBot is true only when a mention carries the bot's open_id. An empty
// botOpenID never matches, so @all and other bots cannot set it.
func Normalize(eventType string, raw []byte, botOpenID string) (*Event, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("feishu: event body is empty")
	}
	if trimmed[0] != '{' {
		return nil, errors.New("feishu: event body is not a JSON object")
	}
	var envelope eventEnvelope
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, fmt.Errorf("feishu: decode event: %w", err)
	}
	effectiveType := eventType
	if effectiveType == "" {
		effectiveType = envelope.Header.EventType
	}
	event := &Event{
		EventID:   envelope.Header.EventID,
		EventType: envelope.Header.EventType,
		AppID:     envelope.Header.AppID,
		TenantKey: envelope.Header.TenantKey,
		Raw:       bytes.Clone(raw),
	}
	if event.EventType == "" {
		event.EventType = effectiveType
	}
	switch {
	case effectiveType == eventTypeMessage:
		message, err := normalizeMessage(envelope.Event, envelope.Header.CreateTime, botOpenID)
		if err != nil {
			return nil, err
		}
		event.Kind = EventMessage
		event.Message = message
	case effectiveType == eventTypeCardAction:
		card, err := normalizeCardAction(envelope.Event)
		if err != nil {
			return nil, err
		}
		event.Kind = EventCardAction
		event.Card = card
	case isChatLifecycleEvent(effectiveType):
		lifecycle, err := normalizeChatLifecycle(envelope.Event, effectiveType)
		if err != nil {
			return nil, err
		}
		event.Kind = EventChatLifecycle
		event.Chat = lifecycle
	default:
		event.Kind = EventUnknown
	}
	return event, nil
}

type eventEnvelope struct {
	Header struct {
		EventID    string `json:"event_id"`
		EventType  string `json:"event_type"`
		AppID      string `json:"app_id"`
		TenantKey  string `json:"tenant_key"`
		CreateTime string `json:"create_time"`
	} `json:"header"`
	Event json.RawMessage `json:"event"`
}

// isChatLifecycleEvent covers the chat, membership and access events Feishu
// delivers under the im.chat namespace.
func isChatLifecycleEvent(eventType string) bool {
	return strings.HasPrefix(eventType, "im.chat.")
}

// rawObject is an event payload object decoded field by field, so one field
// with an unexpected type cannot reject the rest of the event.
type rawObject map[string]json.RawMessage

// normalizeChatLifecycle parses an im.chat.* event body tolerantly. Missing
// fields stay zero; malformed or non-object bodies are errors.
func normalizeChatLifecycle(raw json.RawMessage, eventType string) (*ChatLifecycle, error) {
	body, err := decodeChatLifecycleBody(raw)
	if err != nil {
		return nil, err
	}
	afterChange := rawObjectValue(body, "after_change")
	beforeChange := rawObjectValue(body, "before_change")
	operatorOpenID, operatorUnionID := chatLifecycleOperator(body)
	lifecycle := &ChatLifecycle{
		EventType:       eventType,
		ChatID:          rawString(body, "chat_id"),
		OperatorOpenID:  operatorOpenID,
		OperatorUnionID: operatorUnionID,
		Name: firstNonEmpty(
			rawString(body, "name"),
			rawString(body, "chat_name"),
			rawString(afterChange, "name"),
			rawString(beforeChange, "name"),
		),
		ChatMode: firstNonEmpty(
			rawString(body, "chat_mode"),
			rawString(afterChange, "chat_mode"),
			rawString(beforeChange, "chat_mode"),
		),
		ChatType: firstNonEmpty(
			rawString(body, "chat_type"),
			rawString(afterChange, "chat_type"),
			rawString(beforeChange, "chat_type"),
		),
		External: firstBool(
			rawBool(body, "external"),
			rawBool(afterChange, "external"),
			rawBool(beforeChange, "external"),
		),
	}
	openIDs := chatLifecycleMemberOpenIDs(body)
	if eventType == eventTypeChatMemberUserAdded {
		lifecycle.AddedUserOpenIDs = openIDs
	}
	if eventType == eventTypeChatMemberUserDeleted || eventType == eventTypeChatMemberUserWithdrawn {
		lifecycle.RemovedUserOpenIDs = openIDs
	}
	return lifecycle, nil
}

func decodeChatLifecycleBody(raw json.RawMessage) (rawObject, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, errors.New("feishu: chat lifecycle event has no event body")
	}
	if trimmed[0] != '{' {
		return nil, errors.New("feishu: chat lifecycle event body is not a JSON object")
	}
	var body rawObject
	if err := json.Unmarshal(trimmed, &body); err != nil {
		return nil, fmt.Errorf("feishu: decode chat lifecycle event: %w", err)
	}
	return body, nil
}

// chatLifecycleOperator reads operator_id (falling back to operator) as either
// an object with open_id/union_id or a bare open_id string.
func chatLifecycleOperator(body rawObject) (openID, unionID string) {
	for _, key := range []string{"operator_id", "operator"} {
		operator := rawObjectValue(body, key)
		if operator == nil {
			if openID == "" {
				openID = rawString(body, key)
			}
			continue
		}
		if openID == "" {
			openID = rawString(operator, "open_id")
		}
		if unionID == "" {
			unionID = rawString(operator, "union_id")
		}
	}
	return openID, unionID
}

// chatLifecycleMemberOpenIDs collects the user open_ids of a membership event
// from users[] and the top-level id lists, keeping first-seen order.
func chatLifecycleMemberOpenIDs(body rawObject) []string {
	var openIDs []string
	openIDs = appendUniqueOpenIDs(openIDs, chatLifecycleUserEntries(body)...)
	openIDs = appendUniqueOpenIDs(openIDs, rawStringArray(body, "user_id_list")...)
	openIDs = appendUniqueOpenIDs(openIDs, rawStringArray(body, "open_id_list")...)
	return openIDs
}

func chatLifecycleUserEntries(body rawObject) []string {
	raw, ok := body["users"]
	if !ok {
		return nil
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil
	}
	var openIDs []string
	for _, entry := range entries {
		if openID := chatLifecycleUserEntryOpenID(entry); openID != "" {
			openIDs = append(openIDs, openID)
		}
	}
	return openIDs
}

// chatLifecycleUserEntryOpenID reads one users[] entry. Feishu's current shape
// nests open_id under user_id; alternate payloads put open_id at the top level,
// put the open_id string directly in user_id, or list bare open_id strings.
func chatLifecycleUserEntryOpenID(entry json.RawMessage) string {
	trimmed := bytes.TrimSpace(entry)
	if len(trimmed) == 0 {
		return ""
	}
	if trimmed[0] == '"' {
		var openID string
		if err := json.Unmarshal(trimmed, &openID); err != nil {
			return ""
		}
		return strings.TrimSpace(openID)
	}
	if trimmed[0] != '{' {
		return ""
	}
	var user rawObject
	if err := json.Unmarshal(trimmed, &user); err != nil {
		return ""
	}
	return firstNonEmpty(
		rawString(rawObjectValue(user, "user_id"), "open_id"),
		rawString(user, "open_id"),
		rawString(user, "user_id"),
	)
}

func appendUniqueOpenIDs(dst []string, values ...string) []string {
	for _, value := range values {
		if value == "" || slices.Contains(dst, value) {
			continue
		}
		dst = append(dst, value)
	}
	return dst
}

// rawString decodes a JSON string field, ignoring absent and non-string values.
func rawString(object rawObject, key string) string {
	raw, ok := object[key]
	if !ok {
		return ""
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

// rawBool returns a JSON boolean field, or nil when the field is absent or is
// not a JSON boolean.
func rawBool(object rawObject, key string) *bool {
	raw, ok := object[key]
	if !ok {
		return nil
	}
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		value := true
		return &value
	case "false":
		value := false
		return &value
	default:
		return nil
	}
}

// rawObjectValue decodes a nested JSON object field, returning nil when the
// field is absent or is not an object.
func rawObjectValue(object rawObject, key string) rawObject {
	raw, ok := object[key]
	if !ok {
		return nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var nested rawObject
	if err := json.Unmarshal(trimmed, &nested); err != nil {
		return nil
	}
	return nested
}

// rawStringArray decodes a JSON array field into its trimmed, non-empty string
// entries; non-string entries and non-array values are ignored.
func rawStringArray(object rawObject, key string) []string {
	raw, ok := object[key]
	if !ok {
		return nil
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil
	}
	var values []string
	for _, entry := range entries {
		var value string
		if err := json.Unmarshal(entry, &value); err != nil {
			continue
		}
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func firstBool(values ...*bool) *bool {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

type messagePayload struct {
	Sender struct {
		SenderID struct {
			OpenID  string `json:"open_id"`
			UnionID string `json:"union_id"`
		} `json:"sender_id"`
		SenderType string `json:"sender_type"`
	} `json:"sender"`
	Message struct {
		MessageID   string           `json:"message_id"`
		ChatID      string           `json:"chat_id"`
		ChatType    string           `json:"chat_type"`
		MessageType string           `json:"message_type"`
		Content     string           `json:"content"`
		CreateTime  string           `json:"create_time"`
		ThreadID    string           `json:"thread_id"`
		RootID      string           `json:"root_id"`
		ParentID    string           `json:"parent_id"`
		Mentions    []mentionPayload `json:"mentions"`
	} `json:"message"`
}

type mentionPayload struct {
	Key           string `json:"key"`
	Name          string `json:"name"`
	MentionedType string `json:"mentioned_type"`
	ID            struct {
		OpenID  string `json:"open_id"`
		UnionID string `json:"union_id"`
	} `json:"id"`
}

func normalizeMessage(raw json.RawMessage, headerCreateTime, botOpenID string) (*MessageEvent, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, errors.New("feishu: message event has no event body")
	}
	var payload messagePayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil, fmt.Errorf("feishu: decode message event: %w", err)
	}
	var mentions []Mention
	for _, mention := range payload.Message.Mentions {
		mentions = append(mentions, Mention{
			Key:           strings.TrimSpace(mention.Key),
			OpenID:        strings.TrimSpace(mention.ID.OpenID),
			UnionID:       strings.TrimSpace(mention.ID.UnionID),
			Name:          strings.TrimSpace(mention.Name),
			MentionedType: strings.TrimSpace(mention.MentionedType),
		})
	}
	message := payload.Message
	createTime := parseEventTime(message.CreateTime)
	if createTime.IsZero() {
		createTime = parseEventTime(headerCreateTime)
	}
	return &MessageEvent{
		MessageID:     message.MessageID,
		ChatID:        message.ChatID,
		ChatType:      message.ChatType,
		MessageType:   message.MessageType,
		Text:          extractMessageText(message.MessageType, message.Content, mentions),
		RawContent:    message.Content,
		ThreadID:      message.ThreadID,
		RootID:        message.RootID,
		ParentID:      message.ParentID,
		SenderOpenID:  strings.TrimSpace(payload.Sender.SenderID.OpenID),
		SenderUnionID: strings.TrimSpace(payload.Sender.SenderID.UnionID),
		SenderType:    payload.Sender.SenderType,
		Mentions:      mentions,
		MentionedBot:  mentionsBot(mentions, botOpenID),
		CreateTime:    createTime,
	}, nil
}

func mentionsBot(mentions []Mention, botOpenID string) bool {
	botOpenID = strings.TrimSpace(botOpenID)
	if botOpenID == "" {
		return false
	}
	for _, mention := range mentions {
		if mention.OpenID == botOpenID {
			return true
		}
	}
	return false
}

func extractMessageText(messageType, content string, mentions []Mention) string {
	switch messageType {
	case "text":
		var body struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(content), &body); err != nil {
			return ""
		}
		return replaceMentions(body.Text, mentions)
	case "post":
		return extractPostText(content, mentions)
	default:
		return ""
	}
}

// replaceMentions substitutes @_user_N placeholders with @name in one pass.
// Longest keys go first so a shorter placeholder cannot consume the prefix of a
// longer one, and strings.Replacer never rescans replacement text, so a mention
// name that looks like a placeholder is not replaced again.
func replaceMentions(text string, mentions []Mention) string {
	if text == "" || len(mentions) == 0 {
		return text
	}
	type replacement struct{ key, value string }
	replacements := make([]replacement, 0, len(mentions))
	seen := make(map[string]struct{}, len(mentions))
	for _, mention := range mentions {
		// A mention without a key or name cannot be rendered; its placeholder stays.
		if mention.Key == "" || mention.Name == "" {
			continue
		}
		if _, ok := seen[mention.Key]; ok {
			continue
		}
		seen[mention.Key] = struct{}{}
		replacements = append(replacements, replacement{key: mention.Key, value: "@" + mention.Name})
	}
	if len(replacements) == 0 {
		return text
	}
	slices.SortFunc(replacements, func(a, b replacement) int {
		if len(a.key) != len(b.key) {
			return cmp.Compare(len(b.key), len(a.key))
		}
		return cmp.Compare(a.key, b.key)
	})
	oldNew := make([]string, 0, len(replacements)*2)
	for _, item := range replacements {
		oldNew = append(oldNew, item.key, item.value)
	}
	return strings.NewReplacer(oldNew...).Replace(text)
}

type postBody struct {
	Title   string          `json:"title"`
	Content [][]postSegment `json:"content"`
}

type postSegment struct {
	Tag      string `json:"tag"`
	Text     string `json:"text"`
	Href     string `json:"href"`
	UserID   string `json:"user_id"`
	UserName string `json:"user_name"`
}

// extractPostText renders a rich-text ("post") message as plain text. Feishu
// sends the received form {"title","content":[[...]]} and, on some paths, a
// locale-keyed form {"zh_cn":{...}}; both are accepted. Elements without text
// (images, media) are skipped.
func extractPostText(content string, mentions []Mention) string {
	var post postBody
	if err := json.Unmarshal([]byte(content), &post); err != nil {
		return ""
	}
	if post.Content == nil && post.Title == "" {
		var localized map[string]postBody
		if err := json.Unmarshal([]byte(content), &localized); err != nil {
			return ""
		}
		post = preferredPost(localized)
	}
	var text strings.Builder
	if title := strings.TrimSpace(post.Title); title != "" {
		_, _ = text.WriteString(title)
	}
	for _, paragraph := range post.Content {
		var line strings.Builder
		for _, segment := range paragraph {
			_, _ = line.WriteString(postSegmentText(segment, mentions))
		}
		rendered := strings.TrimSpace(line.String())
		if rendered == "" {
			continue
		}
		if text.Len() > 0 {
			_ = text.WriteByte('\n')
		}
		_, _ = text.WriteString(rendered)
	}
	return replaceMentions(text.String(), mentions)
}

func preferredPost(localized map[string]postBody) postBody {
	for _, locale := range []string{"zh_cn", "en_us"} {
		if post, ok := localized[locale]; ok {
			return post
		}
	}
	locales := slices.Sorted(maps.Keys(localized))
	if len(locales) == 0 {
		return postBody{}
	}
	return localized[locales[0]]
}

func postSegmentText(segment postSegment, mentions []Mention) string {
	switch segment.Tag {
	case "at":
		name := strings.TrimSpace(segment.UserName)
		if name == "" {
			name = mentionName(mentions, strings.TrimSpace(segment.UserID))
		}
		if name == "" {
			return ""
		}
		return "@" + name
	case "a":
		if segment.Text != "" {
			return segment.Text
		}
		return segment.Href
	default:
		return segment.Text
	}
}

func mentionName(mentions []Mention, userID string) string {
	if userID == "" {
		return ""
	}
	for _, mention := range mentions {
		if mention.OpenID == userID || mention.UnionID == userID {
			return mention.Name
		}
	}
	return ""
}

type cardActionPayload struct {
	Operator struct {
		OpenID  string `json:"open_id"`
		UnionID string `json:"union_id"`
	} `json:"operator"`
	Action struct {
		Value json.RawMessage `json:"value"`
		Tag   string          `json:"tag"`
	} `json:"action"`
	Context struct {
		OpenMessageID string `json:"open_message_id"`
		OpenChatID    string `json:"open_chat_id"`
	} `json:"context"`
}

func normalizeCardAction(raw json.RawMessage) (*CardAction, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, errors.New("feishu: card action event has no event body")
	}
	var payload cardActionPayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil, fmt.Errorf("feishu: decode card action event: %w", err)
	}
	var value map[string]any
	// Cards may send a non-object action value; ActionValue only carries
	// key/value maps, so anything else is left nil.
	if valueJSON := bytes.TrimSpace(payload.Action.Value); len(valueJSON) > 0 && valueJSON[0] == '{' {
		if err := json.Unmarshal(valueJSON, &value); err != nil {
			return nil, fmt.Errorf("feishu: decode card action value: %w", err)
		}
	}
	return &CardAction{
		OperatorOpenID:  strings.TrimSpace(payload.Operator.OpenID),
		OperatorUnionID: strings.TrimSpace(payload.Operator.UnionID),
		OpenMessageID:   payload.Context.OpenMessageID,
		OpenChatID:      payload.Context.OpenChatID,
		ActionValue:     value,
		Tag:             payload.Action.Tag,
	}, nil
}

// parseEventTime accepts seconds, milliseconds, microseconds or nanoseconds and
// returns UTC. Feishu sends milliseconds in message payloads and either
// milliseconds or microseconds in headers; an unparsable value is zero.
func parseEventTime(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	number, err := strconv.ParseInt(value, 10, 64)
	if err != nil || number <= 0 {
		return time.Time{}
	}
	switch {
	case number >= 1e17:
		return time.Unix(0, number).UTC()
	case number >= 1e14:
		return time.UnixMicro(number).UTC()
	case number >= 1e11:
		return time.UnixMilli(number).UTC()
	default:
		return time.Unix(number, 0).UTC()
	}
}
