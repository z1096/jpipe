# jpipe — Design Document

Date: 2026-06-03
Status: Draft（设计已与用户对齐 §1-§6，等待 spec review）

---

## 1. Overview

**jpipe** 是一个**守护进程 + CLI 客户端**形态的工具，把"必须通过 TTY 才能进菜单"的交互式 SSH 跳板（典型如开源 JumpServer / Teleport）封装成 REST API，让 SSH 命令能从 Claude / 脚本 / CI / 告警系统**非交互**地发起到跳板背后的资产主机。

### 1.1 Problem statement

很多公司的内网生产主机只能通过 JumpServer 类跳板访问，登录跳板后是一个**交互式菜单**（如 `Opt> `）让用户选资产。这个流程对人类友好但对自动化敌对：

- SSH ProxyJump（`ssh -J`）经常被跳板禁用 port forwarding
- 跳板菜单需要 TTY，但很多自动化环境（CI、Bash 工具、容器）没有 controlling terminal
- 即使能 PTY，菜单交互逻辑要每个调用方各写一遍，难以维护

实际场景：本项目作者维护的 `hl_task` 系统中，生产 `hl_api` 主机 `YA-A-highlight-02` 必须经 `5ejs` JumpServer 访问，运维命令只能人工跑后贴回来。jpipe 要解决的就是这类访问。

### 1.2 Goals

1. 把"跳板后的资产"暴露成 `POST /v1/exec` REST 端点
2. 复用 SSH/跳板长连接，避免每次命令都重新登录（命令延迟 < 200ms）
3. CLI 客户端 `jpipe exec` 体验像普通 SSH 命令（stdout + exit code 透传；stderr 见 §6.3 PTY 限制）
4. 单 Go binary，部署简单（scp 上去就能跑）

### 1.3 Non-goals

- 不取代 SSH 客户端，不做交互式 shell（远端命令必须是 oneline）
- 不做文件传输（用 `jpipe exec '... | base64'` 兜底）
- 不做 stdin 流（请求体里的 `cmd` 即全部输入）
- 不在 MVP 内做多用户隔离 / HTTP 鉴权（daemon 只 bind 127.0.0.1）
- 不在 MVP 内做流式输出（SSE / WebSocket），将来再扩

---

## 2. Architecture

```
┌─────────┐      HTTP/JSON      ┌──────────────┐    PTY    ┌────────────┐
│ jpipe   │ ─────────────────► │ jpipe daemon │ ────────► │  ssh proc  │ ──► jumpserver ──► asset
│ exec... │ ◄───────────────── │ (HTTP server)│ ◄──────── │ (driven by │
└─────────┘   stdout + exit    └──────────────┘  parse    │ state mc)  │
                                       │                   └────────────┘
                              session pool:
                              (jumper, asset) → live PTY
```

**单 Go binary，三种调用形态**：
- `jpipe serve` — 启动 HTTP daemon
- `jpipe exec <jumper>/<asset> '<cmd>'` — CLI 客户端（HTTP client wrapper）
- `POST /v1/exec` — REST endpoint，给其它系统直接调用

**核心组件**：
- HTTP server（标准库 `net/http`）
- Session pool（map[(jumper, asset)] → *Session，带 idle eviction + max concurrent）
- Session 状态机（PTY 子进程驱动 + sentinel-based 命令边界识别）
- CLI client + 配置读取

---

## 3. HTTP API

API 版本前缀：`/v1`，请求 / 响应 body 均为 `application/json; charset=utf-8`。

### 3.1 `POST /v1/exec` — 执行命令

```json
// Request
{
  "jumper": "5ejs",                    // ~/.jpipe/config.yaml 里的 jumpserver 名
  "asset": "YA-A-highlight-02",        // 跳板菜单上的资产名
  "cmd": "ls /data",                   // 远端执行的 shell 一行（可用 ; && | 等组合多语句，但不接受嵌入换行）
  "timeout_sec": 30                    // 可选，默认 60
}

// 200 OK
{
  "stdout": "5e_highlight\narena_highlight_api\n...",
  "stderr": "",
  "exit_code": 0,
  "duration_ms": 142,
  "session_reused": true,
  "truncated": false                   // stdout/stderr 是否被截断
}

// 4xx / 5xx
{
  "error": "session_login_failed",     // 见 §6 错误码表
  "detail": "Permission denied (publickey)",
  "stdout_partial": "",
  "stderr_partial": ""
}
```

