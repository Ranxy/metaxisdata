package agentim

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// outboxClaimLimit bounds how many chunks one pass leases.
	outboxClaimLimit = 20
	// outboxLease bounds how long a claimed chunk stays SENDING after a crash.
	outboxLease = 5 * time.Minute
	// outboxMaxErrorBytes bounds the stored failure text.
	outboxMaxErrorBytes = 1024
	// defaultOutboundSendInterval keeps one bot under Feishu's 5 QPS per-chat
	// send limit with a wide margin. SetSendInterval(0) disables the wait.
	defaultOutboundSendInterval = 200 * time.Millisecond
	// outboxMaxFileNameRunes bounds a file message's display name. Agent file
	// names are already capped at upload; report titles are longer.
	outboxMaxFileNameRunes = 120
)

// OutboundClient is the Feishu send surface the worker uses. *feishu.Client
// implements it; tests use a fake.
type OutboundClient interface {
	SendText(ctx context.Context, chatID, text, uuid string) (string, error)
	SendPost(ctx context.Context, chatID, markdown, uuid string) (string, error)
	SendCard(ctx context.Context, chatID, cardJSON, uuid string) (string, error)
	ReplyText(ctx context.Context, messageID, text, uuid string, inThread bool) (string, error)
	ReplyPost(ctx context.Context, messageID, markdown, uuid string, inThread bool) (string, error)
	ReplyCard(ctx context.Context, messageID, cardJSON, uuid string, inThread bool) (string, error)
	UploadFile(ctx context.Context, fileName string, data []byte) (fileKey string, err error)
	SendFile(ctx context.Context, chatID, fileKey, uuid string) (messageID string, err error)
	ReplyFile(ctx context.Context, messageID, fileKey, uuid string, inThread bool) (newMessageID string, err error)
	UpdateCard(ctx context.Context, messageID, cardJSON string) error
}

// OutboundClientFactory builds a client for one app credential pair.
type OutboundClientFactory func(appID, appSecret string) OutboundClient

// OutboxWorker delivers queued channel messages. It is the only sender of
// externally mirrored messages; a failed send is retried with backoff unless
// the platform rejected it permanently.
type OutboxWorker struct {
	store        *store.Store
	factory      OutboundClientFactory
	fileStore    *filestore.Registry
	metrics      *metrics.Metrics
	now          func() time.Time
	clients      map[int64]cachedOutboundClient
	sendInterval time.Duration
	sendMu       sync.Mutex
	sentAt       map[string]time.Time
	sleep        func(ctx context.Context, d time.Duration) error
}

type cachedOutboundClient struct {
	updatedAt time.Time
	client    OutboundClient
}

// NewOutboxWorker builds the outbox worker. A nil factory falls back to the
// real Feishu client.
func NewOutboxWorker(stores *store.Store) *OutboxWorker {
	return &OutboxWorker{
		store: stores,
		factory: func(appID, appSecret string) OutboundClient {
			return feishu.NewClient(feishu.Config{AppID: appID, AppSecret: appSecret})
		},
		now:          func() time.Time { return time.Now().UTC() },
		clients:      map[int64]cachedOutboundClient{},
		sendInterval: defaultOutboundSendInterval,
		sentAt:       map[string]time.Time{},
		sleep:        sleepContext,
	}
}

// SetClientFactory replaces the send client, for tests and alternate
// deployments.
func (w *OutboxWorker) SetClientFactory(factory OutboundClientFactory) {
	if factory != nil {
		w.factory = factory
	}
}

// SetFileStore wires the storage backend that holds delivered file and report
// bytes. Without it a file row fails with a clear error; text delivery still
// works.
func (w *OutboxWorker) SetFileStore(registry *filestore.Registry) {
	w.fileStore = registry
}

// SetMetrics wires channel delivery counters. Nil disables instrumentation.
func (w *OutboxWorker) SetMetrics(m *metrics.Metrics) {
	w.metrics = m
}

