# MyAgents 0.7.0 验证记录

测试日期为 2026 年 12 月 25 日。测试使用 Apple Silicon Mac、Go 1.27.5、NSGo 0.7.0 和 Antigravity CLI 1.6.4。外网通道仅对隔离测试服务启用，已彻底移除对 `ntfy` 和 `Bark` 的依赖。

## 通过的检查

| 范围 | 观察结果 |
|---|---|
| 持久外网与跨重启恢复 | 纯 Go 生成隔离 OpenSSH Ed25519 密钥并通过系统 `ssh-keygen -y` 校验。真实公网 `TestExternalLive` 通过 `srv.us`、WSS 与内层 TLS 1.3 完成首次配对，彻底关闭服务端模拟电脑重启后，通过 `device.json` 恢复回环随机端口监听并重新注册同一确定性域名，客户端仅凭已保存凭据免扫码重连并完成 `Watch` 与 `Do` 指令 |
| 隧道断线自愈与守护 | 自动化测试模拟运行中 SSH 中继异常断开，后台守护协程按退避策略自动重建转发，配对凭据与内层证书保持有效；`daemon` 多次重启后均自动恢复外网配对状态，手动撤销立即清理 `device.json` 与临时密钥 |
| 电脑重启期间客户端等待重连 | 自动化 UI 测试验证服务端离线重启期间点击重连会进入可取消的自动等待状态，服务端恢复监听后客户端自动完成握手进入工作区，无需重复点击或重新扫码 |
| 手机端原生推送（零第三方依赖） | `nsgo.yaml` 启用 `background.refresh: true` 与 `android.data_sync: true`，彻底移除 `internal/notify`（ntfy / Bark）。`nsgotest.BackgroundRefresh` 验证：历史事件首次初始化不刷屏、离线期间新增的待批准与完成事件在后台定时刷新时触发系统原生通知、重复刷新不重复推送、事件分类开关独立生效、点按系统通知自动重连并直达对应审批会话 |
| 跨平台构建与本机服务升级 | `go vet ./...` 与 `go test -race -count=1 ./...` 全部通过。`nsgo build` 成功打包 `macos_arm64`（15.2 MB）、`android_arm64`（6.4 MB APK）与 `ios_simulator`（14.1 MB）。本机空闲 LaunchAgent `dev.wfu.myagents` 已升级至 0.7.0 并通过 `/health` 校验 |

## 限制与说明

- 外网免账号通道依赖公共 `srv.us` SSH/WSS 中继的可用性与出站 SSH 连通性；内层数据始终由首次扫码固定的 TLS 1.3 证书端到端保护，中继无法解密或伪造服务器身份。
- 原生通知直接复用手机与 Mac 的加密连接，无需任何外部推送服务器或厂商云证书：Android 支持 `DataSyncService` 前台常驻实时接收与 `JobScheduler` 后台定时拉取（跨手机重启保留调度）；iOS 在连接期间实时提醒，退至后台后由系统 `BGTaskScheduler` 按系统调度策略拉取（不连接苹果 APNs 云服务器）。

## 复验命令

```sh
go vet ./...
go test -race -count=1 ./...
```

下列是独立的可选实网/实机工具测试：

```sh
MYAGENTS_TUNNEL_TEST=1 go test -race -count=1 -timeout 180s -v -run TestExternalLive ./internal/remote
MYAGENTS_AGY_LIVE=1 go test -race -count=1 -timeout 14m -v -run TestAntigravityLive ./internal/daemon
```
