// Package server hosts the jpipe HTTP API.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sirupsen/logrus"

	"jpipe/internal/pool"
	"jpipe/internal/session"
)

// Sessioner is the subset of *session.Session the handler needs.
type Sessioner interface {
	Exec(ctx context.Context, cmd string, timeout time.Duration) (*session.ExecResult, error)
	Close() error
}

// PoolAPI is the subset of *pool.Pool the handler needs. The real pool
// type satisfies this with a thin wrapper (see GetOrCreateSession).
type PoolAPI interface {
	GetOrCreateSession(ctx context.Context, key string) (Sessioner, bool, error)
	Delete(key string) bool
	List() []pool.Entry
	Stop()
}

// HandlerConfig parameterizes the handler.
type HandlerConfig struct {
	KnownJumpers       map[string]bool
	ExecTimeoutDefault time.Duration
}

// Handler is the http.Handler that serves the API.
type Handler struct {
	pool  PoolAPI
	cfg   HandlerConfig
	mux   *http.ServeMux
	log   *logrus.Entry
	start time.Time
}

func NewHandler(p PoolAPI, cfg HandlerConfig) *Handler {
	h := &Handler{
		pool:  p,
		cfg:   cfg,
		mux:   http.NewServeMux(),
		log:   logrus.WithField("component", "http"),
		start: time.Now(),
	}
	h.mux.HandleFunc("/v1/exec", h.handleExec)
	h.mux.HandleFunc("/v1/sessions", h.handleSessionsList)
	h.mux.HandleFunc("/v1/sessions/", h.handleSessionsDelete)
	h.mux.HandleFunc("/v1/healthz", h.handleHealthz)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

// --- handlers ---

type execReq struct {
	Jumper     string `json:"jumper"`
	Asset      string `json:"asset"`
	Cmd        string `json:"cmd"`
	TimeoutSec int    `json:"timeout_sec"`
}

type execResp struct {
	Stdout        string `json:"stdout"`
	Stderr        string `json:"stderr"`
	ExitCode      int    `json:"exit_code"`
	DurationMs    int64  `json:"duration_ms"`
	SessionReused bool   `json:"session_reused"`
	Truncated     bool   `json:"truncated"`
}

type errResp struct {
	Error         string `json:"error"`
	Detail        string `json:"detail,omitempty"`
	StdoutPartial string `json:"stdout_partial,omitempty"`
	StderrPartial string `json:"stderr_partial,omitempty"`
}

func (h *Handler) handleExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "method_not_allowed", "POST only")
		return
	}
	var req execReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad_request", err.Error())
		return
	}
	if req.Jumper == "" || req.Asset == "" || req.Cmd == "" {
		writeErr(w, 400, "bad_request", "jumper, asset, cmd are required")
		return
	}
	if !h.cfg.KnownJumpers[req.Jumper] {
		writeErr(w, 404, "unknown_jumper", "jumper not in config: "+req.Jumper)
		return
	}

	key := req.Jumper + "/" + req.Asset
	sess, reused, err := h.pool.GetOrCreateSession(r.Context(), key)
	if err != nil {
		writeErr(w, classifyHTTPStatus(err), classifyErrCode(err), err.Error())
		return
	}

	timeout := h.cfg.ExecTimeoutDefault
	if req.TimeoutSec > 0 {
		timeout = time.Duration(req.TimeoutSec) * time.Second
	}

	start := time.Now()
	res, err := sess.Exec(r.Context(), req.Cmd, timeout)
	dur := time.Since(start)
	if err != nil {
		writeErr(w, classifyHTTPStatus(err), classifyErrCode(err), err.Error())
		return
	}

	writeJSON(w, 200, execResp{
		Stdout:        res.Stdout,
		Stderr:        "",
		ExitCode:      res.ExitCode,
		DurationMs:    dur.Milliseconds(),
		SessionReused: reused,
		Truncated:     res.Truncated,
	})
	h.log.WithFields(logrus.Fields{
		"event":          "exec",
		"jumper":         req.Jumper,
		"asset":          req.Asset,
		"cmd_head":       headTrunc(req.Cmd, 200),
		"exit_code":      res.ExitCode,
		"duration_ms":    dur.Milliseconds(),
		"session_reused": reused,
		"stdout_bytes":   len(res.Stdout),
	}).Info("exec")
}

func (h *Handler) handleSessionsList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, 405, "method_not_allowed", "GET only")
		return
	}
	type item struct {
		ID       string `json:"id"`
		IdleSec  int    `json:"idle_sec"`
		CmdCount int    `json:"cmd_count"`
	}
	items := make([]item, 0)
	for _, e := range h.pool.List() {
		items = append(items, item{ID: e.Key, IdleSec: e.IdleSec, CmdCount: e.CmdCount})
	}
	writeJSON(w, 200, map[string]any{"sessions": items})
}

func (h *Handler) handleSessionsDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeErr(w, 405, "method_not_allowed", "DELETE only")
		return
	}
	// Extract URL-encoded key from path /v1/sessions/<id>
	path := strings.TrimPrefix(r.URL.Path, "/v1/sessions/")
	id, err := url.PathUnescape(path)
	if err != nil || id == "" {
		writeErr(w, 400, "bad_request", "invalid session id")
		return
	}
	if !h.pool.Delete(id) {
		writeErr(w, 404, "session_not_found", "no such session: "+id)
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": id})
}

func (h *Handler) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"status":        "ok",
		"uptime_sec":    int(time.Since(h.start).Seconds()),
		"session_count": len(h.pool.List()),
	})
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeErr(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, errResp{Error: code, Detail: detail})
}

// classifyErrCode maps internal error messages to the error_code enum from
// the spec. Keep this loose: we match on substrings to avoid a hard
// coupling.
func classifyErrCode(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "login_failed"):
		return "login_failed"
	case strings.Contains(msg, "menu_not_found"):
		return "menu_not_found"
	case strings.Contains(msg, "asset_unavailable"):
		return "asset_unavailable"
	case strings.Contains(msg, "shell_not_ready"):
		return "shell_not_ready"
	case strings.Contains(msg, "timeout"):
		return "exec_timeout"
	case strings.Contains(msg, "pty"):
		return "pty_broken"
	case errors.Is(err, context.DeadlineExceeded):
		return "exec_timeout"
	}
	return "internal_error"
}

func classifyHTTPStatus(err error) int {
	switch classifyErrCode(err) {
	case "login_failed", "asset_unavailable", "pty_broken":
		return 502
	case "menu_not_found", "shell_not_ready", "exec_timeout":
		return 504
	case "pool_exhausted":
		return 503
	}
	return 500
}

func headTrunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
