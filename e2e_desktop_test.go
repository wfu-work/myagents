//go:build !android && !ios

package main

import (
	"context"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"myagents/internal/agent"
	"myagents/internal/agent/antigravity"
	"myagents/internal/agent/claude"
	"myagents/internal/agent/codex"
	"myagents/internal/remote"
	"myagents/internal/ui"
	"myagents/internal/workspace"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestTitleBarNotice(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses simulated window controls")
	}
	t.Setenv("MYAGENTS_STATE_DIR", t.TempDir())
	bar := core.Edges{Top: titleBarHeight, Left: 86, Right: 100}
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, TitleBar: bar}
	a := nsgotest.Start(t, ui.Root, nsgotest.Size(540, 800), nsgotest.Environment(env))
	a.WaitFor("id:retryLocal", 5*time.Second)
	message := a.Find("text:无法连接 MyAgents 后台，请先运行安装服务脚本")
	closeButton := a.Find("id:dismiss").Bounds()
	if message.Bounds().Origin.X < bar.Left || closeButton.Origin.X+closeButton.Size.Width > 540-bar.Right {
		t.Fatalf("notice overlaps window controls: %v, %v", message.Bounds(), closeButton)
	}
	a.Press("id:dismiss")
	if a.Exists("id:dismiss") || a.Find("id:retryLocal").Bounds().Origin.Y < bar.Top {
		t.Fatal("dismissing notice did not restore the title area")
	}
}

func sampleDir(t *testing.T) string {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	root = filepath.Join(root, "release-notes")
	if err := exec.Command("git", "init", "-q", root).Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte("MyAgents release checklist\nVerify connected device and review status.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}
func TestLocalProject(t *testing.T) {
	if os.Getenv("MYAGENTS_UI_LIVE") != "1" {
		t.Skip("starts the real Codex CLI")
	}
	if os.Getenv("MYAGENTS_STATE_DIR") == "" {
		t.Fatal("需要指定独立的测试服务目录")
	}
	// The native test host starts without main's window options.
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTitleBar(core.TitleBarHidden, titleBarHeight)
		return ui.Root(cx)
	}, nsgotest.Size(1340, 840))
	root := sampleDir(t)
	a.WaitFor("id:pickProject", 10*time.Second)
	if a.Exists("id:invite") || a.Exists("id:relay") {
		t.Fatal("pairing form on local home")
	}
	a.Screenshot("desktop-home")
	a.Press("id:theme")
	a.Screenshot("desktop-home-dark")
	a.Press("id:theme")
	a.Press("id:pairPhone")
	a.WaitFor("id:relay", 5*time.Second)
	a.Screenshot("desktop-pair")
	a.Press("id:pairBack")
	a.Press("id:linkComputer")
	a.WaitFor("id:invite", 5*time.Second)
	a.Screenshot("desktop-connect")
	a.Press("id:connect")
	a.WaitFor("id:dismiss", 5*time.Second)
	a.Press("id:localBack")
	a.WaitFor("id:manual", 5*time.Second)
	a.Press("id:manual")
	a.Screenshot("desktop-add")
	a.Type("id:extraPath", root)
	a.Press("id:addProject")
	a.WaitFor("id:project", 20*time.Second)
	a.WaitFor("id:brand", 5*time.Second)
	a.Screenshot("desktop-work")
	a.Press("id:collapse")
	a.WaitFor("id:expand", 5*time.Second)
	a.Press("id:theme")
	a.WaitFor("id:brand", 5*time.Second)
	a.Screenshot("desktop-compact-dark")
	a.Press("id:theme")
	a.Press("id:expand")
	a.WaitFor("id:collapse", 5*time.Second)
	a.Press("id:switchProject")
	a.Press("id:toAdd")
	second := filepath.Join(filepath.Dir(root), "design-system")
	if e := exec.Command("git", "init", "-q", second).Run(); e != nil {
		t.Fatal(e)
	}
	a.Type("id:extraPath", second)
	a.Press("id:addProject")
	a.WaitFor("id:workspace1", 15*time.Second)
	a.WaitFor("id:compose", 6*time.Second)
	a.Press("id:compose")
	a.Press("id:tool-claude")
	a.WaitFor("text:启动 Claude Code", 5*time.Second)
	a.Press("id:tool-antigravity")
	a.WaitFor("text:启动 Antigravity", 6*time.Second)
	a.Screenshot("desktop-tools")
	a.Press("id:cancel")
	a.Press("id:switchProject")
	a.WaitFor("id:enter1", 6*time.Second)
	a.Screenshot("desktop-projects")
	a.Press("id:enter0")
	a.Press("id:project")
	a.Press("id:file-sample.txt")
	a.Press("id:row-2")
	a.Type("id:comment", "请检查第一行")
	a.Screenshot("desktop-diff")
	a.Press("id:save")
	a.WaitFor("id:createHere", 8*time.Second)
	a.Screenshot("desktop-project")
	a.Press("id:alerts")
	a.WaitFor("id:nativeNotify", 5*time.Second)
	a.Screenshot("desktop-alerts")
	a.Press("id:devices")
	a.Screenshot("desktop-devices")
	a.Press("id:pairBack")
	a.WaitFor("id:workspace1", 8*time.Second)
	a.Press("id:remote")
	a.Type("id:invite", "invalid")
	a.Press("id:connect")
	a.WaitFor("id:dismiss", 5*time.Second)
	a.Press("id:localBack")
	a.WaitFor("id:workspace1", 5*time.Second)
	a.Press("id:switchProject")
	a.WaitFor("id:recent0", 5*time.Second)
}

