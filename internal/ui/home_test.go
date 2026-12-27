//go:build !android && !ios

package ui

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"myagents/internal/protocol"
	"myagents/internal/remote"

	c "github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Use the real desktop client against a private socket. No developer projects
// or installed coding agents are involved in these lifecycle tests.
func localFixture(t *testing.T, state protocol.Snapshot, shared bool) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ma-home-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("MYAGENTS_STATE_DIR", dir)
	listener, err := net.Listen("unix", filepath.Join(dir, "myagentsd.sock"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/watch", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Version uint64 }
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "invalid", 400)
			return
		}
		if req.Version != 0 {
			<-r.Context().Done()
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"State": state})
	})
	mux.HandleFunc("/share", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"Share": protocol.ShareInfo{Enabled: shared, Paired: shared}})
	})
	server := &http.Server{Handler: mux}
	t.Cleanup(func() { _ = server.Close() })
	go server.Serve(listener)
}

func TestLocalFirstWithPairedDevice(t *testing.T) {
	localFixture(t, protocol.Snapshot{Version: 1, Machine: "Desk Mac", Tools: []protocol.Tool{{ID: "codex", Available: true}}}, true)
	a := nsgotest.Start(t, Root, nsgotest.Size(1000, 730))
	a.WaitFor("id:pickProject", 3*time.Second)
	a.Find("text:Desk Mac")
	a.Find("text:Codex")
	a.Press("id:pairPhone")
	a.WaitFor("id:revoke", 3*time.Second)
	a.Press("id:pairBack")
	a.PickDirectories = func(nsgotest.DirectoryPick) []c.Directory { return []c.Directory{{Path: "/sample/demo"}} }
	a.Press("id:pickProject")
	a.WaitFor("id:addProject", 3*time.Second)
	if got := a.Find("id:extraPath").Text; got != "/sample/demo" {
		t.Fatalf("selected folder = %q", got)
	}
	a.Find("text:已开启共享，配对设备也能查看和操作这个项目。")
}

func TestDesktopReturnFromRemote(t *testing.T) {
	localFixture(t, protocol.Snapshot{Version: 1, Projects: []protocol.Snapshot{
		{Version: 1, Epoch: "first", Project: "first-project", Branch: "first-branch"},
		{Version: 1, Epoch: "second", Project: "second-project", Branch: "second-branch"},
	}}, false)
	srv, err := remote.Listen("127.0.0.1", newStubHub())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	invite, _ := srv.Info()
	a := nsgotest.Start(t, Root, nsgotest.Size(1340, 840), nsgotest.Storage(map[string]string{lastProjectKey: "second"}))
	a.WaitFor("text:second-branch", 5*time.Second)
	a.Type("id:quickGoal", "Local draft")
	a.Press("id:remote")
	a.Type("id:invite", invite)
	a.Press("id:connect")
	a.WaitFor("text:远程电脑", 5*time.Second)
	if a.Exists("id:remote") || a.Exists("id:add") {
		t.Fatal("local controls present while remote")
	}
	a.Press("id:devices")
	a.Press("id:disconnect")
	a.Press("id:confirm")
	a.WaitFor("text:second-branch", 5*time.Second)
	if got := a.Find("id:quickGoal").Text; got != "Local draft" {
		t.Fatalf("restored draft = %q", got)
	}
}
