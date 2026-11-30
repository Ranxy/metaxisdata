package agentsandbox

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadReturnsLineWindows(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		content string
		offset  int
		limit   int
		want    ReadResult
	}{
		{
			name:    "default window",
			content: "l1\nl2\nl3\nl4\nl5\n",
			want:    ReadResult{Path: "a.md", StartLine: 1, EndLine: 5, TotalLines: 5, Content: "l1\nl2\nl3\nl4\nl5"},
		},
		{
			name:    "first page",
			content: "l1\nl2\nl3\nl4\nl5\n",
			offset:  1,
			limit:   2,
			want:    ReadResult{Path: "a.md", StartLine: 1, EndLine: 2, TotalLines: 5, Content: "l1\nl2", Truncated: true},
		},
		{
			name:    "middle page",
			content: "l1\nl2\nl3\nl4\nl5\n",
			offset:  3,
			limit:   2,
			want:    ReadResult{Path: "a.md", StartLine: 3, EndLine: 4, TotalLines: 5, Content: "l3\nl4", Truncated: true},
		},
		{
			name:    "last page",
			content: "l1\nl2\nl3\nl4\nl5\n",
			offset:  5,
			limit:   2,
			want:    ReadResult{Path: "a.md", StartLine: 5, EndLine: 5, TotalLines: 5, Content: "l5"},
		},
		{
			name:    "past the end",
			content: "l1\nl2\n",
			offset:  9,
			want:    ReadResult{Path: "a.md", StartLine: 9, TotalLines: 2},
		},
		{
			name:    "no trailing newline",
			content: "only",
			want:    ReadResult{Path: "a.md", StartLine: 1, EndLine: 1, TotalLines: 1, Content: "only"},
		},
		{
			name: "empty file",
			want: ReadResult{Path: "a.md", StartLine: 1},
		},
		{
			name:    "blank line",
			content: "\n",
			want:    ReadResult{Path: "a.md", StartLine: 1, EndLine: 1, TotalLines: 1},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			workspace := newTestWorkspace(t)
			mustWrite(t, workspace, "a.md", tc.content)
			result, err := workspace.Read(context.Background(), "a.md", tc.offset, tc.limit)
			require.NoError(t, err)
			require.Equal(t, tc.want, result)
		})
	}
}

func TestReadTruncatesLongLines(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	long := strings.Repeat("x", MaxLineChars+500)
	mustWrite(t, workspace, "a.md", long+"\ntail")

	result, err := workspace.Read(context.Background(), "a.md", 1, MaxReadLines)
	require.NoError(t, err)
	require.True(t, result.LineTruncated)
	require.False(t, result.Truncated)
	require.Equal(t, 2, result.EndLine)
	lines := strings.Split(result.Content, "\n")
	require.Len(t, lines, 2)
	require.Len(t, []rune(lines[0]), MaxLineChars)
	require.Equal(t, "tail", lines[1])
}

func TestReadStopsAtTheByteLimit(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	line := strings.Repeat("x", 1000)
	mustWrite(t, workspace, "a.md", strings.Repeat(line+"\n", 200))

	result, err := workspace.Read(context.Background(), "a.md", 1, MaxReadLines)
	require.NoError(t, err)
	require.True(t, result.Truncated)
	require.LessOrEqual(t, len(result.Content), MaxReadBytes)
	require.Equal(t, 200, result.TotalLines)
	require.Greater(t, result.EndLine, 0)
	require.Less(t, result.EndLine, result.TotalLines)
}

func TestReadRejectsBinaryText(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"NUL byte", []byte("hello\x00world")},
		{"invalid UTF-8", []byte{0xff, 0xfe, 'x'}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			workspace := newTestWorkspace(t)
			_, err := workspace.Write(context.Background(), "a.md", tc.data)
			require.NoError(t, err)
			_, err = workspace.Read(context.Background(), "a.md", 1, 1)
			require.ErrorIs(t, err, ErrBinary)
		})
	}
}

func TestReadRejectsOversizedFile(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	big := bytes.Repeat([]byte("x"), MaxFileBytes+1)
	require.NoError(t, os.WriteFile(filepath.Join(workspace.root, "big.md"), big, 0o600))
	_, err := workspace.Read(context.Background(), "big.md", 1, 1)
	require.ErrorIs(t, err, ErrTooLarge)
}

func TestReadRejectsDirectoriesAndMissingFiles(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "dir/child.md", "x")
	_, err := workspace.Read(context.Background(), "dir", 1, 1)
	require.ErrorIs(t, err, ErrNotFile)
	_, err = workspace.Read(context.Background(), "missing.md", 1, 1)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestReadForUploadReturnsBinaryBytes(t *testing.T) {
	t.Parallel()

	// Upload stores the file itself, so bytes that Read and ReadForPublish
	// refuse as binary must round-trip unchanged.
	binary := []byte{0x00, 0xff, 0xfe, 0x80, 'M', 'Z', 0x00, 0xc3, '\n'}
	workspace := newTestWorkspace(t)
	_, err := workspace.Write(context.Background(), "blob.bin", binary)
	require.NoError(t, err)

	data, err := workspace.ReadForUpload(context.Background(), "blob.bin")
	require.NoError(t, err)
	require.Equal(t, binary, data)
}

func TestReadForUploadRefusesEmptyFile(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "empty.bin", "")
	_, err := workspace.ReadForUpload(context.Background(), "empty.bin")
	require.ErrorIs(t, err, ErrEmpty)
}

func TestReadForUploadRefusesOversizeFile(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	// Grow the file on disk: the per-call write limit keeps the public API
	// from producing a file this large.
	require.NoError(t, os.WriteFile(filepath.Join(workspace.root, "big.bin"),
		bytes.Repeat([]byte("x"), MaxFileBytes+1), 0o600))
	_, err := workspace.ReadForUpload(context.Background(), "big.bin")
	require.ErrorIs(t, err, ErrTooLarge)
}

func TestReadForUploadRefusesNonRegularFiles(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "dir/child.md", "x")
	_, err := workspace.ReadForUpload(context.Background(), "dir")
	require.ErrorIs(t, err, ErrNotFile)
	_, err = workspace.ReadForUpload(context.Background(), "missing.bin")
	require.ErrorIs(t, err, ErrNotFound)
}
