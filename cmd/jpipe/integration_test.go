//go:build integration && !windows
// +build integration,!windows

package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jpipe/internal/client"
	"jpipe/internal/config"
	"jpipe/internal/server"
	"jpipe/internal/session"
)

func repoRoot() string {
	_, this, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(this), "..", ".."))
}

func startDaemonWithFakejs(t *testing.T) (string, func()) {
	t.Helper()
	fakejs := filepath.Join(repoRoot(), "bin", "fakejs")
	require.FileExists(t, fakejs, "run `make build_fakejs` first")

	// Find a free port.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port
	require.NoError(t, ln.Close())

	cfg := &config.Config{
		Port: port,
		Bind: "127.0.0.1",
		Jumpservers: map[string]config.JumpserverConf{
			"local": {SSHAlias: "ignored", MenuPrompt: "Opt> "},
		},
	}
	cfg.Session.IdleTimeout = 5 * time.Minute
	cfg.Session.MaxConcurrent = 4
	cfg.Session.SpawnTimeout = 10 * time.Second
	cfg.Session.ExecTimeoutDefault = 10 * time.Second
	cfg.Session.OutputMaxBytes = 1 * 1024 * 1024

	spawn := func(ctx context.Context, jumper, asset string) (*session.Session, error) {
		return session.NewSession(ctx, session.SessionConfig{
			Program:      fakejs,
			Args:         []string{"Opt> "},
			MenuPrompt:   "Opt> ",
			Asset:        asset,
			SpawnTimeout: cfg.Session.SpawnTimeout,
			OutputMax:    cfg.Session.OutputMaxBytes,
		})
	}
	bridge := server.NewPoolBridge(cfg.Session.MaxConcurrent, cfg.Session.IdleTimeout, spawn)
	h := server.NewHandler(bridge, server.HandlerConfig{
		KnownJumpers:       map[string]bool{"local": true},
		ExecTimeoutDefault: cfg.Session.ExecTimeoutDefault,
	})
	srv, err := server.Start(cfg.Bind, cfg.Port, h)
	require.NoError(t, err)

	url := "http://127.0.0.1:" + portString(port)

	// Wait for healthz to respond.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r, err := http.Get(url + "/v1/healthz")
		if err == nil && r.StatusCode == 200 {
			_, _ = io.Copy(io.Discard, r.Body)
			_ = r.Body.Close()
			break
		}
		if r != nil {
			_ = r.Body.Close()
		}
		time.Sleep(50 * time.Millisecond)
	}

	cleanup := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		bridge.Stop()
	}
	return url, cleanup
}

func portString(p int) string {
	s := ""
	for p > 0 {
		s = string(byte('0'+p%10)) + s
		p /= 10
	}
	return s
}

func TestE2E_ExecEchoHappy(t *testing.T) {
	if os.Getenv("CI") == "" {
		// allow local Windows users to skip cleanly
	}
	url, stop := startDaemonWithFakejs(t)
	defer stop()

	c := client.New(url)
	resp, err := c.Exec(client.ExecRequest{Jumper: "local", Asset: "x", Cmd: "echo hello"})
	require.NoError(t, err)
	assert.Equal(t, 0, resp.ExitCode)
	assert.Contains(t, resp.Stdout, "hello")
}

func TestE2E_SessionReuse(t *testing.T) {
	url, stop := startDaemonWithFakejs(t)
	defer stop()

	c := client.New(url)
	r1, err := c.Exec(client.ExecRequest{Jumper: "local", Asset: "x", Cmd: "echo one"})
	require.NoError(t, err)
	assert.False(t, r1.SessionReused, "first call should not reuse")

	r2, err := c.Exec(client.ExecRequest{Jumper: "local", Asset: "x", Cmd: "echo two"})
	require.NoError(t, err)
	assert.True(t, r2.SessionReused, "second call to same asset should reuse")
}

func TestE2E_SessionsList(t *testing.T) {
	url, stop := startDaemonWithFakejs(t)
	defer stop()

	c := client.New(url)
	_, _ = c.Exec(client.ExecRequest{Jumper: "local", Asset: "x", Cmd: "true"})

	items, err := c.ListSessions()
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "local/x", items[0].ID)
}

func TestE2E_UnknownJumper(t *testing.T) {
	url, stop := startDaemonWithFakejs(t)
	defer stop()

	c := client.New(url)
	_, err := c.Exec(client.ExecRequest{Jumper: "nope", Asset: "x", Cmd: "true"})
	require.Error(t, err)
	re, ok := err.(*client.RemoteError)
	require.True(t, ok)
	assert.Equal(t, "unknown_jumper", re.Code)
}
