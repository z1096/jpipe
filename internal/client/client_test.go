package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExec_Success(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/exec", r.URL.Path)
		assert.Equal(t, "POST", r.Method)
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "5ejs", body["jumper"])
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"stdout":      "hello\n",
			"stderr":      "",
			"exit_code":   0,
			"duration_ms": 12,
			"session_reused": false,
			"truncated": false,
		})
	}))
	defer ts.Close()

	c := New(ts.URL)
	resp, err := c.Exec(ExecRequest{Jumper: "5ejs", Asset: "a", Cmd: "echo hello"})
	require.NoError(t, err)
	assert.Equal(t, "hello\n", resp.Stdout)
	assert.Equal(t, 0, resp.ExitCode)
}

func TestExec_RemoteError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(502)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":  "login_failed",
			"detail": "Permission denied",
		})
	}))
	defer ts.Close()

	c := New(ts.URL)
	_, err := c.Exec(ExecRequest{Jumper: "5ejs", Asset: "a", Cmd: "echo hello"})
	require.Error(t, err)
	rerr, ok := err.(*RemoteError)
	require.True(t, ok)
	assert.Equal(t, "login_failed", rerr.Code)
	assert.Equal(t, 502, rerr.HTTPStatus)
}

func TestListSessions(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/sessions", r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sessions": []map[string]any{
				{"id": "5ejs/a", "idle_sec": 1, "cmd_count": 2},
			},
		})
	}))
	defer ts.Close()

	c := New(ts.URL)
	items, err := c.ListSessions()
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "5ejs/a", items[0].ID)
}

func TestPing(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
	}))
	defer ts.Close()

	c := New(ts.URL)
	require.NoError(t, c.Ping())
}
