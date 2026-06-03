package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTempFile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(p, []byte(content), 0644))
	return p
}

func TestLoad_Minimal(t *testing.T) {
	p := writeTempFile(t, `
jumpservers:
  5ejs:
    ssh_alias: 5ejs
    menu_prompt: "Opt> "
`)
	c, err := Load(p)
	require.NoError(t, err)
	assert.Equal(t, 9080, c.Port)
	assert.Equal(t, "127.0.0.1", c.Bind)
	js, ok := c.Jumpservers["5ejs"]
	require.True(t, ok)
	assert.Equal(t, "5ejs", js.SSHAlias)
	assert.Equal(t, "Opt> ", js.MenuPrompt)
	// Defaults filled
	assert.Equal(t, 5*time.Minute, c.Session.IdleTimeout)
	assert.Equal(t, 10, c.Session.MaxConcurrent)
	assert.Equal(t, 30*time.Second, c.Session.SpawnTimeout)
	assert.Equal(t, 60*time.Second, c.Session.ExecTimeoutDefault)
	assert.EqualValues(t, 10*1024*1024, c.Session.OutputMaxBytes)
}

func TestLoad_Full(t *testing.T) {
	p := writeTempFile(t, `
port: 8888
bind: "0.0.0.0"
jumpservers:
  jsA:
    ssh_alias: jsA
    menu_prompt: "Opt> "
  jsB:
    ssh_alias: bastion-prod
    menu_prompt: "asset>"
session:
  idle_timeout_sec: 60
  max_concurrent: 3
  spawn_timeout_sec: 15
  exec_timeout_default_sec: 30
  output_max_bytes: 1048576
`)
	c, err := Load(p)
	require.NoError(t, err)
	assert.Equal(t, 8888, c.Port)
	assert.Equal(t, "0.0.0.0", c.Bind)
	assert.Len(t, c.Jumpservers, 2)
	assert.Equal(t, "bastion-prod", c.Jumpservers["jsB"].SSHAlias)
	assert.Equal(t, 60*time.Second, c.Session.IdleTimeout)
	assert.Equal(t, 3, c.Session.MaxConcurrent)
}

func TestLoad_MissingFile(t *testing.T) {
	_, err := Load("/no/such/path/jpipe.yaml")
	assert.Error(t, err)
}

func TestLoad_InvalidYAML(t *testing.T) {
	p := writeTempFile(t, "not: yaml: : :")
	_, err := Load(p)
	assert.Error(t, err)
}

func TestLoad_NoJumpservers(t *testing.T) {
	p := writeTempFile(t, `port: 9080`)
	_, err := Load(p)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "at least one jumpserver")
}

func TestLoad_JumpserverWithoutSSHAlias(t *testing.T) {
	p := writeTempFile(t, `
jumpservers:
  bad:
    menu_prompt: "Opt> "
`)
	_, err := Load(p)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ssh_alias")
}

func TestLoad_PortOutOfRange(t *testing.T) {
	p := writeTempFile(t, `
port: 99999
jumpservers:
  x:
    ssh_alias: x
    menu_prompt: "Opt> "
`)
	_, err := Load(p)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "port")
}
