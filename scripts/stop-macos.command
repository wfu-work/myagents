#!/bin/bash
# Manually stop the service and remove the login item. Retain user data.
set -euo pipefail
label=dev.wfu.myagents
domain="gui/$(id -u)"
if launchctl print "$domain/$label" >/dev/null 2>&1;then
 echo '停止服务会中断运行中的任务。确认停止请键入 STOP'
 read -r reply
 [[ "$reply" = STOP ]] || exit 1
 launchctl bootout "$domain/$label"
fi
rm -f "$HOME/Library/LaunchAgents/$label.plist"
echo '后台已停止，已取消登录时启动。数据和配对记录已保留。'