// Defaults to loopback. The external test additionally requires MYAGENTS_PUBLIC_TEST.
func TestControllerFixture(t *testing.T) {
	path := os.Getenv("MYAGENTS_TEST_HANDOFF")
	if path == "" {
		t.Skip("opt-in fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 480*time.Second)
	defer cancel()
	js, _ := filepath.Abs("internal/agent/claude/bridge/claude.mjs")
	adapter, ok := claude.Locate(js)
	if !ok {
		t.Fatal("Claude adapter unavailable")
	}
	agy, ok := antigravity.Locate()
	if !ok {
		t.Fatal("agy unavailable")
	}
	h, e := workspace.NewHub(ctx, t.TempDir(), agent.Registry{"codex": codex.Adapter{}, "claude": adapter, "antigravity": agy})
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	if _, e = h.Add(sampleDir(t)); e != nil {
		t.Fatal(e)
	}
	other := filepath.Join(t.TempDir(), "design-system")
	if e = exec.Command("git", "init", "-q", other).Run(); e != nil {
		t.Fatal(e)
	}
	if _, e = h.Add(other); e != nil {
		t.Fatal(e)
	}
	var srv *remote.Server
	if os.Getenv("MYAGENTS_PUBLIC_TEST") == "1" {
		srv, e = remote.ListenTunnel(ctx, h, "", filepath.Join(t.TempDir(), "known hosts"))
	} else {
		srv, e = remote.Listen("127.0.0.1", h)
	}
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	code, _ := srv.Info()
	if e := os.WriteFile(path, []byte(code), 0600); e != nil {
		t.Fatal(e)
	}
	defer os.Remove(path)
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(path + ".stop"); err == nil {
				cancel()
				return
			}
			time.Sleep(time.Second)
		}
	}()
	all, e := h.Watch(ctx, 0)
	for e == nil {
		s := all.Projects[0]
		if len(s.Notes) > 0 && len(s.Files) == 1 && s.Files[0].Read {
			t.Log("phone wrote review and read state")
			if os.Getenv("MYAGENTS_DEVICE_LIVE") != "1" {
				return
			}
			if len(s.Sessions) > 0 && s.Sessions[0].Status == "completed" && len(s.Notes) >= 2 {
				t.Log("phone-initiated Antigravity turn finished")
				time.Sleep(5 * time.Second)
				return
			}
		}
		if _, e := os.Stat(path + ".stop"); e == nil {
			return
		}
		all, e = h.Watch(ctx, all.Version)
	}
	if _, err := os.Stat(path + ".stop"); err == nil {
		return
	}
	t.Fatal(e)
}

// Run with scripts/test-detach.sh. The repositories outlive the NSGo test process.
func TestParallelWindows(t *testing.T) {
	root := os.Getenv("MYAGENTS_DETACH_TEST")
	if root == "" || os.Getenv("MYAGENTS_STATE_DIR") == "" {
		t.Skip("explicit live test only")
	}
	a := nsgotest.Start(t, ui.Root, nsgotest.Size(1340, 840))
	a.WaitFor("id:manual", 10*time.Second)
	a.Press("id:manual")
	a.Type("id:extraPath", filepath.Join(root, "release-notes"))
	a.Press("id:addProject")
	a.WaitFor("id:compose", 25*time.Second)
	a.Press("id:compose")
	a.Type("id:goal", "请给发布前的移动端检查写三条简短清单。仅回复文字，禁止访问文件或使用工具。")
	a.Press("id:start")
	a.WaitFor("id:changes", 25*time.Second)
	a.Press("id:switchProject")
	a.Press("id:toAdd")
	a.Type("id:extraPath", filepath.Join(root, "design-system"))
	a.Press("id:addProject")
	a.WaitFor("id:compose", 25*time.Second)
	a.Press("id:compose")
	a.Press("id:tool-claude")
	a.Type("id:goal", "为深色主题列出三项对比度检查。仅回复简短文字，禁止访问文件或使用工具。")
	a.Press("id:start")
	a.WaitFor("id:changes", 25*time.Second)
	a.Press("id:grid")
	a.WaitFor("text:Claude Code", 12*time.Second)
	a.Screenshot("desktop-grid")
}