// SetSendInterval overrides the per-chat spacing between outbound sends. Zero
// disables it, which tests and alternate transports may want.
func (w *OutboxWorker) SetSendInterval(interval time.Duration) {
	w.sendInterval = interval
}

// waitForChat blocks until the chat may receive another outbound message. The
// outbox worker is the process's only sender, so an in-memory timestamp is
// enough to stay under Feishu's per-chat limit; a restart may send one message
// sooner, which the platform's own rate limit absorbs.
func (w *OutboxWorker) waitForChat(ctx context.Context, channelID int64, chatID string) error {
	if w.sendInterval <= 0 {
		return nil
	}
	key := chatSendKey(channelID, chatID)
	w.sendMu.Lock()
	last := w.sentAt[key]
	w.sendMu.Unlock()
	if last.IsZero() {
		return nil
	}
	wait := w.sendInterval - w.now().Sub(last)
	if wait <= 0 {
		return nil
	}
	return w.sleep(ctx, wait)
}

func (w *OutboxWorker) markSent(channelID int64, chatID string) {
	if w.sendInterval <= 0 {
		return
	}
	key := chatSendKey(channelID, chatID)
	w.sendMu.Lock()
	w.sentAt[key] = w.now()
	w.sendMu.Unlock()
}

// chatSendKey scopes the spacing to one chat on one channel: two apps sending
// to the same chat are separate QPS budgets.
func chatSendKey(channelID int64, chatID string) string {
	return fmt.Sprintf("%d:%s", channelID, chatID)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Process runs one claim-and-send pass. A per-row failure is recorded on the
// row and never stops the rest of the batch.
func (w *OutboxWorker) Process(ctx context.Context) error {
	now := w.now()
	if _, err := w.store.RecoverStaleQualityAgentOutboundMessages(ctx, now, outboxLease); err != nil {
		return err
	}
	messages, err := w.store.ClaimQualityAgentOutboundMessages(ctx, now, outboxClaimLimit)
	if err != nil {
		return err
	}
	for _, message := range messages {
		if ctx.Err() != nil {
			// Leaving the remaining claimed rows SENDING is harmless: the next pass
			// recovers them after the lease, and a shutdown should not send more.
			return ctx.Err()
		}
		if err := w.attempt(ctx, message); err != nil {
			slog.Warn("failed to process an outbound agent message",
				slog.Int64("outbound", message.ID), log.WithError(err))
		}
	}
	if pending, countErr := w.store.CountPendingQualityAgentOutboundMessages(ctx); countErr == nil {
		w.metrics.SetAgentOutboundPending(pending)
	}
	return nil
}

func (w *OutboxWorker) attempt(ctx context.Context, message *store.QualityAgentOutboundMessage) error {
	now := w.now()
	channel, err := w.store.GetQualityAgentChannelByID(ctx, message.ChannelID)
	if err != nil {
		return err
	}
	if channel == nil {
		return w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED, "", "the channel no longer exists", now)
	}
	if channel.Status != storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED {
		return w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED, "", "the channel is disabled", now)
	}
	if message.ConversationBindingID != nil {
		binding, findErr := w.store.GetQualityAgentConversationBindingByID(ctx, *message.ConversationBindingID)
		if findErr != nil {
			return findErr
		}
		if binding == nil || binding.Status != storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE {
			return w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED, "", "the conversation binding is no longer active", now)
		}
	}
	if message.Kind == storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD_UPDATE {
		stale, staleErr := w.staleApprovalCardUpdate(ctx, channel, message)
		if staleErr != nil {
			return w.retryOrFail(ctx, message, &transientOutboxError{err: staleErr}, now)
		}
		if stale {
			return w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED, "", "superseded by a newer approval card update", now)
		}
	}
	client, err := w.clientFor(ctx, channel)
	if err != nil {
		return w.retryOrFail(ctx, message, err, now)
	}
	if isOutboundFileKind(message.Kind) {
		return w.attemptFile(ctx, client, channel, message, now)
	}
	content, err := w.renderContent(ctx, message)
	if err != nil {
		return w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED, "", err.Error(), now)
	}
	if err := w.waitForChat(ctx, message.ChannelID, message.ExternalChatID); err != nil {
		return err
	}
	externalID, err := w.send(ctx, client, message, content)
	w.markSent(message.ChannelID, message.ExternalChatID)
	if err != nil && message.Kind != storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD_UPDATE &&
		message.ReplyToExternalID != "" && feishu.ClassifyError(err) == feishu.ErrorKindThreadUnsupported {
		// A chat that cannot hold threads still gets the answer as a normal
		// message instead of being silenced.
		if waitErr := w.waitForChat(ctx, message.ChannelID, message.ExternalChatID); waitErr != nil {
			return waitErr
		}
		externalID, err = w.sendNew(ctx, client, message, content)
		w.markSent(message.ChannelID, message.ExternalChatID)
	}
	if err != nil {
		return w.retryOrFail(ctx, message, err, now)
	}
	if err := w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, externalID, "", now); err != nil {
		return err
	}
	if message.RoomMessageID != nil {
		if linkErr := w.store.SetQualityAgentRoomMessageExternalIDs(ctx, *message.RoomMessageID, externalID, ""); linkErr != nil {
			slog.Warn("failed to record the delivered message id on the room message",
				slog.Int64("room_message", *message.RoomMessageID), log.WithError(linkErr))
		}
	}
	return nil
}

