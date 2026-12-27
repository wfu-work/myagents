<div align="center">

<img src="assets/logo.svg" width="92" height="92" alt="MyAgents 汇流" />

# MyAgents

**面向 Codex、Claude Code 与 Antigravity 的多工作树后台托管与手机远程协同工作台**

[![Version](https://img.shields.io/badge/version-0.7.1-1969DC?style=flat-square)](nsgo.yaml)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![UI](https://img.shields.io/badge/UI-NSGo_v0.7.0-0D9488?style=flat-square)](go.mod)
[![Platform](https://img.shields.io/badge/platform-macOS_·_Android_·_iOS-1E293B?style=flat-square)](#从源码构建)
[![Security](https://img.shields.io/badge/transport-Nested_TLS_1.3-168160?style=flat-square)](#安全模型与使用边界)

[核心特性](#核心特性) · [界面预览](#界面预览) · [架构设计](#架构设计) · [快速开始](#快速开始) · [远程连接与自动重连](#远程连接与自动重连) · [手机原生推送](#手机原生推送) · [从源码构建](#从源码构建) · [安全边界](#安全模型与使用边界)

</div>

---

## 简介

**MyAgents** 将 Apple Silicon Mac 上的 **Codex**、**Claude Code** 和 **Antigravity** 统一托管在系统级用户守护进程中。关闭桌面窗口不会中断正在执行的任务；出门在外时，你可以通过手机随时切换项目、查看实时流式输出、追问或急停任务、审批工具请求，以及对 Git 变更逐行写审查意见并带回会话。

**v0.7.1** 启动后直接进入本机工作台。首次使用时可以查看电脑名称、后台状态和检测到的编程工具，通过「添加项目」选择仓库。「手机配对」和「连接其他电脑」各有独立入口。

## 核心特性

- **三大智能体原生协同** — 统一接入本机已登录的 **Codex**（App Server 协议，支持运行中实时补充 `Steer`）、**Claude Code**（Claude Agent SDK 桥接）与 **Antigravity**（ACP v1 标准协议），直接复用本机账户、模型配置与上下文历史。
- **多 Git Worktree 真并行** — 最多同时挂载 **12 个**独立 Git 仓库或 `git worktree` 并行推进编码；内置规范路径去重与父子目录重叠拦截，防止多任务交叉覆盖。「多窗会话」视图支持多项目并排监控与独立交互。
- **脱离界面的常驻后台** — 由 macOS `LaunchAgent`（`dev.wfu.myagents`）随系统登录自动拉起并保活，桌面端与手机端均为无状态视图层，随时退出或重连不影响在途轮次；支持直接发现并恢复本机终端发起的历史 CLI 会话。
- **一次扫码，跨重启自动重连** — 免账号外网模式采用内存隔离生成的专用 Ed25519 密钥连接 `srv.us`，获得基于公钥指纹的确定性固定入口，并在后台自动心跳保活与退避重连。Mac 重启后自动在随机回环端口恢复固定证书的 **内层 TLS 1.3** 服务，手机打开即自动重连。
- **零第三方依赖的手机原生推送** — 提醒直接通过手机与 Mac 的端到端加密连接投递，绝不向任何第三方推送服务器发送任务状态：Android 支持 `DataSyncService` 后台实时常驻（熄屏秒级提醒）与 `JobScheduler` 开机自启后台拉取双保险；iOS 支持连接期实时通知与 `BGTaskScheduler` 系统后台刷新，点击通知自动重连并直达目标会话。
- **掌上逐行 Diff 代码审查** — 实时汇总工作区相对 `HEAD` 的净变更（含已暂存与未跟踪文本），支持在手机或桌面点击具体代码行保存审查批注、追踪文件版本演进，并一键将代码位置与意见带回对话草稿。

## 界面预览

### Mac 桌面端

| 任务列表与当前对话 | 代码变更与逐行审查 |
| :---: | :---: |
| ![桌面工作台](docs/screenshots/desktop-work.png) | ![代码变更审查](docs/screenshots/desktop-diff.png) |
| **全部工作树总览** | **通知中心与原生推送状态** |
| ![全部项目](docs/screenshots/desktop-projects.png) | ![桌面通知中心](docs/screenshots/desktop-alerts.png) |

### 手机移动端

| 远程运行 Antigravity | 原生通知中心 | 连接电脑 |
| :---: | :---: | :---: |
| ![手机运行 Antigravity](docs/screenshots/phone-antigravity.png) | ![手机原生通知中心](docs/screenshots/phone-alerts.png) | ![手机连接页](docs/screenshots/mobile-welcome.png) |

[深色精简侧栏](docs/screenshots/desktop-compact-dark.png) · [Android 应用列表](docs/screenshots/android-launcher.png) · [多窗并行会话（早期版本）](docs/screenshots/desktop-grid.png) · [自动重连（早期版本）](docs/screenshots/phone-reconnect.png)

## 架构设计

```mermaid
flowchart LR
    Desktop["Mac 桌面端<br/>internal/ui"] -- "Unix Socket (0600)" --> Daemon
    Phone["Android / iOS 手机端<br/>internal/ui · 原生后台推送"] -- "局域网 / Tailscale / srv.us WSS<br/>+ 内层固定证书 TLS 1.3" --> Remote["internal/remote<br/>配对鉴权与隧道自愈守护"]
    Remote --> Daemon["myagentsd 守护进程<br/>cmd/myagentsd · internal/daemon"]
    Daemon --> Hub["internal/workspace<br/>多工作树 Hub · 单工作树 Host · Git Diff"]
    Hub --> Agents["internal/agent<br/>codex · claude · antigravity"]
```

```text
myagents/
├── main.go                     # 桌面与移动端极简启动入口
├── nsgo.yaml / go.mod          # NSGo 跨平台应用声明与 Go 模块定义
├── assets/                     # 应用图标资源与 embed 导出包
├── cmd/myagentsd/              # Mac 用户级后台守护进程入口
├── internal/
│   ├── ui/                     # 跨端界面、路由、原生后台推送、平台与 Dock 适配
│   ├── daemon/                 # 本机 Unix Socket 守护服务端与客户端
│   ├── remote/                 # 手机扫码配对、内层 TLS 1.3 与外网 SSH 隧道自愈守护
│   ├── workspace/              # 多工作树 Hub、单工作树会话引擎、Git Diff 与代码审查
│   ├── agent/                  # 智能体统一接口及 codex / claude（含 bridge）/ antigravity 适配器
│   └── protocol/               # 前后端共享快照、控制命令与统一 Diff 解析
├── scripts/                    # macOS 后台服务安装/停止、图标生成与端到端测试脚本
└── docs/                       # 技术架构说明、验证记录与实机截图
```

| 模块路径 | 职责说明 |
| :--- | :--- |
| [`internal/ui`](internal/ui) / [`assets`](assets) | 跨平台响应式界面、手机端系统原生推送（前台实时常驻 + 后台定时刷新）、macOS Dock 图标注入 |
| [`cmd/myagentsd`](cmd/myagentsd) / [`internal/daemon`](internal/daemon) | 用户级后台守护进程入口，文件锁防重入，仅通过本机 `0600` Unix Socket 暴露项目管理与共享开关 |
| [`internal/workspace`](internal/workspace) | 多工作树生命周期编排（上限 12 个、禁止父子目录重叠）、单工作树命令串行化、Git 有界差异提取与版本化审查批注 |
| [`internal/remote`](internal/remote) | 单次扫码配对、内层固定证书 TLS 1.3 服务端/客户端、隔离 Ed25519 确定性外网隧道守护与跨重启恢复 |
| [`internal/agent`](internal/agent) | 智能体标准协议抽象及 [`codex`](internal/agent/codex)、[`claude`](internal/agent/claude)（内置 Node SDK 桥接）、[`antigravity`](internal/agent/antigravity) 实现 |
| [`internal/protocol`](internal/protocol) | 零外部依赖的快照状态、控制指令数据结构与 Unified Diff 行号解析 |

> 深入实现细节请参阅 [技术架构说明](docs/integration.md)，测试覆盖与实网验证结果请参阅 [验证记录](docs/verification.md)。

## 快速开始

在 [GitHub Releases](https://github.com/wfu-work/myagents/releases/latest) 下载对应平台的包。Mac 压缩包包含桌面应用、后台程序和安装脚本。Android APK 使用固定的发布证书，无法直接覆盖本地调试版。iOS 真机 IPA 需要自行签名，模拟器版仅适用于 Apple Silicon。

### 1. 环境准备

- **硬件与系统**：Apple Silicon Mac（macOS 13.0 及以上）
- **基础工具**：`git`、`node`、`npm`（首次安装后台时用于下载锁定版本的 `@anthropic-ai/claude-agent-sdk`）
- **智能体 CLI**（按需安装并提前在终端完成登录）：

```sh
codex login status   # 核对 Codex 登录状态
claude auth status   # 核对 Claude Code 登录与服务配置
agy --version        # 需支持 agy acp 的 Antigravity CLI，首次使用执行 agy login
```

### 2. 安装后台服务并启动桌面端

在工程根目录执行安装脚本以注册并启动 `dev.wfu.myagents` 用户级 LaunchAgent：

```sh
./scripts/install-macos.command
```

打开构建好的 `MyAgents.app`（或直接运行 `go run .`）：

1. 桌面端启动后自动进入本机工作台，显示电脑名称、后台状态和检测到的工具。点击 **「添加项目」** 选择受信任的 Git 仓库根目录，或点击 **「输入路径」** 手动填写。后台已有项目时会直接恢复工作区，优先打开上次选中的项目。
2. 需要并行开发同一仓库的不同特性时，先通过 `git worktree add` 创建独立工作树，再点击侧栏 **「添加项目」** 打开该工作树目录。最近打开的目录保存在本机，可单独移除记录。
3. 点击 **「新建任务」**，选择仓库与工具（Codex / Claude Code / Antigravity）并提交目标；在 **「待处理」** 集中审批工具命令或文件写入请求；也可在桌面端点击 **「恢复历史」** 接管本目录下已停止在其他终端运行的旧会话。

## 远程连接与自动重连

Mac 默认关闭远程访问。要用手机操作本机，进入 **「手机配对」**，选择下方一种方式生成配对码。配对设备可以操作当前和以后添加的项目，请只授权自己的设备。

要从本机访问另一台电脑，先在另一台电脑的 **「手机配对」** 中开启共享，再在本机点击 **「连接其他电脑」**，扫码或粘贴对方生成的一次性配对内容。进入远程工作区后可点击 **「远程电脑 → 返回本机」**。本机任务会在切换期间继续运行。

| 连接模式 | 适用场景 | 配置方式 | 重连与有效期 |
| :--- | :--- | :--- | :--- |
| **持久外网连接** | 手机使用 4G/5G 蜂窝网或异地 Wi-Fi（免域名、免账号、免端口转发） | 在 Mac 点击 **「开启外网连接」**，用手机扫描一次性二维码 | 桌面退出、网络切换或 **Mac 重启后后台自动恢复同一通道**，手机自动重连无需重扫（最长 1 年） |
| **私有组网连接** | Mac 与手机接入同一受信任 Tailscale 网络 | 在 Mac「手机配对」选择标有 `组网 · 100.x.y.z` 的地址开启共享 | 组网地址与配对有效期内自动重连（最长 1 年） |
| **局域网直连** | Mac 与手机处于同一 Wi-Fi / 以太网网段 | 选择对应的私网 IPv4 地址点击 **「开启共享」** | 局域网 IP 未变更且配对有效时自动重连（最长 1 年） |

- **首次配对**：手机安装 MyAgents 客户端，扫描电脑上的配对二维码（或粘贴完整一次性配对码，3 分钟内单次有效）。
- **无感重连**：配对成功后凭据保存在手机系统安全存储（Keychain / Keystore）。此后手机冷启动会自动连接已配对电脑；若遇到电脑正在重启，手机会自动进入等待状态并在电脑上线后自动进入工作区。
- **权限撤销**：若手机遗失或不再需要远程控制，请立即在 Mac「手机配对」页点击 **「关闭共享并撤销连接」**——该操作会立即断开连接并销毁 `device.json` 与外网隧道密钥。手机端的「忘记这台电脑」仅清除手机本地保存的凭据。

## 手机原生推送

MyAgents **完全不依赖 `ntfy`、`Bark` 或厂商推送云**，所有通知均由手机端 MyAgents 通过与 Mac 的端到端加密通道直接拉取并调用操作系统原生通知中心展示：

1. 在手机端打开 **「更多 → 通知中心」**，点击 **「开启系统通知」** 并授予系统通知权限。
2. 支持按需独立开关 **「等待批准」**、**「任务完成」** 与 **「任务失败」** 三类提醒，并可点击 **「发送测试」** 即时验证通知栏展示效果。
3. **后台运行机制**：
   - **Android**：默认开启 **「后台实时常驻」**（基于 `DataSyncService` 前台服务），熄屏或切到后台时保持加密长轮询，秒级弹出通知；同时注册系统 `JobScheduler` 定时刷新（支持手机重启后保留调度），即使应用被划掉也能定期在后台拉取新事件。
   - **iOS**：连接期间实时弹出系统通知并同步待处理桌面角标；退至后台后通过 `BGTaskScheduler` 系统后台刷新结合锁屏可读安全凭据（`AfterFirstUnlockThisDeviceOnly`）加密检查新提醒。
4. **防刷屏与点击直达**：前台流与后台刷新共享持久化已读游标，首次启用不刷屏历史记录，离线期间的新事件会在后台刷新或重连时自动补发；点击系统通知即可自动重连并跳转到对应的项目与对话。

## 管理后台与运维

| 日常操作 | 系统行为 |
| :--- | :--- |
| 关闭窗口、退出 `MyAgents.app` 或断开工作区 | 后台已提交的任务与手机外网/局域网共享继续运行；客户端本地未发送的输入草稿会清空 |
| 在「全部项目」点击 `×` 关闭闲置项目 | 停止后台托管与手机共享该项目；磁盘代码、审查记录与 CLI 原始会话历史均完整保留（运行中项目禁止关闭） |
| 电脑休眠唤醒、切换 Wi-Fi、重启 macOS 并登录 | LaunchAgent 自动拉起 `myagentsd`，恢复项目列表与外网/私网配对监听，手机免扫码自动重连；中断的旧会话可在桌面「恢复历史」继续 |

**状态诊断命令：**

```sh
launchctl print "gui/$(id -u)/dev.wfu.myagents"
curl --unix-socket "$HOME/Library/Application Support/MyAgents/myagentsd.sock" \
  -H 'Content-Type: application/json' -d '{}' http://localhost/health
```

**平滑升级或停止后台服务：**

```sh
# 确认当前任务已结束后，停止后台并移除登录自启（保留 ~/Library/Application Support/MyAgents/ 用户数据）
./scripts/stop-macos.command

# 升级代码后重新安装并启动后台
./scripts/install-macos.command
```


## 从源码构建

项目基于 Go 与 **NSGo v0.7.0** 构建。打包移动端另需本机配置 Xcode（iOS），或 Android SDK、NDK 与 JDK（Android）。

```sh
# 1. 安装 Claude Agent SDK 桥接依赖
(cd internal/agent/claude/bridge && npm ci --omit=optional --ignore-scripts --registry=https://registry.npmjs.org/)

# 2. 重新生成全平台图标资源（修改 assets/logo.svg 后可选执行，需 rsvg-convert 与 iconutil）
sh scripts/icons.sh

# 3. 静态检查与竞态测试
go vet ./...
go test -race -count=1 ./...

# 4. 打包 macOS、iOS 模拟器与 Android ARM64 安装包
tools_dir="$(mktemp -d)"
GOBIN="$tools_dir" go install github.com/nsgo-dev/nsgo/cmd/nsgo@v0.7.0
"$tools_dir/nsgo" build -target macos_arm64,ios_simulator,android_arm64 -channel none -installers=false -open=false -output dist
```

> [!TIP]
> **隔离目录本地调试**：可在终端 A 运行 `go run ./cmd/myagentsd -state /绝对路径/私有测试目录 -bridge "$PWD/internal/agent/claude/bridge/claude.mjs"`（测试目录权限须为 `0700`），在终端 B 运行 `MYAGENTS_STATE_DIR=/绝对路径/私有测试目录 go run .`，即可在不影响正式后台服务的前提下调试前后端。切勿让两个服务实例同时操作同一个 Git 工作树。

## 发布新版本

推送形如 `v0.7.1` 的稳定版本标签后，[Release 工作流](.github/workflows/release.yml) 会运行测试、构建四个安装包、签名 Android APK、生成 SHA-256 校验文件，最后发布 GitHub Release。手动选择分支运行时只验证构建，不会发布。发布包以标签为版本号，构建号按 `主版本 × 1000000 + 次版本 × 1000 + 补丁版本` 计算。

```sh
# 以已推送到 main 的下一版为例
git tag -a v0.7.2 -m "MyAgents v0.7.2"
git push origin v0.7.2
```

Android 发布使用 Actions Secrets 中的 `MYAGENTS_ANDROID_KEYSTORE_B64`（PKCS#12 文件的 Base64，别名 `myagents`）和 `MYAGENTS_ANDROID_PASSWORD`。请备份原始签名密钥，避免升级时更换证书。工作流会核对签名指纹。macOS 使用临时签名，未公证。iOS 真机包不含开发者证书和描述文件。

## 安全模型与使用边界

> [!IMPORTANT]
> **请仅打开受信任的仓库，并仅配对本人手机。**
> 已配对的手机拥有所有已打开及后续添加项目的完整可见性与操作权限（包括发起新任务、查看代码差异及批准命令/文件写入）。各智能体直接继承你在 Mac 上登录的 CLI 账户与权限（可能产生 API 调用费用；若配置了第三方模型网关，提示词与代码上下文将发往对应服务）。

- **最小暴露面与本机隔离**：后台数据目录 `~/Library/Application Support/MyAgents/` 强制校验 `0700` 权限，配对文件 `device.json` 与 Unix Socket 均为 `0600`。增删项目、枚举历史与开关共享仅限本机 Unix Socket 调用，远程接口严格限制为 `/pair`、`/v1/watch` 与 `/v1/do`。
- **零信任中继与嵌套 TLS 1.3**：外网模式下系统 SSH 客户端以 `-F /dev/null`、`IdentitiesOnly=yes`、`IdentityAgent=none` 隔离运行，绝不触碰用户个人 `~/.ssh` 配置或密钥代理；中继主机公钥固定记录在私有 `known_hosts` 中。手机在 WSS 二进制流内部建立独立的 **TLS 1.3** 连接并严格校验证书指纹，外层公共中继仅能观察连接时间与密文流量，无法解密或篡改任何 Bearer 令牌、指令与代码内容。
- **审查与停止边界**：停止任务通过对应协议向工具发出中断信号，**不会自动回滚已写入磁盘的文件**。每个项目最多预览 64 个变更文件（总计 768 KiB，单文件上限 192 KiB 或 1800 行），自动跳过二进制、特殊文件及常见敏感文件名，但模型输出与普通源码中仍可能包含敏感内容，请在安全网络与受控设备上使用。
