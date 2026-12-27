package ui

import (
	"context"
	"myagents/internal/protocol"
	"myagents/internal/remote"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	c "github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func phoneRoot(cx *c.Scope) c.Node { return root(cx, false) }

func TestMain(m *testing.M) { nsgotest.Main(m) }

type stubHub struct {
	mu    sync.Mutex
	state protocol.Snapshot
	ch    chan struct{}
}

func newStubHub() *stubHub {
	return &stubHub{
		ch: make(chan struct{}),
		state: protocol.Snapshot{
			Version: 1,
			Projects: []protocol.Snapshot{{
				Epoch:   "ep-1",
				Project: "myagents",
				Branch:  "main",
				Machine: "MacBook-Pro",
				Version: 1,
				Tools:   []protocol.Tool{{ID: "codex", Name: "Codex", Available: true}},
				Sessions: []protocol.Session{{
					ID:     "s-1",
					Title:  "实现外网自动重连",
					Tool:   "codex",
					Status: "running",
					Turn:   "t-1",
				}},
				Alerts: []protocol.Alert{{
					ID:      "historic-1",
					Kind:    "completed",
					Session: "s-1",
					At:      time.Now().Add(-time.Hour).Unix(),
				}},
			}},
		},
	}
}

func (h *stubHub) Watch(ctx context.Context, after uint64) (protocol.Snapshot, error) {
	for {
		h.mu.Lock()
		if h.state.Version != after {
			out := h.state
			h.mu.Unlock()
			return out, nil
		}
		wait := h.ch
		h.mu.Unlock()
		select {
		case <-ctx.Done():
			return protocol.Snapshot{}, ctx.Err()
		case <-wait:
		}
	}
}

func (h *stubHub) Do(context.Context, protocol.Command) (protocol.Result, error) {
	return protocol.Result{}, nil
}

func (h *stubHub) emitAlerts() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state.Version++
	p := &h.state.Projects[0]
	p.Version = h.state.Version
	p.Sessions[0].Status = "waiting"
	p.Sessions[0].Pending = []protocol.Request{{ID: "req-1", Kind: "command", Description: "go test ./..."}}
	now := time.Now().Unix()
	p.Alerts = append(p.Alerts,
		protocol.Alert{ID: "alert-approve-1", Kind: "approval", Session: "s-1", At: now},
		protocol.Alert{ID: "alert-done-1", Kind: "completed", Session: "s-1", At: now + 1},
	)
	close(h.ch)
	h.ch = make(chan struct{})
}

func TestNativeBackgroundRefreshPushAndDedupe(t *testing.T) {
	RegisterBackgroundPush()
	hub := newStubHub()
	srv, err := remote.Listen("127.0.0.1", hub)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	invite, _ := srv.Info()

	a := nsgotest.Start(t, phoneRoot, nsgotest.Size(390, 844), nsgotest.BackgroundRefresh())
	a.NotificationPermission = c.NotificationsGranted

	a.Type("id:invite", invite)
	a.Press("id:connect")
	a.WaitFor("id:project", 10*time.Second)

	a.Press("id:more")
	a.Press("id:alerts")
	a.WaitFor("id:nativeNotify", 5*time.Second)
	a.Press("id:nativeNotify")
	a.WaitFor("id:testNotify", 5*time.Second)

	if got := a.BackgroundRefreshInterval(); got != c.MinBackgroundRefreshInterval {
		t.Fatalf("expected background refresh interval %v, got %v", c.MinBackgroundRefreshInterval, got)
	}

	// Disconnect active foreground session to simulate app suspended/closed in background.
	a.Press("id:alertDevices")
	a.Press("id:disconnect")
	a.Press("id:confirm")
	a.WaitFor("id:reconnect", 5*time.Second)

	beforeCount := len(a.Notifications)
	hub.emitAlerts()

	if err := a.RunBackgroundRefresh(t.Context()); err != nil {
		t.Fatalf("RunBackgroundRefresh failed: %v", err)
	}
	newNotes := a.Notifications[beforeCount:]
	if len(newNotes) != 2 {
		t.Fatalf("expected 2 native background notifications (historic seeded out), got %d: %+v", len(newNotes), newNotes)
	}
	foundApproval := false
	for _, n := range newNotes {
		if n.ID == "alert-approve-1" && strings.Contains(n.Title, "myagents") && strings.Contains(n.Body, "批准") {
			foundApproval = true
		}
	}
	if !foundApproval {
		t.Fatalf("missing approval notification content: %+v", newNotes)
	}

	// Second background refresh without new events must not duplicate notifications.
	if err := a.RunBackgroundRefresh(t.Context()); err != nil {
		t.Fatalf("second RunBackgroundRefresh failed: %v", err)
	}
	if len(a.Notifications) != beforeCount+2 {
		t.Fatalf("duplicate notifications emitted on second refresh: total=%d", len(a.Notifications))
	}

	// Pressing the native OS notification while disconnected must auto-reconnect and jump straight to the session!
	a.PressNotification("alert-approve-1")
	a.WaitFor("id:allow-req-1", 10*time.Second)
}