### 3.2 `GET /v1/sessions` — 列出活跃会话

```json
{
  "sessions": [
    {"id": "5ejs/YA-A-highlight-02", "idle_sec": 12, "cmd_count": 5},
    {"id": "5ejs/another-asset", "idle_sec": 240, "cmd_count": 1}
  ]
}
```

### 3.3 `DELETE /v1/sessions/<id>` — 强制关闭一个会话

恢复用，如果某个 session 卡死或被认为 "tainted"。

### 3.4 `GET /v1/healthz` — 健康检查

```json
{"status": "ok", "uptime_sec": 12345, "session_count": 3}
```

---

## 4. CLI

### 4.1 子命令

```bash
# 启动 daemon（前台跑）
jpipe serve                                  # 默认 ~/.jpipe/config.yaml, 127.0.0.1:9080
jpipe serve --port 8888 --config /etc/jpipe.yaml

# 执行命令
jpipe exec 5ejs/YA-A-highlight-02 'ls /data'
jpipe exec 5ejs/YA-A-highlight-02 'cat /etc/hosts' --timeout 10

# 管理
jpipe sessions
jpipe close 5ejs/YA-A-highlight-02
jpipe ping                                   # daemon 健康检查
jpipe selftest 5ejs/YA-A-highlight-02        # 真跳板冒烟测试
```

### 4.2 退出码约定

- 远端命令的 exit code 直接透传（0-255 标准范围）
- jpipe 自身故障（网络、配置、协议错误）用 **exit 2** 区分
- daemon unreachable → exit 2 with stderr `jpipe: error: daemon not reachable at 127.0.0.1:9080`

### 4.3 stdout/stderr 路由

- 远端命令的所有输出（stdout + stderr 合流，见 §6.3 PTY 限制）→ CLI 的 stdout
- HTTP response 里 `stderr` 字段（MVP 始终空）→ 当前不写 CLI 任何流；当未来分离后会写 CLI 的 stderr
- jpipe 自身的错误（daemon unreachable、协议错、配置错）→ CLI 的 stderr，前缀 `jpipe: error:`

---

## 5. 配置

### 5.1 路径

默认 `~/.jpipe/config.yaml`，可通过 `--config` 覆盖。

### 5.2 Schema

```yaml
# Daemon HTTP server 监听
port: 9080
bind: "127.0.0.1"                       # 默认 localhost only

# 跳板定义（name → ssh host 映射）
jumpservers:
  5ejs:
    ssh_alias: 5ejs                     # ~/.ssh/config 里的 Host 别名
    menu_prompt: "Opt> "                # 跳板菜单 prompt（可定制）
    # menu_prompt_regex: "^Opt> "       # 二选一：用 regex
  # 例：将来加另一个跳板
  # corp-bastion:
  #   ssh_alias: corp-bastion
  #   menu_prompt: "asset>"

# Session 池策略
session:
  idle_timeout_sec: 300                 # 5 分钟没用就 evict + kill
  max_concurrent: 10                    # 池子最多 10 个 session
  spawn_timeout_sec: 30                 # 单次 spawn (含菜单选资产) 超时
  exec_timeout_default_sec: 60          # 单条命令默认超时
  output_max_bytes: 10485760            # 10 MB，超过截断
```

### 5.3 鉴权（MVP 不做，但留位）

daemon 只 bind 127.0.0.1 → 默认安全；如果将来要开放，在 config 加 `auth: { mode: "token", token: "..." }` 字段。

---

## 6. Session 生命周期 & 状态机

这是 jpipe 的工程内核。

### 6.1 单次 exec 请求的数据流

