# jpipe HTTP API Reference

Base URL: `http://127.0.0.1:9080` (configurable via `port` / `bind` in `config.yaml`).

All request and response bodies are `application/json; charset=utf-8`.

## `POST /v1/exec`

Execute a shell one-line command on an asset.

**Request body:**

| Field | Type | Required | Description |
|---|---|---|---|
| `jumper` | string | yes | Name of the jumpserver in `config.yaml`. |
| `asset` | string | yes | Asset name as it appears on the jumpserver's menu. |
| `cmd` | string | yes | A single shell line. May use `;`, `&&`, `\|`, etc. Must not contain embedded newlines. |
| `timeout_sec` | int | no | Per-command timeout. Defaults to `session.exec_timeout_default_sec` from config. |

**Success response (200):**

```json
{
  "stdout": "...",
  "stderr": "",
  "exit_code": 0,
  "duration_ms": 142,
  "session_reused": true,
  "truncated": false
}
```

`stderr` is always empty in the MVP — PTY mode merges remote stdout and stderr. To capture stderr separately, redirect inside `cmd` (e.g. `cmd 2>/tmp/e; ret=$?; cat /tmp/e; exit $ret`).

**Error response (4xx / 5xx):**

```json
{
  "error": "login_failed",
  "detail": "Permission denied (publickey)",
  "stdout_partial": "",
  "stderr_partial": ""
}
```

| `error` value | HTTP | Meaning |
|---|---|---|
| `bad_request` | 400 | Required field missing or malformed. |
| `unknown_jumper` | 404 | `jumper` not in `config.yaml`. |
| `login_failed` | 502 | ssh login to jumpserver failed. |
| `menu_not_found` | 504 | Spawned ok, but never saw `menu_prompt` within `spawn_timeout`. |
| `asset_unavailable` | 502 | Jumpserver rejected the asset name. |
| `shell_not_ready` | 504 | Asset selected but shell didn't reach ready prompt. |
| `exec_timeout` | 504 | Command exceeded `timeout_sec`. Session is destroyed. |
| `pty_broken` | 502 | PTY closed mid-command. Session is destroyed. |
| `pool_exhausted` | 503 | `max_concurrent` reached and no session was idle. Retry. |
| `internal_error` | 500 | Anything else. |

## `GET /v1/sessions`

List active sessions.

```json
{
  "sessions": [
    {"id": "5ejs/YA-A-highlight-02", "idle_sec": 12, "cmd_count": 5}
  ]
}
```

## `DELETE /v1/sessions/<id>`

Force-close a session. `<id>` is the URL-encoded `jumper/asset`.

```bash
curl -X DELETE "http://127.0.0.1:9080/v1/sessions/5ejs%2FYA-A-highlight-02"
```

Returns 200 with `{"deleted":"..."}` or 404.

## `GET /v1/healthz`

Liveness check.

```json
{"status": "ok", "uptime_sec": 12345, "session_count": 3}
```
