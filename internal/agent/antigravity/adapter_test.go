package antigravity

import (
	acp "github.com/coder/acp-go-sdk"
	"myagents/internal/agent"
	"testing"
	"time"
)

func TestPermissionIsScopedToOneCall(t *testing.T) {
	events := make(chan agent.Event, 8)
	opened, _ := (Adapter{}).Open(t.Context(), t.TempDir(), func(e agent.Event) { events <- e })
	defer opened.Close()
	c := opened.(*client)
	c.active = &running{thread: "agy:test", turn: "turn"}
	x := acp.RequestPermissionRequest{SessionId: "test", Options: []acp.PermissionOption{{Kind: "allow_always", OptionId: "always"}, {Kind: "reject_once", OptionId: "no"}}}
	if r, _ := c.RequestPermission(t.Context(), x); r.Outcome.Cancelled == nil {
		t.Fatal("persistent grant accepted")
	}
	x.Options = append(x.Options, acp.PermissionOption{Kind: "allow_once", OptionId: "once"})
	for _, ok := range []bool{true, false} {
		answer := make(chan acp.RequestPermissionResponse, 1)
		go func() { r, _ := c.RequestPermission(t.Context(), x); answer <- r }()
		var key string
		select {
		case msg := <-events:
			if msg.Kind != "approval" || msg.Thread != "agy:test" || msg.Turn != "turn" {
				t.Fatal("bad routing")
			}
			key = msg.Request.ID
		case <-time.After(time.Second):
			t.Fatal("missing approval")
		}
		if e := c.Decide(t.Context(), "agy:other", key, true); e == nil {
			t.Fatal("different session accepted")
		}
		if e := c.Decide(t.Context(), "agy:test", key, ok); e != nil {
			t.Fatal(e)
		}
		if e := c.Decide(t.Context(), "agy:test", key, !ok); e == nil {
			t.Fatal("replayed")
		}
		expected := "no"
		if ok {
			expected = "once"
		}
		select {
		case r := <-answer:
			if r.Outcome.Selected == nil || string(r.Outcome.Selected.OptionId) != expected {
				t.Fatal("wrong choice")
			}
		case <-time.After(time.Second):
			t.Fatal("missing decision")
		}
		if event := <-events; event.Kind != "resolved" || event.ID != key {
			t.Fatal("pending approval not cleared")
		}
	}
}
