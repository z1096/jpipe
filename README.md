# jpipe

把交互式 SSH 跳板（如 JumpServer）封装成 REST API，让命令能从脚本 / CI / Claude 非交互地发起到跳板背后的资产主机。

**状态**：设计阶段。完整设计文档见 [`docs/design.md`](docs/design.md)。

## 一句话定位

- 守护进程（`jpipe serve`）维护与跳板的长连接 + session 池
- CLI（`jpipe exec <jumper>/<asset> '<cmd>'`）是它的 HTTP client 嬢包
- 也直接接受 REST 调用（`POST /v1/exec`）

## 使用预览（设计稿）

```bash
# 启动 daemon
jpipe serve                # bind 127.0.0.1:9080，读 ~/.jpipe/config.yaml

# 执行命令（跟普通 SSH 一样）
jpipe exec 5ejs/YA-A-highlight-02 'ls /data'
jpipe exec 5ejs/YA-A-highlight-02 'ps -ef | grep hl_api'

# REST 调用
curl -X POST 127.0.0.1:9080/v1/exec \
  -H 'Content-Type: application/json' \
  -d '{"jumper":"5ejs","asset":"YA-A-highlight-02","cmd":"ls /data"}'
```

## 何时不该用 jpipe

- 远端命令是真正交互式（需要 stdin 输入）→ 用 ssh
- 需要传文件 → 用 scp / rsync
- 你的跳板支持 SSH ProxyJump → 用 `ssh -J`
- 跳板和远端都没有 menu 这层 → 你不需要 jpipe，直接 SSH

## 项目结构

详见 [`docs/design.md` §9](docs/design.md#9-仓库目录结构)。

## License

MIT
