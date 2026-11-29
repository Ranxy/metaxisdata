package agentsandbox

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEditReplacesOnlyTheRequestedMatch(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		content    string
		oldString  string
		newString  string
		replaceAll bool
		want       string
		wantErr    error
	}{
		{
			name:      "single match",
			content:   "one two three",
			oldString: "two",
			newString: "2",
			want:      "one 2 three",
		},
		{
			name:      "missing target",
			content:   "one two three",
			oldString: "four",
			newString: "4",
			wantErr:   ErrNoMatch,
		},
		{
			name:      "ambiguous target",
			content:   "a b a",
			oldString: "a",
			newString: "c",
			wantErr:   ErrAmbiguous,
		},
		{
			name:       "replace all",
			content:    "a b a",
			oldString:  "a",
			newString:  "c",
			replaceAll: true,
			want:       "c b c",
		},
		{
			name:       "missing target with replace all",
			content:    "a b",
			oldString:  "z",
			newString:  "c",
			replaceAll: true,
			wantErr:    ErrNoMatch,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			workspace := newTestWorkspace(t)
			mustWrite(t, workspace, "a.md", tc.content)
			result, err := workspace.Edit(context.Background(), "a.md", tc.oldString, tc.newString, tc.replaceAll)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Equal(t, tc.content, mustRead(t, workspace, "a.md"),
					"a failed edit leaves the file untouched")
				return
			}
			require.NoError(t, err)
			require.False(t, result.Created)
			require.Equal(t, len(tc.want), result.Bytes)
			require.Equal(t, tc.want, mustRead(t, workspace, "a.md"))
		})
	}
}

func TestEditRejectsUneditableTargets(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "hello")
	mustWrite(t, workspace, "binary.md", "hello\x00world")
	mustWrite(t, workspace, "dir/child.md", "x")

	_, err := workspace.Edit(context.Background(), "a.md", "", "x", false)
	require.ErrorIs(t, err, ErrNoMatch, "an empty old string is not a target")
	_, err = workspace.Edit(context.Background(), "binary.md", "hello", "hi", false)
	require.ErrorIs(t, err, ErrBinary)
	_, err = workspace.Edit(context.Background(), "dir", "x", "y", false)
	require.ErrorIs(t, err, ErrNotFile)
	_, err = workspace.Edit(context.Background(), "missing.md", "a", "b", false)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestEditRejectsInputOverTheWriteLimit(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "hello")
	_, err := workspace.Edit(context.Background(), "a.md", "hello", strings.Repeat("x", MaxWriteBytes+1), false)
	require.ErrorIs(t, err, ErrTooLarge)
}
