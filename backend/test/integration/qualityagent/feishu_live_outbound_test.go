//go:build integration

package qualityagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
)

// TestFeishuLiveOutboundAndCardUpdate sends real messages to the configured
// test chat: a card, the PATCH that updates it, a text and a threaded reply. It
// is the live check for the adapter's write path, which unit tests can only
// exercise against a fake HTTP server. It is skipped unless credentials and a
// disposable chat are supplied:
//
//	METAXISDATA_FEISHU_TEST_APP_ID=cli_...
//	METAXISDATA_FEISHU_TEST_APP_SECRET=...
//	METAXISDATA_FEISHU_TEST_CHAT_ID=oc_...
//	METAXISDATA_FEISHU_TEST_BASE_DOMAIN=https://open.feishu.cn   (optional)
func TestFeishuLiveOutboundAndCardUpdate(t *testing.T) {
	appID := os.Getenv("METAXISDATA_FEISHU_TEST_APP_ID")
	appSecret := os.Getenv("METAXISDATA_FEISHU_TEST_APP_SECRET")
	chatID := os.Getenv("METAXISDATA_FEISHU_TEST_CHAT_ID")
	if appID == "" || appSecret == "" || chatID == "" {
		t.Skip("set METAXISDATA_FEISHU_TEST_APP_ID, METAXISDATA_FEISHU_TEST_APP_SECRET and METAXISDATA_FEISHU_TEST_CHAT_ID to run the live outbound check")
	}
	baseDomain := strings.TrimRight(os.Getenv("METAXISDATA_FEISHU_TEST_BASE_DOMAIN"), "/")
	if baseDomain == "" {
		baseDomain = "https://open.feishu.cn"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client := feishu.NewClient(feishu.Config{AppID: appID, AppSecret: appSecret, BaseDomain: baseDomain})
	sdk := lark.NewClient(appID, appSecret,
		lark.WithOpenBaseUrl(baseDomain),
		lark.WithLogLevel(larkcore.LogLevelWarn),
		lark.WithReqTimeout(20*time.Second),
	)

	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	cardContent := func(status string) string {
		card := map[string]any{
			"config": map[string]any{"wide_screen_mode": true, "update_multi": true},
			"header": map[string]any{
				"title":    map[string]any{"tag": "plain_text", "content": "metaxisdata live outbound " + stamp},
				"template": "blue",
			},
			"elements": []any{
				map[string]any{"tag": "div", "text": map[string]any{"tag": "plain_text", "content": "card status: " + status}},
			},
		}
		encoded, err := json.Marshal(card)
		require.NoError(t, err)
		return string(encoded)
	}

	cardMessageID, err := client.SendCard(ctx, chatID, cardContent("before-update"), "live-card-"+stamp)
	require.NoError(t, err, "sending an interactive card to the test chat must succeed")
	require.Eventually(t, func() bool {
		content, err := liveMessageContent(ctx, sdk, cardMessageID)
		return err == nil && strings.Contains(content, "before-update")
	}, 10*time.Second, 200*time.Millisecond, "the sent card never became readable")

	require.NoError(t, client.UpdateCard(ctx, cardMessageID, cardContent("after-update")),
		"the real card PATCH must succeed")
	require.Eventually(t, func() bool {
		content, err := liveMessageContent(ctx, sdk, cardMessageID)
		return err == nil && strings.Contains(content, "after-update") && !strings.Contains(content, "before-update")
	}, 10*time.Second, 200*time.Millisecond, "the real card PATCH never changed the message content")

	textMessageID, err := client.SendText(ctx, chatID, "metaxisdata live text "+stamp, "live-text-"+stamp)
	require.NoError(t, err, "sending a text message to the test chat must succeed")
	require.Eventually(t, func() bool {
		content, err := liveMessageContent(ctx, sdk, textMessageID)
		return err == nil && strings.Contains(content, "metaxisdata live text "+stamp)
	}, 10*time.Second, 200*time.Millisecond, "the sent text never became readable")

	replyMessageID, err := client.ReplyText(ctx, textMessageID, "metaxisdata live thread reply "+stamp, "live-reply-"+stamp, true)
	require.NoError(t, err, "sending a threaded reply to the test chat must succeed")
	require.Eventually(t, func() bool {
		content, err := liveMessageContent(ctx, sdk, replyMessageID)
		return err == nil && strings.Contains(content, "metaxisdata live thread reply "+stamp)
	}, 10*time.Second, 200*time.Millisecond, "the sent thread reply never became readable")

	t.Logf("Feishu live outbound check passed: card=%s text=%s reply=%s", cardMessageID, textMessageID, replyMessageID)
}

func liveMessageContent(ctx context.Context, sdk *lark.Client, messageID string) (string, error) {
	request := larkim.NewGetMessageReqBuilder().MessageId(messageID).Build()
	response, err := sdk.Im.Message.Get(ctx, request)
	if err != nil {
		return "", err
	}
	if !response.Success() {
		return "", fmt.Errorf("feishu get message rejected: code=%d msg=%s", response.Code, response.Msg)
	}
	if response.Data == nil || len(response.Data.Items) == 0 || response.Data.Items[0].Body == nil || response.Data.Items[0].Body.Content == nil {
		return "", errors.New("feishu get message returned no content")
	}
	return *response.Data.Items[0].Body.Content, nil
}