// staleApprovalCardUpdate reports whether a queued approval card update was
// overtaken by a newer approval revision. The card update key carries the
// revision it was built from; a later decision or execution changes the approval
// revision, so an older row must not patch the card back to its former state.
func (w *OutboxWorker) staleApprovalCardUpdate(ctx context.Context, channel *store.QualityAgentChannelMessage, message *store.QualityAgentOutboundMessage) (bool, error) {
	if channel == nil || channel.AgentID <= 0 {
		return false, nil
	}
	resourceID, revision, ok := approvalCardUpdateTarget(message.IdempotencyKey)
	if !ok {
		return false, nil
	}
	approval, err := w.store.GetQualityAgentActionApproval(ctx, channel.AgentID, resourceID)
	if err != nil {
		return false, err
	}
	if approval == nil {
		return false, nil
	}
	return approval.Revision > revision, nil
}

// attemptFile delivers one uploaded file or report artifact. Uploading is a
// separate step from sending the file message, so a retry replays only this
// row's file; the message text was already its own row.
func (w *OutboxWorker) attemptFile(
	ctx context.Context,
	client OutboundClient,
	channel *store.QualityAgentChannelMessage,
	message *store.QualityAgentOutboundMessage,
	now time.Time,
) error {
	file, err := w.loadOutboundFile(ctx, channel, message)
	if err != nil {
		var transient *transientOutboxError
		if errors.As(err, &transient) {
			return w.retryOrFail(ctx, message, err, now)
		}
		return w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED, "", err.Error(), now)
	}
	fileKey, err := client.UploadFile(ctx, file.name, file.data)
	if err != nil {
		return w.retryOrFail(ctx, message, err, now)
	}
	if err := w.waitForChat(ctx, message.ChannelID, message.ExternalChatID); err != nil {
		return err
	}
	externalID, err := w.sendFile(ctx, client, message, fileKey)
	w.markSent(message.ChannelID, message.ExternalChatID)
	if err != nil && message.ReplyToExternalID != "" && feishu.ClassifyError(err) == feishu.ErrorKindThreadUnsupported {
		if waitErr := w.waitForChat(ctx, message.ChannelID, message.ExternalChatID); waitErr != nil {
			return waitErr
		}
		externalID, err = client.SendFile(ctx, message.ExternalChatID, fileKey, message.UUID)
		w.markSent(message.ChannelID, message.ExternalChatID)
	}
	if err != nil {
		return w.retryOrFail(ctx, message, err, now)
	}
	return w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, externalID, "", now)
}

