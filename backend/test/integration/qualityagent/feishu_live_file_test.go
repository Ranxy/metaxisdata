//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
)

// TestFeishuLiveFileUpload uploads Markdown and CSV bytes through the real
// adapter and sends them to the configured test chat. It is skipped unless the
// same live Feishu environment as TestFeishuLiveEndToEnd is set and the app has
// im:resource:upload or im:resource in a published version.
func TestFeishuLiveFileUpload(t *testing.T) {
	appID, appSecret, baseDomain, chatID := requireLiveFeishuE2E(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := feishu.NewClient(feishu.Config{AppID: appID, AppSecret: appSecret, BaseDomain: baseDomain})

	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	files := []struct {
		name string
		data []byte
	}{
		{name: "live-upload-" + stamp + ".md", data: []byte("# Live Feishu file upload\n\nMarkdown delivery check.\n")},
		{name: "live-upload-" + stamp + ".csv", data: []byte("column,value\nstatus,ok\n")},
	}
	for index, file := range files {
		fileKey, err := client.UploadFile(ctx, file.name, file.data)
		require.NoError(t, err, "upload %s", file.name)
		require.NotEmpty(t, fileKey)
		messageID, err := client.SendFile(ctx, chatID, fileKey, fmt.Sprintf("live-file-%s-%d", stamp, index))
		require.NoError(t, err, "send %s", file.name)
		require.NotEmpty(t, messageID)
		t.Logf("uploaded and sent %s as message %s", file.name, messageID)
	}
}
