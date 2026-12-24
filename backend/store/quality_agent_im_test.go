package store

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestSplitQualityAgentOutboundTextKeepsShortTextWhole(t *testing.T) {
	t.Parallel()

	require.Equal(t, []string{"hello"}, splitQualityAgentOutboundText("hello", 10))
	require.Empty(t, splitQualityAgentOutboundText("", 10))
}

// A long message is split below the platform limit, preferring a paragraph
// boundary, and every rune arrives exactly once.
func TestSplitQualityAgentOutboundTextPrefersParagraphBoundaries(t *testing.T) {
	t.Parallel()

	text := strings.Repeat("a", 5) + "\n" + strings.Repeat("b", 5) + "\n" + strings.Repeat("c", 5)
	chunks := splitQualityAgentOutboundText(text, 12)
	require.Equal(t, []string{"aaaaa\nbbbbb\n", "ccccc"}, chunks)
	require.Equal(t, text, strings.Join(chunks, ""))

	// A rune boundary is never split, and a long word still chunks.
	long := strings.Repeat("数", 13)
	chunks = splitQualityAgentOutboundText(long, 5)
	require.Equal(t, []string{"数数数数数", "数数数数数", "数数数"}, chunks)
	require.Equal(t, long, strings.Join(chunks, ""))
}

func TestSplitQualityAgentOutboundTextKeepsMarkdownBlocksWhole(t *testing.T) {
	t.Parallel()

	content := "alpha\n\nbeta\n\ngamma"
	chunks := splitQualityAgentOutboundText(content, 9)
	require.Equal(t, []string{"alpha\n\n", "beta\n\n", "gamma"}, chunks)
	require.Equal(t, content, strings.Join(chunks, ""))
}

func TestSplitQualityAgentOutboundTextKeepsFencedCodeWithBlankLines(t *testing.T) {
	t.Parallel()

	content := "intro\n\n```md\none\n\ntwo\n```\n\noutro"
	chunks := splitQualityAgentOutboundText(content, 21)
	require.Equal(t, content, strings.Join(chunks, ""))
	require.Equal(t, "```md\none\n\ntwo\n```\n\n", chunks[1])
}

func TestQualityAgentRoomContentFallsBackForReportAndAttachments(t *testing.T) {
	t.Parallel()

	report := &QualityAgentTranscriptMessage{
		Role:    storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Reports: []*ReportMessage{{Title: "Weekly patrol"}},
	}
	require.Equal(t, "Report ready: Weekly patrol", qualityAgentRoomContent(report))
	report.Reports = nil
	report.Attachments = []*QualityAgentFile{{ResourceID: "f1"}}
	require.Equal(t, "The agent sent an attachment.", qualityAgentRoomContent(report))
	require.Empty(t, qualityAgentRoomContent(&QualityAgentTranscriptMessage{}))
}

func TestQualityAgentRoomContentRendersOwnerAnswerReadable(t *testing.T) {
	t.Parallel()

	content := `{"kind":"answer_to_ask","ask":"workspaces/ws/qualityAgentAsks/ask1",` +
		`"questions":[{"id":"q1","header":"存量处置","question":"怎么处置？"},` +
		`{"id":"q2","question":"是否统一级别？"}],` +
		`"answers":[{"id":"q1","selected":["交供数方修数据 (Recommended)"],"custom":"尽快"},{"id":"q2"}]}`
	answer := &QualityAgentTranscriptMessage{
		Role:     storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:   storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Intent:   storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		Audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Content:  content,
	}
	require.Equal(t, "存量处置: 交供数方修数据 (Recommended); 尽快\n是否统一级别？: Skipped",
		qualityAgentRoomContent(answer))

	// A malformed envelope keeps the raw content rather than dropping the row.
	answer.Content = `{"kind":"answer_to_ask"}`
	require.Equal(t, `{"kind":"answer_to_ask"}`, qualityAgentRoomContent(answer))
}

func TestQualityAgentOutboxEligibilitySkipsFeishuOriginAndInternalRows(t *testing.T) {
	t.Parallel()

	channelUser := &QualityAgentTranscriptMessage{
		Role:     storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:   storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL,
		Audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
	}
	require.False(t, qualityAgentOutboxEligible(channelUser), "a Feishu-origin message must not echo")
	productUser := &QualityAgentTranscriptMessage{
		Role:     storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:   storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
	}
	require.True(t, qualityAgentOutboxEligible(productUser))
	internalAnswer := &QualityAgentTranscriptMessage{
		Role:     storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
	}
	require.False(t, qualityAgentOutboxEligible(internalAnswer))
	ownerAnswer := &QualityAgentTranscriptMessage{
		Role:     storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
	}
	require.True(t, qualityAgentOutboxEligible(ownerAnswer))
	require.False(t, qualityAgentRoomEligible(&QualityAgentTranscriptMessage{
		Role:     storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_TOOL,
		Audience: storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
	}))
}

func TestNewExternalLinkCodeUsesTheUnambiguousAlphabet(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}
	for range 20 {
		code, err := newExternalLinkCode()
		require.NoError(t, err)
		require.Len(t, code, ExternalLinkCodeLength)
		require.Equal(t, 10, ExternalLinkCodeLength, "the provider-level code carries 50 bits")
		for _, char := range code {
			require.Contains(t, ExternalLinkCodeAlphabet, string(char))
		}
		require.False(t, seen[code], "codes must be unique enough to be single-use")
		seen[code] = true
	}
}
