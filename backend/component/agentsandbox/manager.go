package agentsandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Manager owns every workspace of one process.
type Manager struct {
	mu         sync.Mutex
	root       string
	workspaces map[workspaceKey]*Workspace
	closed     bool
}

// workspaceKey identifies one agent session's workspace.
type workspaceKey struct {
	workspaceID       string
	agentID           int64
	sessionResourceID string
}

// NewManager creates the workspace root and wipes whatever a previous process
// left there. The root must be an absolute directory that this process owns.
func NewManager(cfg Config) (*Manager, error) {
	if cfg.Root == "" {
		return nil, errors.New("agentsandbox: config root is required")
	}
	if !filepath.IsAbs(cfg.Root) {
		return nil, fmt.Errorf("agentsandbox: config root %q is not absolute", cfg.Root)
	}
	root := filepath.Clean(cfg.Root)
	if root == string(filepath.Separator) {
		return nil, errors.New("agentsandbox: config root must not be the filesystem root")
	}
	// The manager removes the root at startup, so a root that is itself a system
	// directory would delete state it does not own. Requiring one parent level
	// (for example /tmp/metaxisdata-agent-workspaces, not /tmp) makes that mistake
	// impossible.
	if parent := filepath.Dir(root); parent == string(filepath.Separator) {
		return nil, fmt.Errorf("agentsandbox: config root %q must be a directory inside another directory", cfg.Root)
	}
	// Wiping is safe only for a root this subsystem owns. An existing directory
	// without the marker is treated as foreign (a typo in --agent-workspace-root
	// must not delete it) and refused instead of cleared.
	if info, err := os.Stat(root); err == nil {
		if !info.IsDir() {
			return nil, fmt.Errorf("agentsandbox: config root %q is not a directory", cfg.Root)
		}
		if _, err := os.Stat(filepath.Join(root, rootMarkerName)); err != nil {
			return nil, fmt.Errorf("agentsandbox: config root %q already exists and is not a managed workspace root (missing %s); refusing to clear it", cfg.Root, rootMarkerName)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("agentsandbox: inspect root: %w", err)
	}
	// A workspace is process-local: leftovers from an earlier process carry no
	// state this one can trust, so the root always starts empty.
	if err := os.RemoveAll(root); err != nil {
		return nil, fmt.Errorf("agentsandbox: clear root: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("agentsandbox: create root: %w", err)
	}
	if err := os.WriteFile(filepath.Join(root, rootMarkerName), []byte("metaxisdata agent workspace root\n"), 0o600); err != nil {
		return nil, fmt.Errorf("agentsandbox: mark root: %w", err)
	}
	// Prove the fence is available now, not on the first tool call: on a kernel
	// without openat2 the manager must fail here so the server keeps the workspace
	// tools out of every tool set instead of advertising tools that always fail.
	fsys, err := newRootFS(root)
	if err != nil {
		return nil, err
	}
	_ = fsys.close()
	return &Manager{root: root, workspaces: make(map[workspaceKey]*Workspace)}, nil
}

// rootMarkerName marks a directory as owned by this subsystem. The manager
// clears only a marked root, so a misconfigured path is refused rather than
// emptied.
const rootMarkerName = ".metaxisdata-agent-workspaces"

// Workspace returns the workspace of one (workspace, agent, session) tuple,
// creating it on first use. Repeated calls with the same tuple return the same
// workspace.
func (m *Manager) Workspace(workspaceID string, agentID int64, sessionResourceID string) (*Workspace, error) {
	key := workspaceKey{workspaceID: workspaceID, agentID: agentID, sessionResourceID: sessionResourceID}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errClosed
	}
	if workspace, ok := m.workspaces[key]; ok {
		return workspace, nil
	}
	dir := filepath.Join(m.root, workspaceDirName(key))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("agentsandbox: create workspace: %w", err)
	}
	fsys, err := newRootFS(dir)
	if err != nil {
		return nil, err
	}
	workspace := &Workspace{root: dir, fs: fsys}
	m.workspaces[key] = workspace
	return workspace, nil
}

// UsedBytes reports the bytes stored across every active workspace.
func (m *Manager) UsedBytes() int64 {
	m.mu.Lock()
	workspaces := make([]*Workspace, 0, len(m.workspaces))
	for _, workspace := range m.workspaces {
		workspaces = append(workspaces, workspace)
	}
	m.mu.Unlock()

	var total int64
	for _, workspace := range workspaces {
		total += workspace.usage().bytes
	}
	return total
}

// Shutdown closes every workspace and removes the root. It is idempotent and
// safe to call while no tool is running.
func (m *Manager) Shutdown(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	workspaces := m.workspaces
	m.workspaces = nil
	root := m.root
	m.mu.Unlock()

	var firstErr error
	for _, workspace := range workspaces {
		if err := workspace.close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if err := os.RemoveAll(root); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// workspaceDirName derives a fixed, filesystem-safe directory name from the
// workspace identity, so session ids never appear in a path a model can read.
func workspaceDirName(key workspaceKey) string {
	identity := fmt.Sprintf("%s\x00%d\x00%s", key.workspaceID, key.agentID, key.sessionResourceID)
	sum := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(sum[:16])
}
