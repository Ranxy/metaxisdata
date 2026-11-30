package agentrunner

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
)

// fakeBlobStore is the in-memory filestore.Store the upload tests use.
type fakeBlobStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newFakeBlobStore() *fakeBlobStore {
	return &fakeBlobStore{data: map[string][]byte{}}
}

func (b *fakeBlobStore) Put(_ context.Context, key string, data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data[key] = append([]byte(nil), data...)
	return nil
}

func (b *fakeBlobStore) Get(_ context.Context, key string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, ok := b.data[key]
	if !ok {
		return nil, errors.New("blob not found")
	}
	return append([]byte(nil), data...), nil
}

func (b *fakeBlobStore) Delete(_ context.Context, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.data, key)
	return nil
}

// newTestFileStore returns a registry backed by a fresh in-memory blob store.
func newTestFileStore() (*filestore.Registry, *fakeBlobStore) {
	blobs := newFakeBlobStore()
	return filestore.NewRegistry(map[string]filestore.Store{"pg": blobs}), blobs
}

// The display name is a person-facing value and a download filename; it must never
// keep a path, a control character or a Windows-reserved character.
func TestSanitizeDisplayName(t *testing.T) {
	t.Parallel()

	longName := strings.Repeat("a", maxDisplayNameRunes+50) + ".csv"
	for _, testCase := range []struct {
		label string
		name  string
		want  string
	}{
		{label: "path", name: "../../etc/passwd", want: "passwd"},
		{label: "backslash path", name: `a/b\c.txt`, want: "c.txt"},
		{label: "reserved characters", name: "报表<最终>.csv", want: "报表最终.csv"},
		{label: "control characters", name: "bad\x00name\n.txt", want: "badname.txt"},
		{label: "blank", name: "   ", want: "file"},
		{label: "dots only", name: "...", want: "file"},
		{label: "long name keeps the extension", name: longName,
			want: strings.Repeat("a", maxDisplayNameRunes-len(".csv")) + ".csv"},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			t.Parallel()
			got := sanitizeDisplayName(testCase.name)
			require.Equal(t, testCase.want, got)
			require.LessOrEqual(t, len([]rune(got)), maxDisplayNameRunes)
		})
	}
}

func TestDeriveContentType(t *testing.T) {
	t.Parallel()

	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R'}
	for _, testCase := range []struct {
		label       string
		displayName string
		path        string
		data        []byte
		want        string
	}{
		{label: "extension wins", displayName: "report.md", path: "draft.md", data: []byte("# hi"), want: "text/markdown"},
		{label: "path extension is the fallback", displayName: "data", path: "data.csv", data: []byte("a,b\n"), want: "text/csv"},
		{label: "bytes are the last resort", displayName: "blob", path: "blob.bin", data: png, want: "image/png"},
		{label: "unknown bytes stay opaque", displayName: "blob", path: "blob.unknown", data: []byte{0x00, 0x01, 0x02, 0x03}, want: "application/octet-stream"},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, testCase.want, deriveContentType(testCase.displayName, testCase.path, testCase.data))
		})
	}
}

func TestQualityAgentFileResourceID(t *testing.T) {
	t.Parallel()

	id, err := qualityAgentFileResourceID("workspaces/ws/qualityAgentFiles/abc123")
	require.NoError(t, err)
	require.Equal(t, "abc123", id)

	id, err = qualityAgentFileResourceID("abc123")
	require.NoError(t, err)
	require.Equal(t, "abc123", id)

	_, err = qualityAgentFileResourceID("")
	require.Error(t, err)
	_, err = qualityAgentFileResourceID("workspaces/ws/qualityAgentFiles/abc/extra")
	require.Error(t, err)
}

// A control built without the wake's resolved quota still enforces the server
// default; a quota is never silently unbounded.
func TestWakeControlFallsBackToDefaultFileLimits(t *testing.T) {
	t.Parallel()

	require.Equal(t, dataquality.DefaultAgentFileLimits(), (*wakeControl)(nil).agentFileLimits())
	require.Equal(t, dataquality.DefaultAgentFileLimits(), (&wakeControl{}).agentFileLimits())
}