func (*OutboxWorker) sendFile(
	ctx context.Context,
	client OutboundClient,
	message *store.QualityAgentOutboundMessage,
	fileKey string,
) (string, error) {
	if message.ReplyToExternalID != "" {
		return client.ReplyFile(ctx, message.ReplyToExternalID, fileKey, message.UUID, message.ReplyInThread)
	}
	return client.SendFile(ctx, message.ExternalChatID, fileKey, message.UUID)
}

// outboundFile is one file's resolved bytes and Feishu display name.
type outboundFile struct {
	name string
	data []byte
}

// loadOutboundFile resolves the outbox row's subject. The row carries the API
// resource id in content: a quality_agent_file for FILE and a published report
// for REPORT_FILE. Missing, undelivered, cross-workspace or corrupt bytes are
// terminal; a storage read that might recover is retried.
func (w *OutboxWorker) loadOutboundFile(
	ctx context.Context,
	channel *store.QualityAgentChannelMessage,
	message *store.QualityAgentOutboundMessage,
) (*outboundFile, error) {
	resourceID := strings.TrimSpace(message.Content)
	if resourceID == "" {
		return nil, errors.New("the outbound file has no resource id")
	}
	var (
		name      string
		blobStore string
		blobKey   string
		sizeBytes int64
	)
	switch message.Kind {
	case storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE:
		file, err := w.store.GetQualityAgentFileByResourceID(ctx, resourceID)
		if err != nil {
			if common.ErrorCode(err) == common.NotFound {
				return nil, fmt.Errorf("the file %q no longer exists", resourceID)
			}
			return nil, &transientOutboxError{err: err}
		}
		if file == nil {
			return nil, fmt.Errorf("the file %q no longer exists", resourceID)
		}
		if file.WorkspaceID != channel.WorkspaceID {
			return nil, fmt.Errorf("the file %q belongs to another workspace", resourceID)
		}
		if file.ReadyAt == nil {
			return nil, fmt.Errorf("the file %q is still being stored", resourceID)
		}
		name = outboundFileName(file.DisplayName, "file")
		blobStore, blobKey, sizeBytes = file.BlobStore, file.BlobKey, file.SizeBytes
	case storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_REPORT_FILE:
		report, err := w.store.GetReportByResourceID(ctx, resourceID)
		if err != nil {
			return nil, &transientOutboxError{err: err}
		}
		if report == nil {
			return nil, fmt.Errorf("the report %q no longer exists", resourceID)
		}
		if report.WorkspaceID != channel.WorkspaceID {
			return nil, fmt.Errorf("the report %q belongs to another workspace", resourceID)
		}
		if report.ReadyAt == nil {
			return nil, fmt.Errorf("the report %q is still being stored", resourceID)
		}
		if report.DeletedAt != nil {
			return nil, fmt.Errorf("the report %q was deleted before it was delivered", resourceID)
		}
		name, err = reportOutboundFileName(report)
		if err != nil {
			return nil, err
		}
		blobStore, blobKey, sizeBytes = report.BlobStore, report.BlobKey, report.SizeBytes
	default:
		return nil, fmt.Errorf("unsupported outbound file kind %s", message.Kind)
	}
	if sizeBytes > feishu.MaxUploadBytes {
		return nil, fmt.Errorf("the file is %d bytes, over Feishu's %d-byte upload limit", sizeBytes, feishu.MaxUploadBytes)
	}
	data, err := w.readOutboundBlob(ctx, blobStore, blobKey, sizeBytes)
	if err != nil {
		return nil, err
	}
	return &outboundFile{name: name, data: data}, nil
}

