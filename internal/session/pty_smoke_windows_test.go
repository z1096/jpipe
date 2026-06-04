//go:build windows
// +build windows

package session

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWindowsPTY_StartCmdExe spawns cmd.exe through the Windows ConPTY
// backend and verifies the basic read/write/close lifecycle without depending
// on fakejs (which requires /bin/bash).
func TestWindowsPTY_StartCmdExe(t *testing.T) {
	p, err := startPTY("cmd.exe", []string{"/Q"})
	require.NoError(t, err, "ConPTY start should succeed on Windows 10+")
	defer p.Close()

	assert.Greater(t, p.Pid(), 0, "child Pid should be set")

	// Read whatever cmd.exe emits in its first ~500ms (banner + prompt).
	var got bytes.Buffer
	deadline := time.Now().Add(500 * time.Millisecond)
	buf := make([]byte, 4096)
	for time.Now().Before(deadline) {
		n, _ := p.Read(buf)
		if n > 0 {
			got.Write(buf[:n])
		}
		if strings.Contains(got.String(), ">") {
			break // saw the cmd prompt
		}
	}
	assert.NotEmpty(t, got.String(), "cmd.exe should print SOMETHING (banner/prompt)")

	// Write an "exit" line and confirm Close doesn't hang or error.
	_, err = p.Write([]byte("exit\r\n"))
	assert.NoError(t, err)
	// Close kills the child; should not panic or block.
	assert.NoError(t, p.Close())
	// Idempotent.
	assert.NoError(t, p.Close())
}
