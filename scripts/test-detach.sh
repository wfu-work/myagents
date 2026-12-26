#!/bin/bash
# Uses both real tools and billed user credentials only when explicitly invoked.
set -euo pipefail
nsgo="${1:?pass the NSGo executable path}"
cd "$(dirname "$0")/.."
umask 077
root="$(mktemp -d /tmp/myagents-ui.XXXXXX)"
mkdir "$root/host"
git init -q "$root/release-notes"
git init -q "$root/design-system"
go build -o "$root/myagentsd" ./cmd/myagentsd
"$root/myagentsd" -state "$root/host" -bridge "$PWD/internal/agent/claude/bridge/claude.mjs" &
pid=$!
trap 'kill "$pid" 2>/dev/null || true; wait "$pid" || true; rm -rf "$root"' EXIT
"$nsgo" test -target macos -env "MYAGENTS_STATE_DIR=$root/host" -env "MYAGENTS_DETACH_TEST=$root" -run TestParallelWindows -timeout 150s -v .
# NSGo has exited. The observer is a fresh process connecting only after the GUI is gone.
python3 -u - "$root/host/myagentsd.sock" <<'PY'
import sys,subprocess,json,time
last=[]
for n in range(380):
 b=subprocess.check_output(["curl","--silent","--show-error","--fail","-H","Content-Type: application/json","--unix-socket",sys.argv[1],"-d","{}","http://localhost/watch"])
 ps=json.loads(b)["State"]["Projects"]
 rows=[(p["Project"],s["Tool"],s["Status"]) for p in ps for s in p["Sessions"] or []]
 if rows!=last:
  print("after UI exit",rows)
  last=rows
 if any(r[2] in ("failed","offline","waiting","interrupted") for r in rows):sys.exit(1)
 if len(rows)==2 and all(r[2]=="completed" for r in rows):sys.exit(0)
 time.sleep(1)
sys.exit(1)
PY
