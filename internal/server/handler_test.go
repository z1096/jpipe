package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jpipe/internal/pool"
	"jpipe/internal/session"
)

// fakePool implements PoolAPI for handler tests.
type fakePool struct {
	getErr   error
	delOK    bool
	listResp []pool.Entry
	lastKey  string
	exec     func(ctx context.Context, cmd string, timeout time.Duration) (*session.ExecResult, error)
	closed   bool
}

type fakeSess struct {
	exec func(ctx context.Context, cmd string, timeout time.Duration) (*session.ExecResult, error)
}

func (f *fakeSess) Close() error { return nil }
func (f *fakeSess) Exec(ctx context.Context, cmd string, timeout time.Duration) (*session.ExecResult, error) {
	return f.exec(ctx, cmd, timeout)
}

func (fp *fakePool) GetOrCreateSession(ctx context.Context, key string) (Sessioner, bool, error) {
	fp.lastKey = key
	if fp.getErr != nil {
		return nil, false, fp.getErr
	}
	return &fakeSess{exec: fp.exec}, false, nil
}
func (fp *fakePool) Delete(key string) bool { return fp.delOK }
func (fp *fakePool) List() []pool.Entry     { return fp.listResp }
func (fp *fakePool) Stop()                  { fp.closed = true }

func doJSON(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestExec_HappyPath(t *testing.T) {
	fp := &fakePool{
		exec: func(ctx context.Context, cmd string, _ time.Duration) (*session.ExecResult, error) {
			return &session.ExecResult{Stdout: "hello", ExitCode: 0}, nil
		},
	}
	h := NewHandler(fp, HandlerConfig{
		KnownJumpers:       map[string]bool{"js": true},
		ExecTimeoutDefault: 60 * time.Second,
	})

	w := doJSON(t, h, "POST", "/v1/exec", map[string]any{
		"jumper": "js", "asset": "a", "cmd": "echo hi",
	})
	assert.Equal(t, 200, w.Code)
	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "hello", resp["stdout"])
	assert.EqualValues(t, 0, resp["exit_code"])
}

func TestExec_BadRequest_MissingFields(t *testing.T) {
	h := NewHandler(&fakePool{}, HandlerConfig{KnownJumpers: map[string]bool{"js": true}})
	w := doJSON(t, h, "POST", "/v1/exec", map[string]any{"jumper": "js"})
	assert.Equal(t, 400, w.Code)
	assert.Contains(t, w.Body.String(), "bad_request")
}

func TestExec_UnknownJumper(t *testing.T) {
	h := NewHandler(&fakePool{}, HandlerConfig{KnownJumpers: map[string]bool{"js": true}})
	w := doJSON(t, h, "POST", "/v1/exec", map[string]any{
		"jumper": "nope", "asset": "a", "cmd": "x",
	})
	assert.Equal(t, 404, w.Code)
	assert.Contains(t, w.Body.String(), "unknown_jumper")
}

func TestExec_SessionLoginFailed(t *testing.T) {
	fp := &fakePool{getErr: errors.New("login_failed: permission denied")}
	h := NewHandler(fp, HandlerConfig{KnownJumpers: map[string]bool{"js": true}})
	w := doJSON(t, h, "POST", "/v1/exec", map[string]any{
		"jumper": "js", "asset": "a", "cmd": "x",
	})
	assert.Equal(t, 502, w.Code)
	assert.Contains(t, w.Body.String(), "login_failed")
}

func TestSessions_List(t *testing.T) {
	fp := &fakePool{listResp: []pool.Entry{
		{Key: "js/a", IdleSec: 1, CmdCount: 3},
	}}
	h := NewHandler(fp, HandlerConfig{KnownJumpers: map[string]bool{"js": true}})
	w := doJSON(t, h, "GET", "/v1/sessions", nil)
	assert.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), `"js/a"`)
}

func TestSessions_Delete(t *testing.T) {
	fp := &fakePool{delOK: true}
	h := NewHandler(fp, HandlerConfig{KnownJumpers: map[string]bool{"js": true}})
	w := doJSON(t, h, "DELETE", "/v1/sessions/js%2Fa", nil)
	assert.Equal(t, 200, w.Code)
}

func TestSessions_Delete_NotFound(t *testing.T) {
	fp := &fakePool{delOK: false}
	h := NewHandler(fp, HandlerConfig{KnownJumpers: map[string]bool{"js": true}})
	w := doJSON(t, h, "DELETE", "/v1/sessions/js%2Fa", nil)
	assert.Equal(t, 404, w.Code)
}

func TestHealthz(t *testing.T) {
	h := NewHandler(&fakePool{}, HandlerConfig{KnownJumpers: map[string]bool{"js": true}})
	w := doJSON(t, h, "GET", "/v1/healthz", nil)
	assert.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), `"status":"ok"`)
}
