package workspace_test

import (
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"myagents/internal/workspace"
	"testing"
)

func TestAlertEdges(t *testing.T) {
	var events []protocol.Alert
	listen := func(a protocol.Alert) {
		events = append(events, a)
	}
	tool := &stub{}
	h, e := workspace.OpenHost(t.Context(), repo(t), "", agent.Registry{"codex": tool}, listen)
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	state, _ := h.Watch(t.Context(), 0)
	r, e := h.Do(t.Context(), protocol.Command{ID: protocol.ID(), Epoch: state.Epoch, Op: "start", Tool: "codex", Text: "test"})
	if e != nil || r.Error != "" {
		t.Fatal("start", e, r.Error)
	}
	for range 2 {
		tool.emit(agent.Event{Kind: "approval", Thread: "t", Turn: "turn", Request: &protocol.Request{ID: "one", Kind: "command", Description: "test-only"}})
	}
	tool.emit(agent.Event{Kind: "resolved", Thread: "t", Turn: "turn", ID: "one"})
	for range 2 {
		tool.emit(agent.Event{Kind: "finished", Thread: "t", Turn: "turn", Status: "completed"})
	}
	state, _ = h.Watch(t.Context(), 0)
	if len(events) != 2 || events[0].Kind != "approval" || events[1].Kind != "completed" || len(state.Alerts) != 2 || events[0].ID == events[1].ID {
		t.Fatal("duplicate or missing alerts")
	}
}
