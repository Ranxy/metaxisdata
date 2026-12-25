package linkpreviewrunner

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ranxy/metaxisdata/backend/component/linkpreview"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func rowsWithViewers(count, viewers int) []*store.DueFeishuLinkPreview {
	rows := make([]*store.DueFeishuLinkPreview, 0, count)
	for i := range count {
		row := &store.DueFeishuLinkPreview{
			ID:      int64(i + 1),
			AppID:   "cli_app",
			Token:   fmt.Sprintf("token-%d", i),
			Viewers: make([]string, 0, viewers),
		}
		for j := range viewers {
			row.Viewers = append(row.Viewers, fmt.Sprintf("ou_%d_%d", i, j))
		}
		rows = append(rows, row)
	}
	return rows
}

func TestPlanRefreshBatchesPacksAtMostTenTokens(t *testing.T) {
	t.Parallel()
	batches := planRefreshBatches(rowsWithViewers(11, 1))
	if len(batches) != 2 {
		t.Fatalf("batches = %d, want 2", len(batches))
	}
	if len(batches[0].tokens) != maxRefreshTokens || len(batches[1].tokens) != 1 {
		t.Fatalf("token counts = %d then %d", len(batches[0].tokens), len(batches[1].tokens))
	}
	if len(batches[0].openIDs) != maxRefreshTokens {
		t.Fatalf("open_ids = %d, want %d", len(batches[0].openIDs), maxRefreshTokens)
	}
}

func TestPlanRefreshBatchesSplitsOnViewerUnion(t *testing.T) {
	t.Parallel()
	first := &store.DueFeishuLinkPreview{ID: 1, Token: "t1", Viewers: make([]string, 0, 60)}
	for i := range 60 {
		first.Viewers = append(first.Viewers, fmt.Sprintf("ou_%d", i))
	}
	// Second row shares half of the first row's viewers and adds 60 new ones:
	// 90 distinct under one token, then 30 more would cross 100.
	second := &store.DueFeishuLinkPreview{ID: 2, Token: "t2", Viewers: make([]string, 0, 90)}
	for i := range 30 {
		second.Viewers = append(second.Viewers, fmt.Sprintf("ou_%d", i))
	}
	for i := 60; i < 120; i++ {
		second.Viewers = append(second.Viewers, fmt.Sprintf("ou_%d", i))
	}
	batches := planRefreshBatches([]*store.DueFeishuLinkPreview{first, second})
	if len(batches) != 2 {
		t.Fatalf("batches = %d, want 2", len(batches))
	}
	if len(batches[0].openIDs) != 60 || len(batches[1].openIDs) != 90 {
		t.Fatalf("open_ids = %d then %d", len(batches[0].openIDs), len(batches[1].openIDs))
	}
}

func TestPlanRefreshBatchesDeduplicatesViewers(t *testing.T) {
	t.Parallel()
	shared := make([]string, 0, 50)
	for i := range 50 {
		shared = append(shared, fmt.Sprintf("ou_%d", i))
	}
	rows := []*store.DueFeishuLinkPreview{
		{ID: 1, Token: "t1", Viewers: shared},
		{ID: 2, Token: "t2", Viewers: shared},
	}
	batches := planRefreshBatches(rows)
	if len(batches) != 1 {
		t.Fatalf("batches = %d, want 1", len(batches))
	}
	if len(batches[0].tokens) != 2 || len(batches[0].openIDs) != 50 {
		t.Fatalf("tokens/open_ids = %d/%d, want 2/50", len(batches[0].tokens), len(batches[0].openIDs))
	}
}

func TestPlanRefreshBatchesSkipsRowsWithoutViewersAndCapsViewers(t *testing.T) {
	t.Parallel()
	empty := &store.DueFeishuLinkPreview{ID: 1, Token: "none"}
	large := &store.DueFeishuLinkPreview{ID: 2, Token: "t2", Viewers: make([]string, 0, 120)}
	for i := range 120 {
		large.Viewers = append(large.Viewers, fmt.Sprintf("ou_%d", i))
	}
	batches := planRefreshBatches([]*store.DueFeishuLinkPreview{empty, large})
	if len(batches) != 1 {
		t.Fatalf("batches = %d, want 1", len(batches))
	}
	if len(batches[0].rows) != 1 || batches[0].rows[0].ID != 2 {
		t.Fatalf("rows = %+v", batches[0].rows)
	}
	if len(batches[0].openIDs) != maxRefreshViewers {
		t.Fatalf("open_ids = %d, want %d", len(batches[0].openIDs), maxRefreshViewers)
	}
}

func TestPreviewFingerprintTracksCredentials(t *testing.T) {
	t.Parallel()
	a := previewFingerprint("app", "secret-a", "https://open.feishu.cn")
	b := previewFingerprint("app", "secret-b", "https://open.feishu.cn")
	c := previewFingerprint("app", "secret-a", "https://open.larksuite.com")
	if a == b || a == c || b == c {
		t.Fatalf("fingerprints did not change with credentials: %q %q %q", a, b, c)
	}
	if a == "" || len(a) != 64 {
		t.Fatalf("fingerprint = %q", a)
	}
}

func TestConnectionExitMarksStatusDisconnectedAndKeepsError(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	board := linkpreview.NewStatusBoard()
	board.SetConnection("idp", false, "websocket closed", at)
	runner := &Runner{
		status:      board,
		now:         func() time.Time { return at.Add(time.Second) },
		connections: map[string]*previewConnection{"idp": {fingerprint: "fp"}},
		retry:       map[string]retryState{},
	}
	runner.connectionExited("idp", runner.connections["idp"])
	got := board.Connection("idp")
	if got.Connected || got.Error != "websocket closed" || !got.At.Equal(at.Add(time.Second)) {
		t.Fatalf("connection after exit = %+v", got)
	}
	if _, ok := runner.retry["idp"]; !ok {
		t.Fatal("a failed connection should schedule a retry")
	}
}

func TestSetConnectionIfCurrentRejectsAReplacedConnection(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	board := linkpreview.NewStatusBoard()
	current := &previewConnection{fingerprint: "current"}
	replaced := &previewConnection{fingerprint: "old"}
	runner := &Runner{
		status:      board,
		now:         func() time.Time { return at },
		connections: map[string]*previewConnection{"idp": current},
	}
	if runner.setConnectionIfCurrent("idp", replaced, true, "") {
		t.Fatal("a replaced connection must not update status")
	}
	if got := board.Connection("idp"); got.Connected || !got.At.IsZero() {
		t.Fatalf("status changed by a stale connection: %+v", got)
	}
	if !runner.setConnectionIfCurrent("idp", current, true, "") {
		t.Fatal("the current connection should update status")
	}
	if got := board.Connection("idp"); !got.Connected || !got.At.Equal(at) {
		t.Fatalf("current connection status = %+v", got)
	}
}

func TestRedactFeishuIDs(t *testing.T) {
	t.Parallel()
	const raw = "batch_update rejected for open_id=ou_abc123, chat=oc_chat_1, message=om_msg_1, union=on_union_1, app=cli_keep"
	got := redactFeishuIDs(raw)
	if strings.Contains(got, "ou_abc123") || strings.Contains(got, "oc_chat_1") || strings.Contains(got, "om_msg_1") || strings.Contains(got, "on_union_1") {
		t.Fatalf("identifiers were not redacted: %q", got)
	}
	if !strings.Contains(got, "[redacted]") || !strings.Contains(got, "cli_keep") {
		t.Fatalf("redaction result = %q", got)
	}
}
