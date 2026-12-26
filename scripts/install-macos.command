#!/bin/bash
# Install the local user agent. Refuse to replace a live instance.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
label=dev.wfu.myagents
domain="gui/$(id -u)"
data="$HOME/Library/Application Support/MyAgents"
agents="$HOME/Library/LaunchAgents"
plist="$agents/$label.plist"
if launchctl print "$domain/$label" >/dev/null 2>&1; then
 echo '服务已在运行。升级前请先确认任务已经完成，再运行 scripts/stop-macos.command。'
 exit 0
fi
mkdir -p "$data" "$agents"
chmod 700 "$data"
stage="$(mktemp -d "$data/.runtime.XXXXXX")"
temp="$(mktemp "$agents/.myagents.XXXXXX")"
cleanup(){ rm -rf "$stage"; rm -f "$temp"; }
trap cleanup EXIT
if [[ -x runtime/myagentsd ]];then
 install -m 700 runtime/myagentsd "$stage/myagentsd"
else
 go build -trimpath -o "$stage/myagentsd" ./cmd/myagentsd
fi
bridge_src="internal/agent/claude/bridge"
mkdir "$stage/bridge"
cp "$bridge_src/claude.mjs" "$bridge_src"/package*.json "$stage/bridge/"
if [[ -f "$bridge_src/node_modules/@anthropic-ai/claude-agent-sdk/sdk.mjs" ]]; then
 ditto "$bridge_src/node_modules" "$stage/bridge/node_modules"
else
 if ! command -v npm >/dev/null;then
   echo "请先安装 Node.js 和 npm，在终端执行本脚本。"
   exit 1
 fi
 (cd "$stage/bridge" && npm ci --omit=optional --ignore-scripts --no-audit --no-fund --registry=https://registry.npmjs.org/)
fi
runtime="$data/runtime"
# Generated files only. Retain older builds until the newly staged service is ready.
if [[ -e "$runtime" ]];then
 if [[ ! -x "$runtime/myagentsd" || -L "$runtime" ]];then echo "已有的 runtime 目录无法识别";exit 1;fi
 mv "$runtime" "$stage-backup"
fi
mv "$stage" "$runtime"
printf '{}\n' > "$temp"
plutil -convert xml1 "$temp"
plutil -insert Label -string "$label" "$temp"
plutil -insert ProgramArguments -array "$temp"
plutil -insert ProgramArguments.0 -string "$runtime/myagentsd" "$temp"
plutil -insert WorkingDirectory -string "$data" "$temp"
plutil -insert RunAtLoad -bool YES "$temp"
plutil -insert KeepAlive -bool YES "$temp"
plutil -insert ThrottleInterval -integer 10 "$temp"
plutil -insert Umask -integer 63 "$temp"
plutil -insert StandardErrorPath -string "$data/service.log" "$temp"
plutil -insert EnvironmentVariables -dictionary "$temp"
plutil -insert EnvironmentVariables.PATH -string "$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" "$temp"
plutil -lint "$temp"
mv "$temp" "$plist"
launchctl bootstrap "$domain" "$plist"
for ((n=0;n<100;n++));do
 if curl --fail --silent --max-time 2 --unix-socket "$data/myagentsd.sock" -H 'Content-Type: application/json' -d '{}' http://localhost/health >/dev/null;then
 echo "MyAgents 后台已启动，可关闭此窗口。"
 if [[ -d "$stage-backup" ]];then rm -rf "$stage-backup";fi
 exit 0
 fi
 sleep 0.3
done
echo "服务没有就绪。检查 $data/service.log"
exit 1
