package workspace_test

import (
	"context"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"myagents/internal/workspace"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Both projects deliberately reuse the same session and turn IDs.
type fakeAgent struct{}
type session struct {
	agent.Connection
	root string
	emit func(agent.Event)
}

func (fakeAgent) Tool() protocol.Tool { return protocol.Tool{ID: "codex", Available: true} }
func (fakeAgent) Open(_ context.Context, root string, emit func(agent.Event)) (agent.Connection, error) {
	return &session{root: root, emit: emit}, nil
}
func (s *session) Start(context.Context) (agent.Thread, error) {
	return agent.Thread{ID: "same", Path: s.root}, nil
}
func (s *session) Send(ctx context.Context, id, msg string) (string, error) {
	s.emit(agent.Event{Thread: id, Turn: "turn", Kind: "user", ID: "item", Text: msg})
	return "turn", nil
}
func (s *session) Interrupt(ctx context.Context, id, turn string) error {
	s.emit(agent.Event{Thread: id, Turn: turn, Kind: "finished", Status: "interrupted"})
	return nil
}
func (s *session) Close() {}
func TestIndependentProjects(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	nested := filepath.Join(a, "child")
	for _, path := range []string{a, b, nested} {
		if e := exec.Command("git", "init", "-q", path).Run(); e != nil {
			t.Fatal(e)
		}
	}
	open := func() *workspace.Hub {
		h, e := workspace.NewHub(ctx, filepath.Join(dir, "data"), agent.Registry{"codex": fakeAgent{}})
		if e != nil {
			t.Fatal(e)
		}
		return h
	}
	h := open()
	defer func() { h.Close() }()
	empty, err := h.Watch(ctx, 0)
	if err != nil || empty.Machine == "" || len(empty.Projects) != 0 || len(empty.Tools) != 3 || !empty.Tools[0].Available || empty.Tools[1].Available {
		t.Fatalf("empty workspace identity: %+v, %v", empty, err)
	}
	one, e := h.Add(a)
	if e != nil {
		t.Fatal(e)
	}
	if same, e := h.Add(a); e != nil || same != one {
		t.Fatal("duplicate")
	}
	if _, e = h.Add(nested); e == nil {
		t.Fatal("nested root")
	}
	two, e := h.Add(b)
	if e != nil || two == one {
		t.Fatal("second", e)
	}
	ch := make(chan bool, 2)
	for k, v := range map[string]string{one: "alpha", two: "beta"} {
		go func() {
			r, e := h.Do(ctx, protocol.Command{ID: "1", Epoch: k, Tool: "codex", Op: "start", Text: v})
			ch <- e == nil && r.Error == "" && r.Session == "same"
		}()
	}
	if !<-ch || !<-ch {
		t.Fatal("parallel command dispatch")
	}
	if e = h.Remove(one); e == nil {
		t.Fatal("removed active writer")
	}
	r, e := h.Do(ctx, protocol.Command{ID: "2", Epoch: two, Tool: "codex", Op: "start", Text: "extra"})
	if e != nil || r.Error == "" {
		t.Fatal("concurrent write in the same root")
	}
	if r, e = h.Do(ctx, protocol.Command{ID: "3", Epoch: one, Session: "same", Op: "stop", Turn: "turn"}); e != nil || r.Error != "" {
		t.Fatal("stop", e, r.Error)
	}
	var after uint64
	for {
		data, e := h.Watch(ctx, after)
		if e != nil {
			t.Fatal(e)
		}
		after = data.Version
		p, q := data.Projects[0], data.Projects[1]
		if len(p.Sessions) == 0 || len(q.Sessions) == 0 || p.Sessions[0].Status != "interrupted" || q.Sessions[0].Status != "running" {
			continue
		}
		if p.Sessions[0].Messages[0].Text != "alpha" || q.Sessions[0].Messages[0].Text != "beta" {
			t.Fatal("cross-project messages")
		}
		break
	}
	if e = h.Remove(one); e != nil {
		t.Fatal(e)
	}
	h.Close()
	h = open()
	s, e := h.Watch(ctx, 0)
	if e != nil || len(s.Projects) != 1 || s.Projects[0].Project != "b" || s.Projects[0].Epoch == two || len(s.Projects[0].Sessions) != 0 {
		t.Fatal("restore without replay", e)
	}
	if _, e = h.Do(ctx, protocol.Command{ID: "1", Epoch: two, Op: "refresh"}); e == nil {
		t.Fatal("stale request")
	}
}
