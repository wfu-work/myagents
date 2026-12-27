package main

import (
	"github.com/nsgo-dev/nsgo/nsgotest"
	"myagents/internal/ui"
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestWelcomeBrand(t *testing.T) {
	t.Setenv("MYAGENTS_STATE_DIR", t.TempDir())
	a := nsgotest.Start(t, ui.Root, nsgotest.Size(390, 844))
	a.WaitFor("id:brand", 5*time.Second)
	a.Screenshot("welcome-brand")
}

func TestPhoneLink(t *testing.T) {
	code := os.Getenv("MYAGENTS_TEST_INVITE")
	if code == "" {
		t.Skip("requires opt-in loopback fixture")
	}
	a := nsgotest.Start(t, ui.Root, nsgotest.Size(390, 844))
	a.Screenshot("connect")
	a.Type("id:invite", code)
	a.Press("id:connect")
	a.WaitFor("id:project", 70*time.Second)
	a.Screenshot("phone-work")
	a.Press("id:more")
	a.Press("id:theme")
	a.Screenshot("phone-dark")
	a.Press("id:theme")
	a.Press("id:alerts")
	a.WaitFor("id:nativeNotify", 6*time.Second)
	a.Screenshot("phone-alerts")
	a.Press("id:alertDevices")
	a.Press("id:disconnect")
	a.Press("id:confirm")
	a.WaitFor("id:reconnect", 6*time.Second)
	a.Screenshot("phone-reconnect")
	a.Press("id:reconnect")
	a.WaitFor("id:project", 70*time.Second)
	a.Press("id:switchProject")
	a.WaitFor("id:enter1", 8*time.Second)
	a.Screenshot("phone-projects")
	a.Press("id:enter1")
	a.WaitFor("id:switchProject", 6*time.Second)
	a.Press("id:switchProject")
	a.Press("id:enter0")
	a.Press("id:project")
	a.Screenshot("phone-project")
	a.Press("id:file-sample.txt")
	a.Press("id:row-2")
	a.Screenshot("phone-diff")
	a.Press("id:mark")
	a.WaitForGone("id:dismiss", 65*time.Second)
	a.Type("id:comment", "verify this line")
	a.Press("id:save")
	a.WaitFor("id:createHere", 65*time.Second)
	time.Sleep(450 * time.Millisecond)
	a.Settle()
	a.Screenshot("phone-reviewed")
	a.Press("id:work")
	a.Press("id:compose")
	a.Press("id:tool-antigravity")
	a.WaitFor("text:启动 Antigravity", 4*time.Second)
	a.Type("id:goal", "Only respond with OK. No tools or file changes.")
	a.Screenshot("phone-new")
	if os.Getenv("MYAGENTS_DEVICE_LIVE") == "1" {
		a.Press("id:start")
		a.WaitFor("id:changes", 65*time.Second)
		a.Screenshot("phone-antigravity")
		a.WaitFor("text:已完成", 195*time.Second)
		a.Screenshot("phone-done")
		a.Press("id:changes")
		a.Press("id:file-sample.txt")
		a.Type("id:comment", "check review status")
		a.Press("id:attach")
		a.WaitFor("text:check review status", 65*time.Second)
		a.Screenshot("phone-attached")
	}
}
