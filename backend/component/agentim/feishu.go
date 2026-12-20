package agentim

import (
	"context"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
)

// FeishuTester adapts the channel adapter's BotInfo to the API service's
// credential-test interface.
type FeishuTester struct {
	client *feishu.Client
}

// NewFeishuTester builds a credential tester for one app.
func NewFeishuTester(appID, appSecret string) *FeishuTester {
	return &FeishuTester{client: feishu.NewClient(feishu.Config{AppID: appID, AppSecret: appSecret})}
}

// BotInfo reads the bot identity from Feishu.
func (t *FeishuTester) BotInfo(ctx context.Context) (botName, botOpenID string, err error) {
	info, err := t.client.BotInfo(ctx)
	if err != nil {
		return "", "", err
	}
	return info.AppName, info.OpenID, nil
}