func TestAutoReconnectWaitsAcrossServerReboot(t *testing.T) {
	hub := newStubHub()
	grant := filepath.Join(t.TempDir(), "device.json")
	srv, err := remote.ListenPersistent("127.0.0.1", hub, grant)
	if err != nil {
		t.Fatal(err)
	}
	invite, _ := srv.Info()

	a := nsgotest.Start(t, phoneRoot, nsgotest.Size(390, 844))
	a.Type("id:invite", invite)
	a.Press("id:connect")
	a.WaitFor("id:project", 10*time.Second)

	a.Press("id:more")
	a.Press("id:devices")
	a.Press("id:disconnect")
	a.Press("id:confirm")
	a.WaitFor("id:reconnect", 5*time.Second)

	// Simulate Mac currently rebooting (server completely down when phone initiates reconnect).
	srv.Close()
	a.Press("id:reconnect")
	a.WaitFor("id:cancelConnect", 5*time.Second)

	// Mac finishes rebooting 250ms later and restores device.json on the same endpoint.
	time.Sleep(250 * time.Millisecond)
	restored, err := remote.Restore(grant, hub)
	if err != nil {
		t.Fatal("Restore:", err)
	}
	defer restored.Close()

	// Phone must automatically complete connection without re-scanning QR or pressing reconnect again!
	a.WaitFor("id:project", 10*time.Second)
}

func TestNativePushEventFilters(t *testing.T) {
	RegisterBackgroundPush()
	hub := newStubHub()
	srv, err := remote.Listen("127.0.0.1", hub)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	invite, _ := srv.Info()

	a := nsgotest.Start(t, phoneRoot, nsgotest.Size(390, 844), nsgotest.BackgroundRefresh())
	a.NotificationPermission = c.NotificationsGranted

	a.Type("id:invite", invite)
	a.Press("id:connect")
	a.WaitFor("id:project", 10*time.Second)

	a.Press("id:more")
	a.Press("id:alerts")
	a.WaitFor("id:nativeNotify", 5*time.Second)
	a.Press("id:nativeNotify")
	a.WaitFor("id:notify-completed", 5*time.Second)

	// Disable "completed" notifications while keeping "approval" enabled.
	a.Press("id:notify-completed")

	a.Press("id:alertDevices")
	a.Press("id:disconnect")
	a.Press("id:confirm")
	a.WaitFor("id:reconnect", 5*time.Second)

	before := len(a.Notifications)
	hub.emitAlerts()
	if err := a.RunBackgroundRefresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := a.Notifications[before:]
	if len(got) != 1 || got[0].ID != "alert-approve-1" {
		t.Fatalf("expected only approval notification when completed toggle is off, got: %+v", got)
	}
}