```
HTTP Request {jumper:5ejs, asset:YA-A-..., cmd:"ls /data"}
    │
    ▼
┌──────────────┐
│   Router     │  查 sessionPool[(5ejs, YA-A-...)]
└──────┬───────┘
       │ 已有 + idle → 复用
       │ 无 → spawn 新 session（带创建锁，避免并发 spawn 同一 session）
       ▼
┌──────────────────────────────────────────────────────────────┐
│  Session: 1 个 ssh subprocess + PTY                          │
│                                                              │
│  状态机:                                                     │
│   [INIT] ─spawn ssh→ wait "Opt> " ─→ [AT_MENU]              │
│   [AT_MENU] ─send asset\r→ wait shell prompt ─→ [READY]     │
│   [READY] ←─ exec mutex 保护，一次一个命令                   │
└──────┬───────────────────────────────────────────────────────┘
       │
       │ 拿到 mutex 后:
       │   write: "<cmd>; printf '\n__JPIPE_END_%d_<TOKEN>__\n' $?"
       │   read until: see "__JPIPE_END_<exit>_<TOKEN>__"
       │   strip marker, parse exit code, return stdout
       ▼
HTTP Response
```

### 6.2 状态机详解

| 状态 | 进入条件 | 退出条件 | 超时（默认） |
|---|---|---|---|
| `INIT` | `spawn ssh <jumper>` 调用 | 输出里出现 jumper 的 `menu_prompt` | `spawn_timeout_sec` |
| `AT_MENU` | 进入 INIT 完成（看到菜单 prompt） | 输入资产名 + `\r` 后，输出里看到资产 shell 的第一个 prompt（按 `__JPIPE_READY_<TOKEN>__` 标记探测） | `spawn_timeout_sec` |
| `READY` | 资产 shell 初始化完成 | 收到 exec 请求 → 锁 mutex → 进 `EXECUTING` | （等待） |
| `EXECUTING` | 拿到 mutex 后 | 看到 sentinel marker → 释放 mutex 回 `READY` | `timeout_sec`（请求带的） |
| `DEAD` | 任何不可恢复错误 / EOF / SIGCHLD | （永久态，等清理 goroutine 回收） | — |

**进入 `READY` 的探测技巧**：选完资产后远端可能输出 `Last login: ...` 等 banner，prompt 不可预测。所以选完资产后立刻发一个 echo marker：
```
echo __JPIPE_READY_<TOKEN>__
```
看到这个 marker 即知道 shell 完全就绪。

### 6.3 命令边界靠 sentinel marker

```bash
# daemon 实际发给 PTY 的字节:
<cmd>; printf '\n__JPIPE_END_%d_<TOKEN>__\n' $?
```

- `<TOKEN>` 是 session 启动时生成的随机串（16 字符 = 76 bit 熵），防止 cmd 自身输出意外撞到 marker。理论碰撞概率极低（cmd 输出 1GB 也只有 ~10^-14），不做额外防御
- 读取 PTY 输出直到匹配 `__JPIPE_END_<num>_<TOKEN>__`
- `stdout = marker 之前的内容`（去掉命令回显第一行）
- `exit_code = num`
- 如果用户 cmd 把 stderr 重定向到 stdout（`2>&1`）则 stderr 字段为空，否则需要在 daemon 侧分离 PTY 的 stderr 通道（**MVP 阶段不分离 stderr，整个塞 stdout，response 里 stderr 始终为空字符串**——这是 PTY 模式的固有限制）

> ⚠️ **关于 stderr 的折中**：PTY 模式下 stdout 和 stderr 合流在同一字节流上。要分离需要在远端命令前后做 file descriptor 重定向（复杂）。MVP 决定：**全部输出归到 stdout 字段，stderr 字段始终为空**。客户端如果需要分离，可以让 cmd 自己处理：`cmd 2>/tmp/stderr; cat /tmp/stderr >&2; ...`。

### 6.4 一个 (jumper, asset) = 一个 PTY

session 内部 `sync.Mutex`：
- 并发请求对**同一 session** → 排队串行执行
- 不同 (jumper, asset) → 各自独立 PTY，完全并行

为什么不在一个 PTY 里多路复用：PTY 字节流本质是顺序的，复用需要在协议层包帧（如 SSH 自带的 channel multiplexing），那是另一个项目。jpipe MVP 假设：单 asset 的并发请求量不大，串行可以接受。

