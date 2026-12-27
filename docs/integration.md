# MyAgents 0.7.1 的运行方式

## 连接和生命周期

桌面端启动时自动连接本机后台。即使没有项目，工作台也会显示主机名和工具检测结果。后台仍在运行且上次选中的项目仍然打开时，重新启动桌面应用会回到该项目。最近打开的目录只存放在本机。

「手机配对」用于从本机发出配对邀请。「连接其他电脑」用于接收另一台电脑的邀请。收到远程快照后，应用才会切换工作区。切回本机时，应用会恢复本次运行期间保留的本机草稿。

```text
NSGo 桌面端 (internal/ui) ── 当前用户 Unix socket ─┐
                                                   ├── myagentsd ── workspace.Hub
NSGo 手机端 (internal/ui) ── 私网或持久外网 · TLS 1.3 ┘               ├─ 工作树 A · workspace.Host · Git / Codex / Claude / agy
                                                                       └─ 工作树 B · workspace.Host · Git / Codex / Claude / agy
```

- `cmd/myagentsd` 处理用户级服务的启停。`scripts/install-macos.command` 安装 [macOS LaunchAgent](https://developer.apple.com/library/archive/documentation/MacOSX/Conceptual/BPSystemStartup/Chapters/CreatingLaunchdJobs.html)（`RunAtLoad` 与 `KeepAlive`），进程不依赖桌面窗口，电脑重启登录后自动拉起。客户端退出只关闭自己的请求和连接，已提交到工具的轮次继续由服务持有。
- `internal/daemon` 用文件锁限制同一数据目录的服务实例。Unix socket 为 0600，所在目录要求 0700。仅本机接口可以添加和移除根目录、查找和恢复历史、开启和撤销共享。`/health` 返回服务 PID。启动时自动清理旧版遗留的第三方推送配置文件。
- `internal/workspace` 统一负责工作树生命周期与单工作树引擎：
  - `Hub`（`hub.go`）校验 Git 根目录、去重并阻止父子项目重叠，每个根目录对应独立 `Host` 和随机运行代次（Epoch），项目清单通过临时文件原子替换。
  - `Host`（`host.go`、`review.go`）为每个工作树独立串行化写入请求，校验工作树标识、命令 ID、会话、轮次、许可 ID 与文件版本；同一运行代次内相同命令 ID 返回幂等缓存结果。
  - `Repo`（`git.go`）通过 Git 的 NUL 分隔状态清单读取有界差异预览，写审查意见前重新校验文件版本，桌面和手机共享同一份审查记录。
- `internal/remote` 手机接口只允许 `/pair`、`/v1/watch` 和 `/v1/do`。二维码携带服务器自签证书、一次性配对令牌和路由信息；手机独立固定（pin）该证书并校验主机标识。配对成功后换发 32 字节高熵访问凭据，手机以 `SecretAfterFirstUnlockThisDeviceOnly` 级别写入系统安全存储（Keychain / Keystore）。Mac 将令牌 SHA-256 摘要、TLS 证书与私钥（以及外网模式下的独立 Ed25519 隧道密钥与固定路由）保存在权限为 `0600` 的 `device.json` 中，服务重启或电脑重启后自动恢复。手动撤销会关闭连接、清理临时密钥并删除 `device.json`。
- `internal/protocol` 定义前后端共享的 `Watch`、`Do` 快照模型与 Unified Diff 行解析器。`Hub` 监听各工作树的更新，客户端长轮询获取聚合快照。
- `internal/ui` 与 `assets` 承载全部桌面端与移动端界面、路由状态、原生系统通知调度及 macOS Dock 图标注入；工程根目录 `main.go` 仅保留薄启动入口。

## 工具（`internal/agent`）

| 工具 | 接口与能力 |
|---|---|
| Codex | `internal/agent/codex` 通过 [App Server](https://developers.openai.com/codex/app-server/) 的标准输入输出协议通信。支持新建、列出、恢复、发送、运行时补充、停止、流式消息、命令输出及文件和命令审批，列出本目录最近 40 条内符合条件的历史 |
| Claude Code | `internal/agent/claude` 启动 Node 和内置的 `internal/agent/claude/bridge/claude.mjs`，通过 [Claude Agent SDK](https://code.claude.com/docs/en/agent-sdk/overview) 调用本机 CLI。使用 `query`、`listSessions`、`getSessionMessages`，会话 ID 加 `claude:` 前缀。支持流式文本、工具调用、审批、取消、后续轮次 |
| Antigravity | `internal/agent/antigravity` 使用 [Google Antigravity ACP](https://antigravity.google/docs/ide/extensions/acp/) 与本机 `agy acp --stdio` 通信。支持新建、列出、恢复、流式文本、工具进度、单次审批、停止与多轮对话，会话名使用 `agy:` 前缀 |

Claude 使用用户级设置，限制内置工具为 Read、Glob、Grep、Write、Edit、Bash，开启 strictMcpConfig。根据 [Claude SDK 权限机制](https://code.claude.com/docs/en/agent-sdk/permissions)，仅在触发 `canUseTool` 时展示输入和单次决定。权限受用户配置影响。此配置不提供独立的操作系统级文件隔离。禁止将手机访问授予不受信任的人。

新增执行器要实现 `agent.Adapter` 与 `agent.Connection`（定义于 `internal/agent/agent.go`），在 `internal/daemon/server.go` 注册。按来源命名会话和请求，回复或断开时清理该工具的未完成审批。手机和桌面通过能力表展示可选工具。未实现运行时补充的工具继续使用草稿模式。

## Antigravity 会话边界

`internal/agent/antigravity` 首次访问时才为当前根目录启动 CLI，ACP v1 初始化后使用 `session/new`、`session/list`、`session/load` 和 `session/prompt`。仅恢复 CLI 能列出、规范路径等于当前工作树且没有附加工作区的历史。历史文本回放与实际轮次分开，避免历史消息重复通知。禁止由前端代理执行文件读写和终端请求。默认自定义项关闭，未启用自动放行权限。

参考 [ACP 会话设置](https://agentclientprotocol.com/protocol/session-setup) 和 [轮次协议](https://agentclientprotocol.com/protocol/prompt-turn)。权限决定与当前会话、轮次和请求 ID 绑定，只返回工具实际提供的一次性选项。未提供一次性许可、内容超出 24 KB 或失效的请求会取消。中止通过 `session/cancel` 发出，不承诺回滚磁盘文件。

## 持久公网链路与手机端原生推送

1. **隔离密钥与确定性域名**：开启外网连接时，`internal/remote` 在回环地址上分别启动内层 TLS 1.3 服务（`127.0.0.1:0`）和仅接受随机秘密路径 `/connect/<id>` 的本地 WebSocket 转发器（`127.0.0.1:0`），并在内存中生成专用的 OpenSSH Ed25519 密钥对。系统 SSH 客户端以隔离模式（`-F /dev/null`、`IdentitiesOnly=yes`、`IdentityAgent=none`）连接 [srv.us](https://srv.us/)，完全不读取用户的 `~/.ssh` 配置或个人密钥。由于 `srv.us` 基于公钥指纹确定性派生子域名，同一配对记录在断线重连或电脑重启后始终获得完全一致的 `<hash>.srv.us` 入口。中继主机公钥保存在私有目录的 `known_hosts` 中，后续若发生指纹变更将直接拒绝。
2. **后台自愈守护与重启恢复**：隧道守护协程持续监控 SSH 连接生命周期，启用 `ServerAliveInterval` 心跳检测；遇到网络抖动、休眠唤醒或中继断开时，按指数退避（1s 至 15s）自动重建转发，且不会销毁已配对状态。电脑重启后，`remote.Restore` 在回环随机端口（`127.0.0.1:0`）恢复原有 `127.0.0.1` 证书与访问摘要，避免临时端口占用冲突，并在后台异步启动隧道守护，即使开机初期 Wi-Fi 尚未就绪也能在联网后自动上线。
3. **双层加密与客户端自动重连**：手机通过 WSS 连接外网入口后，在二进制流内建立独立的 TLS 1.3 会话，严格校验首次扫码固定的服务器证书；外层中继仅转发密文，不可见 Bearer 凭据、控制指令与项目内容。网络断开时客户端立即清理空闲连接池并自动轮询重连；手机冷启动若检测到已保存的配对凭据会自动发起连接，遇到电脑正在重启时自动等待上线，收到 `401` 撤销响应则立即退出重连并提示重新配对。
4. **端到端手机原生通知（零第三方依赖）**：`internal/workspace` 为每个项目维护去重后的最近 50 条审批、完成和失败事件。`internal/ui` 完全不依赖 ntfy 或 Bark，直接通过上述加密链路生成操作系统原生通知：
   - **前台与 Android 后台常驻**：`nsgo.yaml` 声明 `android.data_sync: true`，手机连接并开启通知后在 Android 上启动 `DataSyncService` 前台常驻服务，熄屏或切换应用后保持长轮询连接，秒级触发系统通知。
   - **系统级后台定时刷新兜底**：`nsgo.yaml` 声明 `background.refresh: true`，在 `main` 启动前通过 `ui.RegisterBackgroundPush` 注册无界面后台处理器（Android `JobScheduler` 带 `RECEIVE_BOOT_COMPLETED` 跨手机重启保留调度，iOS `BGTaskScheduler`）。当前台未连接时，系统唤醒后台处理器读取安全存储凭据，拉取快照并通过 `BackgroundRefresh.Notify` 发送系统原生通知。
   - **持久化游标去重与点击直达**：提醒开关与已通知事件 ID 游标保存在本机 `Storage` 中，前台流与后台刷新互斥共享同一份游标，确保历史消息不刷屏、同一事件不重复提醒、待批请求已处理后不误报。点按系统通知通过 `OnNotificationPress` 自动重连电脑并跳转到对应项目与会话。
