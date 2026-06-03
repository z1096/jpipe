# Configuration Reference

Default location: `~/.jpipe/config.yaml`. Override with `jpipe serve --config <path>`.

## Top-level fields

| Field | Type | Default | Description |
|---|---|---|---|
| `port` | int | `9080` | HTTP listen port. |
| `bind` | string | `"127.0.0.1"` | Bind address. **Do not expose** without first adding auth. |
| `jumpservers` | map | (required, ≥1) | Named jumpservers. See below. |
| `session` | object | (all fields defaulted) | Session pool tuning. See below. |

## `jumpservers.<name>`

| Field | Type | Required | Description |
|---|---|---|---|
| `ssh_alias` | string | yes | `Host` alias in `~/.ssh/config`. |
| `menu_prompt` | string | yes | The literal prompt the bastion shows for asset selection (e.g. `"Opt> "`). |

## `session`

| Field | Type | Default | Description |
|---|---|---|---|
| `idle_timeout_sec` | int | `300` | Idle sessions are evicted + killed after this many seconds. |
| `max_concurrent` | int | `10` | Hard cap on concurrent live sessions. |
| `spawn_timeout_sec` | int | `30` | Wall-clock budget for `ssh` login + menu navigation + shell-ready probe. |
| `exec_timeout_default_sec` | int | `60` | Per-command timeout if request doesn't specify `timeout_sec`. |
| `output_max_bytes` | int | `10485760` (10 MiB) | Max captured output per command. Excess is truncated, `truncated: true` is flagged. |

## Example

See [`configs/config.example.yaml`](../configs/config.example.yaml).