### 6.5 Session 池策略

```yaml
session:
  idle_timeout_sec: 300        # 5 分钟没用就 evict + kill
  max_concurrent: 10           # 池子最多 10 个 session
```

- 池满 + 新请求 → 强制 evict 一个最久 idle 的
- 池满 + 所有 session 都在 busy → 返回 503 `pool_exhausted`
- 后台 goroutine 每 30 秒扫一次池子，evict 超时的 session

---

## 7. 错误处理

### 7.1 错误码表

| `error` 值 | HTTP | 触发场景 | session 处置 |
|---|---|---|---|
| `bad_request` | 400 | 请求字段缺失或非法 | — |
| `unknown_jumper` | 404 | `jumper` 不在 config 里 | — |
| `login_failed` | 502 | ssh 登录跳板失败 | 不创建 |
| `menu_not_found` | 504 | spawn 后没看到菜单 prompt | 自杀 |
| `asset_unavailable` | 502 | 输入资产名后跳板返回错误 | 自杀 |
| `shell_not_ready` | 504 | 选定资产后没拿到 shell prompt | 自杀 |
| `exec_timeout` | 504 | 单条命令超过 timeout_sec | 先发 Ctrl-C 等 2s 再 kill，session **evict** |
| `pty_broken` | 502 | PTY 读到意外 EOF / SSH 链路掉 | 自杀 |
| `output_truncated` | 200 (带 flag) | 输出超过 `output_max_bytes` | 保留 |
| `pool_exhausted` | 503 | 池满 + 所有 session busy | — |

### 7.2 "session 出问题就直接扔"原则

任何状态机出错的 session 立刻 evict、不尝试修复。下次同 (jumper, asset) 请求重新 spawn。

唯一例外：`output_truncated`——sentinel 已经看到 = 命令结束 = shell 回到 prompt，session 状态干净，保留。

### 7.3 Daemon 生命周期

| 信号 | 行为 |
|---|---|
| `SIGTERM` / `SIGINT` | 1. HTTP server 停接新请求；2. 等所有 in-flight exec 跑完或超时（最多 30s）；3. 对所有 session 发 `exit` + kill ssh；4. 进程退出 |
| `SIGHUP` | 重读 config.yaml（仅 jumpservers map 和 session 参数热生效，端口需重启） |
| handler panic | recover → 写 500 → log 完整 stack → session 不动（除非 panic 在 session 自身代码里，那 evict） |

### 7.4 日志结构（structured JSON）

```json
{
  "ts": "2026-06-03T16:42:11+08:00",
  "level": "info",
  "event": "exec",
  "jumper": "5ejs",
  "asset": "YA-A-highlight-02",
  "cmd_head": "ls /data",
  "exit_code": 0,
  "duration_ms": 142,
  "session_id": "5ejs/YA-A-highlight-02",
  "session_reused": true,
  "stdout_bytes": 384,
  "stderr_bytes": 0
}
```

`cmd_head` 是 cmd 截断到 200 字符（避免日志被超长命令撑爆）。session 生命周期事件（spawn/evict/dead）也都打 Info。

---

## 8. 测试策略

### 8.1 第 1 层：纯单元测试（CI 跑）

- **State machine**：用 `bytes.Buffer` 作为伪 PTY，喂入预录的字节流，断言状态转移正确
- **Sentinel parser**：marker 提取的边界（marker 被截在两次 read 之间、marker 在大输出中间、用户命令意外打印类似 marker 的串）
- **Config loader**：yaml 解析、字段验证、默认值
- **HTTP handler**：`httptest.NewRecorder` + mock pool

目标：核心包覆盖率 80%+

### 8.2 第 2 层：Fake JumpServer 集成测试（CI 跑）

`cmd/fakejs/` 子项目：一个 Go binary，假跳板，被 daemon 当 ssh 子进程拉起。

```
启动后立刻打印: Opt>
读到一行 = 资产名 → 打印 "Last login: ..." + 切到 sh -c "/bin/bash --norc"
然后透传 stdin/stdout
```