func (w *OutboxWorker) readOutboundBlob(ctx context.Context, storeName, key string, sizeBytes int64) ([]byte, error) {
	if w.fileStore == nil {
		return nil, errors.New("file storage is not configured")
	}
	backend, err := w.fileStore.For(storeName)
	if err != nil {
		return nil, errors.New("the file's storage backend is not available")
	}
	data, err := backend.Get(ctx, key)
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, errors.New("the file's bytes are no longer stored")
		}
		return nil, &transientOutboxError{err: err}
	}
	if int64(len(data)) != sizeBytes {
		return nil, errors.New("the stored file does not match its recorded size")
	}
	if len(data) == 0 {
		return nil, errors.New("the file is empty")
	}
	return data, nil
}

func isOutboundFileKind(kind storepb.QualityAgentOutboundKind) bool {
	switch kind {
	case storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE,
		storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_REPORT_FILE:
		return true
	case storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_UNSPECIFIED,
		storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
		storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD,
		storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD_UPDATE:
		return false
	default:
		return false
	}
}

// reportOutboundFileName names a report file after the report title and its
// registered extension. The title is already bounded by report creation; the
// shared sanitizer bounds the resulting file name again.
func reportOutboundFileName(report *store.ReportMessage) (string, error) {
	if report == nil {
		return "", errors.New("the report is missing")
	}
	format, ok := reportcomponent.FormatForContentType(report.ContentType)
	if !ok || len(format.Extensions) == 0 {
		return "", fmt.Errorf("the report format %q cannot be delivered as a file", report.ContentType)
	}
	extension := format.Extensions[0]
	title := strings.TrimSpace(report.Title)
	if title == "" {
		title = "report"
	}
	title = strings.TrimRight(title, " .")
	if title == "" {
		title = "report"
	}
	if !strings.HasSuffix(strings.ToLower(title), strings.ToLower(extension)) {
		title += extension
	}
	return outboundFileName(title, "report"+extension), nil
}

// outboundFileName turns a display name or report title into a safe Feishu
// file_name: path separators are flattened, control and reserved characters are
// dropped, and the name is bounded while keeping its extension.
func outboundFileName(name, fallback string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case r == '/' || r == '\\':
			return '-'
		case unicode.IsControl(r):
			return -1
		case strings.ContainsRune(`<>:"|?*`, r):
			return -1
		default:
			return r
		}
	}, strings.TrimSpace(name))
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		cleaned = fallback
	}
	if limit := outboxMaxFileNameRunes; utf8.RuneCountInString(cleaned) > limit {
		extension := path.Ext(cleaned)
		extensionRunes := utf8.RuneCountInString(extension)
		if extension != "" && extensionRunes < limit {
			stem := []rune(strings.TrimSuffix(cleaned, extension))
			if stemLimit := limit - extensionRunes; len(stem) > stemLimit {
				stem = stem[:stemLimit]
			}
			cleaned = string(stem) + extension
		} else {
			cleaned = string([]rune(cleaned)[:limit])
		}
	}
	return cleaned
}

func (w *OutboxWorker) clientFor(ctx context.Context, channel *store.QualityAgentChannelMessage) (OutboundClient, error) {
	if cached, ok := w.clients[channel.ID]; ok && cached.updatedAt.Equal(channel.UpdatedAt) {
		return cached.client, nil
	}
	secret, err := w.store.GetQualityAgentChannelSecret(ctx, channel.ID)
	if err != nil {
		return nil, err
	}
	client := w.factory(channel.AppID, secret)
	w.clients[channel.ID] = cachedOutboundClient{updatedAt: channel.UpdatedAt, client: client}
	return client, nil
}

