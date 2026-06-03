package session

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSentinel_TokenIsUnique(t *testing.T) {
	s1 := NewSentinel()
	s2 := NewSentinel()
	assert.NotEqual(t, s1.Token(), s2.Token())
	assert.Len(t, s1.Token(), 16) // 16 hex chars
}

func TestSentinel_WrapCommand(t *testing.T) {
	s := NewSentinel()
	cmd := "ls /data"
	wrapped := s.WrapCommand(cmd)

	// Wrapped form must contain the original cmd verbatim
	assert.Contains(t, wrapped, cmd)
	// Must use the token in the printf marker
	assert.Contains(t, wrapped, s.Token())
	// Must end with a newline so the shell executes it
	assert.True(t, strings.HasSuffix(wrapped, "\n"))
}

func TestSentinel_ParseOutput_Simple(t *testing.T) {
	s := NewSentinel()
	// Simulate what a shell would echo: command echo + output + sentinel line
	cmdEcho := "ls /data; printf '\\n__JPIPE_END_%d_" + s.Token() + "__\\n' $?\r\n"
	output := "file1\nfile2\n"
	marker := "\n__JPIPE_END_0_" + s.Token() + "__\n"
	raw := cmdEcho + output + marker

	stdout, exitCode, done, err := s.ParseOutput([]byte(raw), true)
	require.NoError(t, err)
	assert.True(t, done)
	assert.Equal(t, 0, exitCode)
	assert.Equal(t, "file1\nfile2", stdout)
}

func TestSentinel_ParseOutput_NonZeroExit(t *testing.T) {
	s := NewSentinel()
	cmdEcho := "false; printf '\\n__JPIPE_END_%d_" + s.Token() + "__\\n' $?\r\n"
	marker := "\n__JPIPE_END_1_" + s.Token() + "__\n"
	raw := cmdEcho + marker

	stdout, exitCode, done, err := s.ParseOutput([]byte(raw), true)
	require.NoError(t, err)
	assert.True(t, done)
	assert.Equal(t, 1, exitCode)
	assert.Equal(t, "", stdout)
}

func TestSentinel_ParseOutput_NotYetDone(t *testing.T) {
	s := NewSentinel()
	// Output without the closing marker yet
	raw := "partial output so far\n"
	_, _, done, err := s.ParseOutput([]byte(raw), true)
	require.NoError(t, err)
	assert.False(t, done)
}

func TestSentinel_ParseOutput_MarkerSplitInBuffer(t *testing.T) {
	// Caller may pass strip_cmd_echo=false on later chunks.
	// Marker can land split across multiple read buffers; test full accumulated buffer.
	s := NewSentinel()
	cmdEcho := "echo hi; printf '\\n__JPIPE_END_%d_" + s.Token() + "__\\n' $?\r\n"
	output := "hi\n"
	marker := "\n__JPIPE_END_0_" + s.Token() + "__\n"

	stdout, exitCode, done, err := s.ParseOutput([]byte(cmdEcho+output+marker), true)
	require.NoError(t, err)
	assert.True(t, done)
	assert.Equal(t, 0, exitCode)
	assert.Equal(t, "hi", stdout)
}

func TestSentinel_ParseOutput_OutputContainsLookalike(t *testing.T) {
	// The cmd's output happens to contain a similar-looking string but
	// with a different token. Must NOT be confused for the real marker.
	s := NewSentinel()
	fakeMarker := "__JPIPE_END_0_aaaaaaaaaaaaaaaa__\n"
	realMarker := "\n__JPIPE_END_0_" + s.Token() + "__\n"
	cmdEcho := "fake; printf '\\n__JPIPE_END_%d_" + s.Token() + "__\\n' $?\r\n"
	raw := cmdEcho + fakeMarker + realMarker

	stdout, exitCode, done, err := s.ParseOutput([]byte(raw), true)
	require.NoError(t, err)
	assert.True(t, done)
	assert.Equal(t, 0, exitCode)
	// stdout should include the lookalike literally
	assert.Contains(t, stdout, "aaaaaaaaaaaaaaaa")
}
