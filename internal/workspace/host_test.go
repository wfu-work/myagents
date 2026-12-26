package workspace_test

import (
	"context"
	"errors"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"myagents/internal/remote"
	"myagents/internal/workspace"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type stub struct {
	root                            string
	emit                            func(agent.Event)
	starts, sends, decisions, stops atomic.Int32
}

func (s *stub) Tool() protocol.Tool {
	return protocol.Tool{ID: "codex", Name: "Codex", Available: true}
}
func (s *stub) Open(ctx context.Context, root string, emit func(agent.Event)) (agent.Connection, error) {
	s.root = root
	s.emit = emit
	return s, nil
}
func (s *stub) Start(context.Context) (agent.Thread, error) {
	s.starts.Add(1)
	return agent.Thread{ID: "t", Path: s.root}, nil
}
func (s *stub) List(context.Context) ([]agent.Thread, error) { return nil, nil }
func (s *stub) Resume(context.Context, string) (agent.Thread, error) {
	return agent.Thread{}, errors.New("unsupported")
}
func (s *stub) Send(context.Context, string, string) (string, error) {
	s.sends.Add(1)
	return "turn", nil
}
func (s *stub) Steer(context.Context, string, string, string) error { return nil }
func (s *stub) Interrupt(context.Context, string, string) error     { s.stops.Add(1); return nil }
func (s *stub) Decide(context.Context, string, string, bool) error  { s.decisions.Add(1); return nil }
func (s *stub) Close()                                              {}
func TestPrivateControl(t *testing.T) {
	ctx := context.Background()
	tool := &stub{}
	h, e := workspace.OpenHost(ctx, repo(t), "", agent.Registry{"codex": tool})
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	srv, e := remote.Listen("127.0.0.1", h)
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	invite, _ := srv.Info()
	if _, e = remote.Connect(ctx, strings.Replace(invite, "|127.", "|8.", 1)); e == nil {
		t.Fatal("public IP accepted")
	}
	parts := strings.Split(invite, "|")
	parts[2] = protocol.ID()
	if _, e = remote.Connect(ctx, strings.Join(parts, "|")); !errors.Is(e, remote.ErrDenied) {
		t.Fatal("invalid secret accepted")
	}
	client, e := remote.Connect(ctx, invite)
	if e != nil {
		t.Fatal(e)
	}
	defer client.Close()
	if _, e = remote.Connect(ctx, invite); !errors.Is(e, remote.ErrDenied) {
		t.Fatal("reused invitation")
	}
	st, e := client.Watch(ctx, 0)
	if e != nil {
		t.Fatal(e)
	}
	cmd := protocol.Command{Epoch: st.Epoch, ID: protocol.ID(), Op: "start", Tool: "codex", Text: "task"}
	for range 2 {
		r, e := client.Do(ctx, cmd)
		if e != nil || r.Error != "" || r.Session != "t" {
			t.Fatalf("start: %v %v", r, e)
		}
	}
	cmd.Text = "different"
	if r, _ := client.Do(ctx, cmd); r.Error == "" {
		t.Fatal("replay mutation allowed")
	}
	cmd.ID = protocol.ID()
	if r, _ := client.Do(ctx, cmd); r.Error == "" {
		t.Fatal("parallel writer")
	}
	if tool.starts.Load() != 1 || tool.sends.Load() != 1 {
		t.Fatal("duplicate send")
	}
	tool.emit(agent.Event{Kind: "approval", Thread: "t", Turn: "turn", Request: &protocol.Request{ID: "pending", Kind: "command", Description: "test"}})
	var wg sync.WaitGroup
	for _, endpoint := range []protocol.Controller{h, client} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = endpoint.Do(ctx, protocol.Command{ID: protocol.ID(), Epoch: st.Epoch, Op: "decide", Turn: "turn", Session: "t", Request: "pending", Value: true})
		}()
	}
	wg.Wait()
	if tool.decisions.Load() != 1 {
		t.Fatal("approval repeated")
	}
	if r, _ := client.Do(ctx, protocol.Command{ID: protocol.ID(), Epoch: st.Epoch, Op: "stop", Turn: "stale", Session: "t"}); r.Error == "" {
		t.Fatal("stale stop")
	}
	if r, _ := client.Do(ctx, protocol.Command{ID: protocol.ID(), Epoch: st.Epoch, Op: "stop", Turn: "turn", Session: "t"}); r.Error != "" {
		t.Fatal(r.Error)
	}
	tool.emit(agent.Event{Kind: "finished", Thread: "t", Turn: "turn", Status: "interrupted"})
	tool.emit(agent.Event{Kind: "assistant", Thread: "t", Turn: "turn", Text: "late"})
	state, _ := client.Watch(ctx, 0)
	if s := state.Sessions[0]; tool.stops.Load() != 1 || s.Status != "interrupted" || len(s.Pending) > 0 || len(s.Messages) != 1 {
		t.Fatal("stale event")
	}
	srv.Close()
	if _, e := client.Watch(ctx, 0); e == nil {
		t.Fatal("revoked client still connected")
	}
}
func TestVersionedReview(t *testing.T) {
	ctx := context.Background()
	root := repo(t)
	state := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("sample.txt", "after\n")
	write("sp ace.go", "hello\n")
	write(".env", "secret")
	write("bin", "a\x00b")
	if e := os.Symlink(filepath.Join(root, ".env"), filepath.Join(root, "symlink")); e != nil {
		t.Fatal(e)
	}
	open := func() *workspace.Host {
		h, e := workspace.OpenHost(ctx, root, state, nil)
		if e != nil {
			t.Fatal(e)
		}
		return h
	}
	h := open()
	s, _ := h.Watch(ctx, 0)
	var file protocol.File
	for _, f := range s.Files {
		if f.Path == "sample.txt" {
			file = f
		}
		if f.Path == ".env" || strings.Contains(f.Diff, "secret") {
			t.Fatal("sensitive data")
		}
		if (f.Path == "bin" || f.Path == "symlink") && f.Diff != "" {
			t.Fatal("binary/symlink preview")
		}
	}
	if file.Added != 1 || file.Removed != 1 {
		t.Fatal("addition and deletion counts")
	}
	var idx int
	for _, line := range protocol.Rows(file.Diff) {
		if line.Old == 1 && line.Sign == "-" {
			idx = line.Index
		}
	}
	run := func(op string) protocol.Result {
		x, e := h.Do(ctx, protocol.Command{Op: op, ID: protocol.ID(), Epoch: s.Epoch, Line: idx, Path: file.Path, Revision: file.Revision, Value: true, Text: "Check deletion"})
		if e != nil {
			t.Fatal(e)
		}
		return x
	}
	for _, op := range []string{"read", "note"} {
		if r := run(op); r.Error != "" {
			t.Fatal(r.Error)
		}
	}
	h.Close()
	h = open()
	defer h.Close()
	s, _ = h.Watch(ctx, 0)
	if len(s.Notes) != 1 || s.Notes[0].Location != "原第 1 行" || s.Notes[0].Quote != "before" {
		t.Fatal("old line not persisted")
	}
	write("sample.txt", "changed\n")
	if run("note").Error == "" {
		t.Fatal("stale review allowed")
	}
	s, _ = h.Watch(ctx, 0)
	for _, f := range s.Files {
		if f.Read {
			t.Fatal("read persisted across versions")
		}
	}
}
