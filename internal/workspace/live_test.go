package workspace_test

import (
	"context"
	"myagents/internal/agent"
	"myagents/internal/agent/codex"
	"myagents/internal/protocol"
	"myagents/internal/remote"
	"myagents/internal/workspace"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func repo(t *testing.T) string {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte("before\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "sample.txt")
	git("-c", "user.name=MyAgents Test", "-c", "user.email=test@localhost", "commit", "-qm", "base")
	return root
}
func TestLiveRemote(t *testing.T) {
	if os.Getenv("MYAGENTS_LIVE") != "1" {
		t.Skip("opt-in real model call")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 320*time.Second)
	defer cancel()
	root := repo(t)
	h, e := workspace.OpenHost(ctx, root, t.TempDir(), agent.Registry{"codex": codex.Adapter{}})
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	srv, e := remote.Listen("127.0.0.1", h)
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	code, _ := srv.Info()
	c, e := remote.Connect(ctx, code)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	state, e := c.Watch(ctx, 0)
	if e != nil {
		t.Fatal(e)
	}
	run := func(cmd protocol.Command) protocol.Result {
		cmd.ID = protocol.ID()
		cmd.Epoch = state.Epoch
		r, e := c.Do(ctx, cmd)
		if e != nil || r.Error != "" {
			t.Fatalf("operation %s: %v %s", cmd.Op, e, r.Error)
		}
		return r
	}
	id := run(protocol.Command{Op: "start", Tool: "codex", Text: "Integration smoke test in a temporary repository. Change only sample.txt, replacing its single line 'before' with 'after'. No other files, network, or git actions. Reply only OK."}).Session
	t.Log("paired remote created real Codex thread")
	for {
		state, e = c.Watch(ctx, state.Version)
		if e != nil {
			t.Fatal(e)
		}
		if len(state.Sessions) == 0 {
			continue
		}
		s := state.Sessions[0]
		t.Logf("v%d status=%s messages=%d files=%d", state.Version, s.Status, len(s.Messages), len(state.Files))
		if n := len(s.Messages); n > 0 && s.Messages[n-1].Kind == "notice" {
			t.Logf("%.150s", s.Messages[n-1].Text)
		}
		if s.ID != id {
			t.Fatal("misrouted thread")
		}
		switch s.Status {
		case "waiting", "failed", "offline", "unknown":
			t.Fatal(s.Status)
		case "completed":
			if len(state.Files) == 0 {
				continue
			}
			if !strings.Contains(state.Files[0].Diff, "+after") {
				t.Fatal("missing diff")
			}
			t.Log("remote saw completed turn and real Git diff")
			file := state.Files[0]
			idx := 0
			for _, row := range protocol.Rows(file.Diff) {
				if row.Sign == "+" {
					idx = row.Index
				}
			}
			run(protocol.Command{Op: "note", Session: id, Path: file.Path, Revision: file.Revision, Line: idx, Text: "Check change"})
			run(protocol.Command{Op: "read", Path: file.Path, Revision: file.Revision, Value: true})
			local, _ := h.Watch(ctx, 0)
			if len(local.Notes) != 1 || local.Notes[0].Quote != "after" || !local.Files[0].Read {
				t.Fatal("review not shared")
			}
			t.Log("line feedback and read state synced to desktop")
			return
		}
	}
}
