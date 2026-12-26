package codex

import (
	"context"
	"myagents/internal/agent"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in: sends one model request to the locally authenticated Codex account.
func TestRealCodex(t *testing.T) {
	if os.Getenv("MYAGENTS_LIVE") != "1" {
		t.Skip("requires explicit live account opt-in")
	}
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	file := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(file, []byte("before\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "sample.txt")
	ctx, cancel := context.WithTimeout(context.Background(), 320*time.Second)
	defer cancel()
	events := make(chan agent.Event, 512)
	connect := func() agent.Connection {
		c, err := (Adapter{}).Open(ctx, dir, func(e agent.Event) {
			select {
			case events <- e:
			case <-ctx.Done():
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := connect()
	defer c.Close()
	thread, err := c.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("real thread started with manual approval policy")
	turn, err := c.Send(ctx, thread.ID, "Integration smoke test in a temporary repository. Change only sample.txt, replacing its single line 'before' with 'after'. No other files, network, or git actions. Reply only OK.")
	if err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case <-ctx.Done():
			t.Fatal("timeout")
		case ev := <-events:
			if ev.Thread != thread.ID {
				continue
			}
			if ev.Request != nil {
				_ = c.Decide(ctx, thread.ID, ev.Request.ID, false)
				t.Fatal("unexpected escalation; declined")
			}
			if ev.Kind == "assistant" && ev.Delta {
				t.Log("assistant delta received")
			}
			if ev.Kind == "finished" && ev.Turn == turn {
				if ev.Status != "completed" {
					t.Fatalf("status=%s: %.180s", ev.Status, ev.Text)
				}
				body, _ := os.ReadFile(file)
				if strings.TrimSpace(string(body)) != "after" {
					t.Fatal("file unchanged")
				}
				c.Close()
				time.Sleep(time.Second)
				next := connect()
				defer next.Close()
				threads, e := next.List(ctx)
				if e != nil {
					t.Fatal(e)
				}
				found := false
				for _, x := range threads {
					if x.ID == thread.ID {
						found = true
					}
				}
				if !found {
					t.Fatal("thread not listed")
				}
				got, e := next.Resume(ctx, thread.ID)
				if e != nil {
					t.Fatal(e)
				}
				if len(got.History) < 2 {
					t.Fatal("no conversation in resumed thread")
				}
				t.Log("verified workspace write, listing, resume and history")
				return
			}
		}
	}
}
