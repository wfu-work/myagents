// Package claude bridges the official Claude Agent SDK with a local stdio pipe.
package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Adapter struct{ Node, CLI, Script string }

func Locate(script string) (Adapter, bool) {
	if script == "" {
		exe, _ := os.Executable()
		script = filepath.Join(filepath.Dir(exe), "bridge", "claude.mjs")
	}
	home, _ := os.UserHomeDir()
	dirs := []string{filepath.Join(home, ".local/bin"), "/opt/homebrew/bin", "/usr/local/bin"}
	nodes, _ := filepath.Glob(filepath.Join(home, ".nvm/versions/node/*/bin"))
	for j := len(nodes) - 1; j >= 0; j-- {
		dirs = append(dirs, nodes[j])
	}
	find := func(name string) string {
		if found, e := exec.LookPath(name); e == nil && filepath.IsAbs(found) {
			return found
		}
		for _, d := range dirs {
			p := filepath.Join(d, name)
			if fi, e := os.Stat(p); e == nil && fi.Mode()&0111 != 0 {
				return p
			}
		}
		return ""
	}
	a := Adapter{find("node"), find("claude"), script}
	_, e := os.Stat(script)
	_, dep := os.Stat(filepath.Join(filepath.Dir(script), "node_modules/@anthropic-ai/claude-agent-sdk/sdk.mjs"))
	return a, e == nil && dep == nil && a.Node != "" && a.CLI != ""
}
func (Adapter) Tool() protocol.Tool {
	return protocol.Tool{ID: "claude", Name: "Claude Code", Available: true, Resume: true, Interrupt: true, Approval: true}
}

type response struct {
	Seq    uint64
	Result json.RawMessage
	Error  string
	Event  *agent.Event
}
type pipe struct {
	root         string
	cancel       context.CancelFunc
	in           io.WriteCloser
	done         chan struct{}
	mutex, write sync.Mutex
	seq          uint64
	pending      map[uint64]chan response
}

func (a Adapter) Open(ctx context.Context, root string, emit func(agent.Event)) (agent.Connection, error) {
	life, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(life, a.Node, a.Script, a.CLI)
	cmd.Dir = root
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "CLAUDECODE=") || strings.HasPrefix(v, "CLAUDE_CODE_ENTRYPOINT=") || strings.HasPrefix(v, "NODE_OPTIONS=") || strings.HasPrefix(v, "NODE_PATH=") {
			continue
		}
		if strings.HasPrefix(v, "PATH=") {
			v += ":" + filepath.Dir(a.Node) + ":" + filepath.Dir(a.CLI)
		}
		cmd.Env = append(cmd.Env, v)
	}
	in, e := cmd.StdinPipe()
	if e != nil {
		cancel()
		return nil, e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		cancel()
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		cancel()
		return nil, e
	}
	c := &pipe{root: root, cancel: cancel, in: in, done: make(chan struct{}), pending: map[uint64]chan response{}}
	go func() {
		scan := bufio.NewScanner(out)
		scan.Buffer(make([]byte, 65536), 16<<20)
		for scan.Scan() {
			var p response
			if json.Unmarshal(scan.Bytes(), &p) != nil {
				continue
			}
			if p.Event != nil {
				emit(*p.Event)
				continue
			}
			c.mutex.Lock()
			ch := c.pending[p.Seq]
			delete(c.pending, p.Seq)
			c.mutex.Unlock()
			if ch != nil {
				ch <- p
			}
		}
		close(c.done)
		if life.Err() == nil {
			emit(agent.Event{Kind: "offline", Text: "Claude Code 连接已关闭"})
		}
		cancel()
		in.Close()
		cmd.Wait()
	}()
	if e = c.call(ctx, "hello", nil, nil); e != nil {
		c.Close()
		return nil, e
	}
	return c, nil
}

type args = map[string]any

func (c *pipe) call(ctx context.Context, method string, params args, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if params == nil {
		params = args{}
	}
	ch := make(chan response, 1)
	c.mutex.Lock()
	c.seq++
	id := c.seq
	c.pending[id] = ch
	c.mutex.Unlock()
	defer func() { c.mutex.Lock(); delete(c.pending, id); c.mutex.Unlock() }()
	params["seq"] = id
	params["method"] = method
	c.write.Lock()
	e := json.NewEncoder(c.in).Encode(params)
	c.write.Unlock()
	if e != nil {
		return e
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return errors.New("Claude SDK 进程未连接，请检查 Node.js、SDK 和 CLI")
	case res := <-ch:
		if res.Error != "" {
			return fmt.Errorf("Claude Code: %s", res.Error)
		}
		if out != nil {
			return json.Unmarshal(res.Result, out)
		}
		return nil
	}
}
func (c *pipe) Close() { c.in.Close(); c.cancel() }
func (c *pipe) List(ctx context.Context) ([]agent.Thread, error) {
	var items []agent.Thread
	e := c.call(ctx, "list", nil, &items)
	return items, e
}
func (c *pipe) Start(ctx context.Context) (agent.Thread, error) {
	var t agent.Thread
	e := c.call(ctx, "start", nil, &t)
	return t, e
}
func (c *pipe) Resume(ctx context.Context, id string) (agent.Thread, error) {
	var t agent.Thread
	e := c.call(ctx, "resume", args{"thread": id}, &t)
	if e == nil && (t.ID != id || t.Path != c.root) {
		e = errors.New("Claude 会话项目不匹配")
	}
	return t, e
}
func (c *pipe) Send(ctx context.Context, id, text string) (string, error) {
	var turn string
	e := c.call(ctx, "send", args{"thread": id, "text": text}, &turn)
	return turn, e
}
func (c *pipe) Steer(context.Context, string, string, string) error {
	return errors.New("Claude Code 运行期间请先保存草稿，结束后再发送")
}
func (c *pipe) Interrupt(ctx context.Context, id, turn string) error {
	return c.call(ctx, "interrupt", args{"thread": id, "turn": turn}, nil)
}
func (c *pipe) Decide(ctx context.Context, id, req string, ok bool) error {
	return c.call(ctx, "decide", args{"thread": id, "request": req, "allow": ok}, nil)
}
