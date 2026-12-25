package linkpreview

import (
	"strings"
	"testing"
	"time"
)

func TestStatusBoardTracksConnectionAndLastPreview(t *testing.T) {
	t.Parallel()
	board := NewStatusBoard()
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

	board.SetConnection("feishu-preview", false, "", at)
	if got := board.Connection("feishu-preview"); got.Connected || got.Error != "" || !got.At.Equal(at) {
		t.Fatalf("initial connection = %+v", got)
	}
	board.SetConnection("feishu-preview", true, "", at.Add(time.Second))
	if got := board.Connection("feishu-preview"); !got.Connected || got.Error != "" {
		t.Fatalf("connected = %+v", got)
	}
	board.SetConnection("feishu-preview", false, "websocket closed", at.Add(2*time.Second))
	board.Disconnect("feishu-preview", at.Add(3*time.Second))
	got := board.Connection("feishu-preview")
	if got.Connected || got.Error != "websocket closed" || !got.At.Equal(at.Add(3*time.Second)) {
		t.Fatalf("disconnect kept error = %+v", got)
	}
	if got := board.Connection("other-idp"); got.Connected || !got.At.IsZero() {
		t.Fatalf("unrelated provider = %+v", got)
	}

	board.RecordPreview("cli_a", "ok", "issue", at.Add(4*time.Second))
	board.RecordPreview("cli_b", "unlinked", "report", at.Add(5*time.Second))
	if got := board.LastPreview("cli_a"); got.Outcome != "ok" || got.Kind != "issue" || !got.At.Equal(at.Add(4*time.Second)) {
		t.Fatalf("last preview cli_a = %+v", got)
	}
	if got := board.LastPreview("cli_b"); got.Outcome != "unlinked" || got.Kind != "report" {
		t.Fatalf("last preview cli_b = %+v", got)
	}
	if got := board.LastPreview("cli_unknown"); !got.At.IsZero() || got.Outcome != "" {
		t.Fatalf("unknown app = %+v", got)
	}
}

func TestStatusBoardBoundsConnectionErrors(t *testing.T) {
	t.Parallel()
	board := NewStatusBoard()
	board.SetConnection("idp", false, strings.Repeat("x", maxStatusErrorRunes+50), time.Now())
	got := board.Connection("idp")
	if len([]rune(got.Error)) != maxStatusErrorRunes+1 || !strings.HasSuffix(got.Error, "…") {
		t.Fatalf("error length = %d", len([]rune(got.Error)))
	}
}