// renderContent adds the readable rendering of an ask answer, the product link
// for a report or attachment, and resolves root-relative product links for the
// Feishu copy. Ordinary prose is left as Markdown for the post message.
func (w *OutboxWorker) renderContent(ctx context.Context, message *store.QualityAgentOutboundMessage) (string, error) {
	content := message.Content
	if message.TranscriptMessageID != nil {
		transcript, err := w.store.GetQualityAgentTranscriptMessageByID(ctx, *message.TranscriptMessageID)
		if err != nil {
			return "", err
		}
		if transcript != nil {
			switch transcript.Intent {
			case storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER:
				content = renderAnswerEnvelope(transcript.Content)
			case storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS:
				content = renderDismissEnvelope(transcript.Content)
			default:
			}
		}
	}
	baseURL := ""
	if message.Kind == storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT {
		baseURL = w.workspaceExternalURL(ctx)
		if message.IncludeOwnerLink && message.ChunkIndex == message.ChunkCount-1 {
			link := w.ownerLink(ctx, message, baseURL)
			if link != "" && !strings.Contains(content, link) {
				if strings.TrimSpace(content) != "" {
					content = strings.TrimRight(content, "\n") + "\n\n" + link
				} else {
					content = link
				}
			}
		}
		content = absolutizeMarkdownLinks(content, baseURL)
	}
	return content, nil
}

func (w *OutboxWorker) workspaceExternalURL(ctx context.Context) string {
	setting, err := w.store.GetWorkspaceGeneralSetting(ctx)
	if err != nil || setting == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(setting.GetExternalUrl()), "/")
}

func (w *OutboxWorker) ownerLink(ctx context.Context, message *store.QualityAgentOutboundMessage, base string) string {
	if message.ConversationID == nil || base == "" {
		return ""
	}
	conversation, err := w.store.GetQualityAgentConversationByID(ctx, *message.ConversationID)
	if err != nil || conversation == nil {
		return ""
	}
	agent, err := w.store.GetQualityAgentByID(ctx, conversation.AgentID)
	if err != nil || agent == nil {
		return ""
	}
	return "[Open in metaxisdata](" + base + "/data-quality/agents/" + conversation.WorkspaceID + "/" + agent.ResourceID + ")"
}

func renderAnswerEnvelope(content string) string {
	envelope, ok := dataquality.ParseAnswerEnvelope(content)
	if !ok {
		return "The owner answered the agent's question in metaxisdata."
	}
	parts := make([]string, 0, len(envelope.Answers))
	for _, answer := range envelope.Answers {
		values := append([]string(nil), answer.Selected...)
		if strings.TrimSpace(answer.Custom) != "" {
			values = append(values, strings.TrimSpace(answer.Custom))
		}
		if len(values) > 0 {
			parts = append(parts, strings.Join(values, ", "))
		}
	}
	if len(parts) == 0 {
		return "The owner answered the agent's question in metaxisdata."
	}
	return "The owner answered the agent's question: " + strings.Join(parts, "; ")
}

func renderDismissEnvelope(content string) string {
	envelope, ok := dataquality.ParseDismissEnvelope(content)
	if !ok {
		return "The owner dismissed the agent's question in metaxisdata."
	}
	text := strings.TrimSpace(envelope.Text)
	if text == "" {
		return "The owner dismissed the agent's question in metaxisdata."
	}
	return "The owner dismissed the agent's question: " + text
}

func (w *OutboxWorker) send(ctx context.Context, client OutboundClient, message *store.QualityAgentOutboundMessage, content string) (string, error) {
	if message.Kind == storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD_UPDATE {
		if strings.TrimSpace(message.ReplyToExternalID) == "" {
			return "", &feishu.APIError{HTTPStatus: 400, Msg: "a card update needs the target message id"}
		}
		if err := client.UpdateCard(ctx, message.ReplyToExternalID, content); err != nil {
			return "", err
		}
		return message.ReplyToExternalID, nil
	}
	if message.ReplyToExternalID != "" {
		if message.Kind == storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD {
			return client.ReplyCard(ctx, message.ReplyToExternalID, content, message.UUID, message.ReplyInThread)
		}
		return client.ReplyPost(ctx, message.ReplyToExternalID, content, message.UUID, message.ReplyInThread)
	}
	return w.sendNew(ctx, client, message, content)
}