测试方式：
```go
func TestExec_HappyPath(t *testing.T) {
    daemon := startDaemonWithSshOverride(t, "./fakejs")
    defer daemon.Stop()
    rsp := daemon.Exec("local/test-asset", "echo hello")
    assert.Equal(t, "hello\n", rsp.Stdout)
    assert.Equal(t, 0, rsp.ExitCode)
}
```

覆盖：PTY 字节流、状态机、marker、session 复用、池满 evict、SIGTERM 优雅退出。不依赖真跳板，CI 友好。

### 8.3 第 3 层：真跳板冒烟测试（手动 / on-demand）

`jpipe selftest 5ejs/YA-A-highlight-02`：
- 跑 5-10 个真实命令对真跳板
- 验证延迟、session 复用、SIGTERM
- 失败时打详细日志
- 只在本地开发机或专门的 release 流程跑，CI 不跑

### 8.4 不覆盖的（YAGNI）

- 压力 / 并发极限测试
- Fuzz
- 跨多跳板 E2E

---

## 9. 仓库目录结构

```
jpipe/
├── cmd/
│   ├── jpipe/                  ← 主 binary，cobra 子命令
│   │   └── main.go
│   └── fakejs/                 ← 假跳板（仅集成测试用）
│       └── main.go
│
├── internal/
│   ├── config/                 ← config.yaml 解析 + 默认值
│   │   ├── config.go
│   │   └── config_test.go
│   ├── session/                ← Session 状态机 + PTY 驱动 + sentinel
│   │   ├── session.go
│   │   ├── statemachine.go
│   │   ├── sentinel.go
│   │   └── *_test.go
│   ├── pool/                   ← Session 池
│   │   ├── pool.go
│   │   └── pool_test.go
│   ├── server/                 ← HTTP server + handler
│   │   ├── server.go
│   │   ├── handler.go
│   │   └── handler_test.go
│   └── client/                 ← CLI 客户端的 HTTP client
│       └── client.go
│
├── docs/
│   ├── design.md               ← 本文档
│   ├── config-reference.md     ← config.yaml 字段完整说明
│   └── api.md                  ← HTTP API 参考
│
├── configs/
│   └── config.example.yaml
│
├── scripts/
│   ├── smoke.sh                ← 真跳板冒烟
│   └── install-systemd.sh      ← 可选：装成 systemd 服务
│
├── go.mod
├── go.sum
├── Makefile
├── .gitignore
├── LICENSE                     ← MIT (默认)
└── README.md
```

### 9.1 外部依赖（最小集）

```go
require (
    github.com/creack/pty v1.x         // PTY 子进程
    github.com/spf13/cobra v1.x        // CLI 子命令
    github.com/sirupsen/logrus v1.x    // 结构化日志（与 hl_task 同栈）
    github.com/stretchr/testify v1.x   // 测试
    gopkg.in/yaml.v3 v3.x              // YAML 解析（轻量，不上 Viper）
)
```

不引：web 框架（`net/http` 足够）、ORM（无 DB）、DI 框架（项目太小）

---

## 10. 默认选择 / 待 review 决策

这些是设计期间没显式讨论、按 sensible default 锁进 spec 的，review 时可以调整：

- **License**: MIT（最宽松，常见）
- **YAML 库**: `gopkg.in/yaml.v3`（不上 Viper，MVP scope 不需要）
- **`cmd/fakejs/` 是否纳入仓库**: 是（让 CI 测试更扎实，增加一个 binary 维护成本可接受）
- **日志库**: `logrus`（跟 hl_task 同栈，便于以后复用 utility）
- **stderr 分离**: 不分离，整个塞 stdout（见 §6.3 折中说明）

---

## 11. Future work（不在 MVP）

- 流式输出（SSE 或 WebSocket 长连接）
- HTTP token / mTLS 鉴权
- 多用户隔离 / 审计日志（落到外部存储）
- 文件上传 / 下载（scp-like）
- 跳板 prompt 自动探测（不需要在 config 写死 `menu_prompt`）
- Metrics（Prometheus exposition）

---

## 12. Open questions

无（所有讨论中的疑问点都在 §10 解决）。Review 期间如有疑问添加到这里。
