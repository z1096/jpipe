# jpipe

把交互式 SSH 跳板（如 JumpServer / Teleport 这类必须 TTY 才能进菜单的）封装成本地 REST API，让命令能从脚本 / CI / Claude 非交互地发起到跳板背后的资产主机。

## Quickstart

```bash
# 1. 构建
make build                              # 产物在 bin/

# 2. 准备配置
mkdir -p ~/.jpipe
cp configs/config.example.yaml ~/.jpipe/config.yaml
# 编辑 ~/.jpipe/config.yaml，把里面的 5ejs 改成你 ~/.ssh/config 里的真实跳板别名

# 3. 启动 daemon
./bin/jpipe serve                       # 前台运行；Ctrl-C 退出

# 4. 在另一个 shell 里执行命令
./bin/jpipe exec 5ejs/YA-A-highlight-02 'ls /data'
./bin/jpipe sessions
./bin/jpipe ping
```

## 配置参考

详见 [`docs/config-reference.md`](docs/config-reference.md) 和 [`configs/config.example.yaml`](configs/config.example.yaml)。

## HTTP API

详见 [`docs/api.md`](docs/api.md)。

## 设计

完整设计见 [`docs/design.md`](docs/design.md)。

## 何时不该用 jpipe

- 远端命令是真正交互式（需要 stdin 输入）→ 用 ssh
- 需要传文件 → 用 scp / rsync
- 你的跳板支持 SSH ProxyJump → 用 `ssh -J`
- 跳板和远端都没有 menu 这层 → 你不需要 jpipe，直接 SSH

## License

MIT