func (*OutboxWorker) sendNew(ctx context.Context, client OutboundClient, message *store.QualityAgentOutboundMessage, content string) (string, error) {
	if message.Kind == storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD_UPDATE {
		return "", errors.New("a card update needs a target message")
	}
	if message.Kind == storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD {
		return client.SendCard(ctx, message.ExternalChatID, content, message.UUID)
	}
	return client.SendPost(ctx, message.ExternalChatID, content, message.UUID)
}

// retryOrFail classifies a send failure. A rate limit or transient transport
// error retries with backoff; a DLP, permission or invalid-message refusal is
// terminal and stays visible in last_error.
func (w *OutboxWorker) retryOrFail(ctx context.Context, message *store.QualityAgentOutboundMessage, sendErr error, now time.Time) error {
	text := truncateOutboundError(sendErr.Error())
	if !retryableOutboundError(sendErr) || message.Attempts >= store.QualityAgentOutboundMaxAttempts {
		if finishErr := w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED, "", text, now); finishErr != nil {
			return finishErr
		}
		slog.Warn("an outbound agent message failed permanently",
			slog.Int64("outbound", message.ID), slog.String("error", text))
		return nil
	}
	delay := outboundRetryBackoff(message.Attempts)
	if after := feishu.RetryAfter(sendErr); after > delay {
		delay = after
	}
	return w.finish(ctx, message, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING, "", text, now.Add(delay))
}

// retryableOutboundError widens the adapter's classification to a raw HTTP
// transport error (for example a refused connection), which the adapter leaves
// unclassified because it cannot tell a network outage from bad configuration.
// A request that never left this process is always safe to retry.
func retryableOutboundError(err error) bool {
	if feishu.IsRetryable(err) {
		return true
	}
	var transient *transientOutboxError
	if errors.As(err, &transient) {
		return true
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}

// transientOutboxError marks a store or storage read that may recover, such as
// a database connection failure while resolving a file's bytes. The adapter's
// own API errors keep their own classification.
type transientOutboxError struct {
	err error
}

func (e *transientOutboxError) Error() string {
	return e.err.Error()
}

func (e *transientOutboxError) Unwrap() error {
	return e.err
}

func outboundRetryBackoff(attempts int32) time.Duration {
	switch attempts {
	case 1:
		return time.Minute
	case 2:
		return 5 * time.Minute
	case 3:
		return 15 * time.Minute
	case 4:
		return time.Hour
	default:
		return 6 * time.Hour
	}
}

func (w *OutboxWorker) finish(ctx context.Context, message *store.QualityAgentOutboundMessage, state storepb.QualityAgentOutboundState, externalID, lastError string, next time.Time) error {
	if err := w.store.FinishQualityAgentOutboundMessage(ctx, message.ID, state, externalID, lastError, next); err != nil {
		return err
	}
	w.metrics.CountAgentChannelOutbound(outboundKindLabel(message.Kind), outboundOutcomeLabel(state))
	return nil
}

func outboundKindLabel(kind storepb.QualityAgentOutboundKind) string {
	switch kind {
	case storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD:
		return metrics.AgentChannelKindCard
	case storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD_UPDATE:
		return metrics.AgentChannelKindCardUpdate
	case storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE,
		storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_REPORT_FILE:
		return metrics.AgentChannelKindFile
	default:
		return metrics.AgentChannelKindText
	}
}

func outboundOutcomeLabel(state storepb.QualityAgentOutboundState) string {
	switch state {
	case storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT:
		return metrics.AgentChannelOutboundSent
	case storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING:
		return metrics.AgentChannelOutboundRetry
	case storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED:
		return metrics.AgentChannelOutboundCancelled
	default:
		return metrics.AgentChannelOutboundFailed
	}
}

func truncateOutboundError(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= outboxMaxErrorBytes {
		return value
	}
	runes := []rune(value)
	if len(runes) <= outboxMaxErrorBytes {
		return value
	}
	return string(runes[:outboxMaxErrorBytes]) + "…"
}
