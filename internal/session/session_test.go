//go:build !windows
// +build !windows

package session

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// findFakeJS locates the fakejs binary, building it on first use.
func findFakeJS(t *testing.T) string {
	t.Helper()
	// Resolve relative to repo root (2 levels up from internal/session/)
	_, thisFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	binPath := filepath.Join(repoRoot, "bin", "fakejs")
	if _, err := os.Stat(binPath); err == nil {
		return binPath
	}
	t.Fatalf("fakejs binary not found at %s — run `make build_fakejs` first", binPath)
	return ""
}

// newTestSession spawns a Session backed by fakejs. This is the standard
// helper used across session tests.
func newTestSession(t *testing.T) *Session {
	t.Helper()
	fakejs := findFakeJS(t)
	cfg := SessionConfig{
		Program:       fakejs,
		Args:          []string{"Opt> "},
		MenuPrompt:    "Opt> ",
		Asset:         "test-asset",
		SpawnTimeout:  10 * time.Second,
		OutputMax:     1 * 1024 * 1024,
	}
	s, err := NewSession(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestSession_SpawnAndReady(t *testing.T) {
	s := newTestSession(t)
	assert.Equal(t, StateReady, s.State())
}

func TestSession_Exec_Echo(t *testing.T) {
	s := newTestSession(t)
	res, err := s.Exec(context.Background(), "echo hello", 5*time.Second)
	require.NoError(t, err)
	assert.Equal(t, 0, res.ExitCode)
	assert.Equal(t, "hello", strings.TrimSpace(res.Stdout))
	assert.False(t, res.Truncated)
}

func TestSession_Exec_NonZeroExit(t *testing.T) {
	s := newTestSession(t)
	res, err := s.Exec(context.Background(), "false", 5*time.Second)
	require.NoError(t, err)
	assert.Equal(t, 1, res.ExitCode)
}

func TestSession_Exec_MultiCommand(t *testing.T) {
	s := newTestSession(t)
	res, err := s.Exec(context.Background(), "echo one; echo two", 5*time.Second)
	require.NoError(t, err)
	assert.Equal(t, 0, res.ExitCode)
	body := strings.TrimSpace(res.Stdout)
	assert.Contains(t, body, "one")
	assert.Contains(t, body, "two")
}

func TestSession_Exec_Timeout(t *testing.T) {
	s := newTestSession(t)
	_, err := s.Exec(context.Background(), "sleep 5", 500*time.Millisecond)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timeout")
	// Session is dead now
	assert.Equal(t, StateDead, s.State())
}

func TestSession_Exec_OutputTruncated(t *testing.T) {
	fakejs := findFakeJS(t)
	cfg := SessionConfig{
		Program:      fakejs,
		Args:         []string{"Opt> "},
		MenuPrompt:   "Opt> ",
		Asset:        "test-asset",
		SpawnTimeout: 10 * time.Second,
		OutputMax:    128, // tiny budget to force truncation
	}
	s, err := NewSession(context.Background(), cfg)
	require.NoError(t, err)
	defer s.Close()

	// Produce far more output than OutputMax
	res, err := s.Exec(context.Background(), "for i in $(seq 1 1000); do echo line$i; done", 10*time.Second)
	require.NoError(t, err)
	assert.True(t, res.Truncated)
	assert.LessOrEqual(t, len(res.Stdout), 128)
}

func TestSession_Sequential_Reuse(t *testing.T) {
	s := newTestSession(t)
	for i := 0; i < 3; i++ {
		res, err := s.Exec(context.Background(), "echo iter", 3*time.Second)
		require.NoError(t, err)
		assert.Equal(t, 0, res.ExitCode)
	}
	// Session still ready, not respawned
	assert.Equal(t, StateReady, s.State())
}

func TestSession_Close_Idempotent(t *testing.T) {
	s := newTestSession(t)
	require.NoError(t, s.Close())
	require.NoError(t, s.Close()) // second call must not panic or error
	assert.Equal(t, StateDead, s.State())
}
