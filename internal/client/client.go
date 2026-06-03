// Package client is the HTTP client used by jpipe CLI subcommands to talk
// to the local daemon.
package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Client is the daemon's HTTP client.
type Client struct {
	base string
	hc   *http.Client
}

// New returns a Client targeting the given base URL (e.g. http://127.0.0.1:9080).
func New(base string) *Client {
	return &Client{
		base: base,
		hc: &http.Client{
			Timeout: 5 * time.Minute,
		},
	}
}

// ExecRequest mirrors the server's request body.
type ExecRequest struct {
	Jumper     string `json:"jumper"`
	Asset      string `json:"asset"`
	Cmd        string `json:"cmd"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

// ExecResponse mirrors the server's success response body.
type ExecResponse struct {
	Stdout        string `json:"stdout"`
	Stderr        string `json:"stderr"`
	ExitCode      int    `json:"exit_code"`
	DurationMs    int64  `json:"duration_ms"`
	SessionReused bool   `json:"session_reused"`
	Truncated     bool   `json:"truncated"`
}

// SessionItem is one row in the GET /v1/sessions response.
type SessionItem struct {
	ID       string `json:"id"`
	IdleSec  int    `json:"idle_sec"`
	CmdCount int    `json:"cmd_count"`
}

// RemoteError is the error type returned when the daemon responds with an
// HTTP error and a JSON body.
type RemoteError struct {
	HTTPStatus int
	Code       string
	Detail     string
}

func (e *RemoteError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Detail)
	}
	return e.Code
}

// Exec posts to /v1/exec.
func (c *Client) Exec(req ExecRequest) (*ExecResponse, error) {
	var out ExecResponse
	if err := c.post("/v1/exec", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSessions does GET /v1/sessions.
func (c *Client) ListSessions() ([]SessionItem, error) {
	var resp struct {
		Sessions []SessionItem `json:"sessions"`
	}
	if err := c.get("/v1/sessions", &resp); err != nil {
		return nil, err
	}
	return resp.Sessions, nil
}

// CloseSession does DELETE /v1/sessions/<urlencoded id>.
func (c *Client) CloseSession(id string) error {
	u := c.base + "/v1/sessions/" + url.PathEscape(id)
	req, err := http.NewRequest("DELETE", u, nil)
	if err != nil {
		return err
	}
	return c.do(req, nil)
}

// Ping does GET /v1/healthz.
func (c *Client) Ping() error {
	return c.get("/v1/healthz", nil)
}

func (c *Client) get(path string, out any) error {
	req, err := http.NewRequest("GET", c.base+path, nil)
	if err != nil {
		return err
	}
	return c.do(req, out)
}

func (c *Client) post(path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", c.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
	rsp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer rsp.Body.Close()
	bodyBytes, _ := io.ReadAll(rsp.Body)
	if rsp.StatusCode >= 400 {
		var er struct {
			Error  string `json:"error"`
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(bodyBytes, &er)
		return &RemoteError{HTTPStatus: rsp.StatusCode, Code: er.Error, Detail: er.Detail}
	}
	if out != nil {
		return json.Unmarshal(bodyBytes, out)
	}
	return nil
}
