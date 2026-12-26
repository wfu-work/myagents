#!/bin/bash
# Runs one real Antigravity turn in a temporary repository via an Android emulator.
set -euo pipefail
serial="${1:?pass an Android emulator serial}"
nsgo="${2:?pass an absolute path to the NSGo CLI}"
[[ "$serial" =~ ^emulator-[0-9]+$ ]] || { echo "A test emulator is required." >&2; exit 2; }
cd "$(dirname "$0")/.."
umask 077
dir="$(mktemp -d)"
export MYAGENTS_TEST_HANDOFF="$dir/invite"
export MYAGENTS_DEVICE_LIVE=1
port=""
cleanup(){
 if [ -n "$port" ]; then adb -s "$serial" reverse --remove "tcp:$port" || true; fi
 if [ -e "$dir/invite" ]; then touch "$dir/invite.stop"; fi
 rm -f "$dir/invite" "$dir/application.log"
}
trap cleanup EXIT
go test -run TestControllerFixture -count=1 -v . >"$dir/server.log" 2>&1 &
pid=$!
for n in {1..120}; do
 if [ -s "$dir/invite" ];then break;fi
 sleep .5
done
if ! test -s "$dir/invite"; then tail -10 "$dir/server.log";exit 1;fi
if [[ "${MYAGENTS_PUBLIC_TEST:-}" != "1" ]]; then
port="$(cut -d '|' -f2 "$dir/invite" | cut -d : -f2)"
adb -s "$serial" reverse "tcp:$port" "tcp:$port"
fi
if ! "$nsgo" test -target android -device "$serial" -env "MYAGENTS_TEST_INVITE=$(cat "$dir/invite")" -env MYAGENTS_DEVICE_LIVE=1 -timeout 440s -run TestPhoneLink -v . >"$dir/application.log" 2>&1; then
 grep -E 'failed|FAIL|Error' "$dir/application.log" | grep -v myagents1 | head -5 || true
 exit 1
fi
wait "$pid"
tail -5 "$dir/server.log"
echo "Screenshots in .nsgo/test/screenshots/android"
