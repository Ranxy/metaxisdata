//go:build integration

package qualityagent

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
)

// TestFeishuLiveCredentials exercises the adapter against a real Feishu tenant.
// It is skipped unless the operator supplies a test app's credentials:
//
//	METAXISDATA_FEISHU_TEST_APP_ID=cli_...
//	METAXISDATA_FEISHU_TEST_APP_SECRET=...
//	METAXISDATA_FEISHU_TEST_CHAT_ID=oc_...   (optional)
//
// The test reads the bot identity, the chats the bot is in and, when a chat is
// supplied, its metadata; it sends no message. It also opens and closes the
// long connection to prove the app's event mode is usable. Credentials are
// never printed.
func TestFeishuLiveCredentials(t *testing.T) {
	appID := os.Getenv("METAXISDATA_FEISHU_TEST_APP_ID")
	appSecret := os.Getenv("METAXISDATA_FEISHU_TEST_APP_SECRET")
	if appID == "" || appSecret == "" {
		t.Skip("set METAXISDATA_FEISHU_TEST_APP_ID and METAXISDATA_FEISHU_TEST_APP_SECRET to run the live Feishu check")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := feishu.NewClient(feishu.Config{AppID: appID, AppSecret: appSecret})
	bot, err := client.BotInfo(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, bot.OpenID)
	require.NotEmpty(t, bot.AppName)

	chats, err := client.ListChats(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, chats, "the bot must be in at least one chat for the group integration")
	if chatID := os.Getenv("METAXISDATA_FEISHU_TEST_CHAT_ID"); chatID != "" {
		chat, err := client.ChatInfo(ctx, chatID)
		require.NoError(t, err)
		require.Equal(t, chatID, chat.ChatID)
		require.Equal(t, "group", chat.ChatMode)
		listed := false
		for _, item := range chats {
			if item.ChatID == chatID {
				listed = true
				require.False(t, item.External, "the integration chat must stay internal")
				break
			}
		}
		require.True(t, listed, "ListChats must include the configured group")
	}

	ready := make(chan struct{}, 1)
	connCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- feishu.RunLongConnection(connCtx, feishu.Config{
			AppID:     appID,
			AppSecret: appSecret,
			BotOpenID: bot.OpenID,
			OnReady: func() {
				select {
				case ready <- struct{}{}:
				default:
				}
			},
		}, func(context.Context, *feishu.Event) {})
	}()
	select {
	case <-ready:
	case err := <-done:
		require.NoError(t, err, "the Feishu long connection ended before it was ready")
	case <-time.After(20 * time.Second):
		stop()
		t.Fatal("the Feishu long connection did not become ready")
	}
	stop()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the Feishu long connection did not stop")
	}

	t.Logf("Feishu live check passed: app=%s bot_open_id=%s", bot.AppName, bot.OpenID)
}
