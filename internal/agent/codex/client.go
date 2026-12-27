// Package codex is a line-delimited stdio client for Codex App Server v2.
package codex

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
	"strconv"
	"strings"
	"sync"
	"time"
)

type Adapter struct{ Binary string }

func (a Adapter) Tool() protocol.Tool {
	_, err := exec.LookPath(binary(a.Binary))
	return protocol.Tool{ID: "codex", Name: "Codex", Available: err == nil, Resume: true, Interrupt: true, Approval: true, Steer: true}
}

type packet struct {
	ID             json.RawMessage `json:"id"`
	Method         string          `json:"method"`
	Params, Result json.RawMessage
	Error          *struct{ Message string }
}
type client struct {
	root        string
	emit        func(agent.Event)
	in          io.WriteCloser
	cancel      context.CancelFunc
	done        chan struct{}
	writeMu, mu sync.Mutex
	seq         int
	calls       map[string]chan packet
	approvals   map[string]pending
}
type pending struct {
	thread, turn string
	raw          json.RawMessage
}
type obj = map[string]any

func binary(name string) string {
	if name != "" {
		return name
	}
	if path, e := exec.LookPath("codex"); e == nil {
		return path
	}
	home, _ := os.UserHomeDir()
	for _, s := range []string{filepath.Join(home, ".local/bin/codex"), "/opt/homebrew/bin/codex", "/usr/local/bin/codex", "/Applications/Codex.app/Contents/Resources/codex"} {
		if fi, e := os.Stat(s); e == nil && fi.Mode()&0111 != 0 {
			return s
		}
	}
	return "codex"
}
func (a Adapter) Open(parent context.Context, root string, emit func(agent.Event)) (agent.Connection, error) {
	ctx, cancel := context.WithCancel(parent)
	cmd := exec.CommandContext(ctx, binary(a.Binary), "app-server", "--stdio")
	cmd.Dir = root
	cmd.Env = []string{}
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "CODEX_THREAD_ID=") || strings.HasPrefix(v, "CODEX_INTERNAL_ORIGINATOR_OVERRIDE=") || strings.HasPrefix(v, "GIT_DIR=") || strings.HasPrefix(v, "GIT_WORK_TREE=") {
			continue
		}
		if strings.HasPrefix(v, "PATH=") {
			v += ":/opt/homebrew/bin:/usr/local/bin:" + filepath.Dir(cmd.Path)
		}
		cmd.Env = append(cmd.Env, v)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("无法启动 Codex CLI，请检查安装和登录状态: %w", err)
	}
	c := &client{root: root, emit: emit, in: in, cancel: cancel, done: make(chan struct{}), calls: map[string]chan packet{}, approvals: map[string]pending{}}
	go func() {
		reader := bufio.NewScanner(out)
		reader.Buffer(make([]byte, 65536), 32<<20)
		for reader.Scan() {
			var p packet
			if json.Unmarshal(reader.Bytes(), &p) == nil {
				c.receive(p)
			}
		}
		close(c.done)
		if ctx.Err() == nil {
			emit(agent.Event{Kind: "offline", Text: "Codex 连接中断，请重新打开项目"})
		}
		cancel()
		in.Close()
		cmd.Wait()
	}()
	err = c.call(ctx, "initialize", obj{"clientInfo": obj{"name": "myagents", "title": "MyAgents", "version": "0.7.0"}}, nil)
	if err == nil {
		err = c.write(obj{"method": "initialized"})
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}
func (c *client) Close() { c.cancel(); c.in.Close() }
func (c *client) write(v any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return json.NewEncoder(c.in).Encode(v)
}
func (c *client) call(parent context.Context, method string, args, out any) error {
	ctx, cancel := context.WithTimeout(parent, 35*time.Second)
	defer cancel()
	reply := make(chan packet, 1)
	c.mu.Lock()
	c.seq++
	id := c.seq
	k := strconv.Itoa(id)
	c.calls[k] = reply
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.calls, k); c.mu.Unlock() }()
	if err := c.write(obj{"id": id, "method": method, "params": args}); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return fmt.Errorf("%s 请求未确认: %w", method, ctx.Err())
	case <-c.done:
		return errors.New("Codex 进程已退出")
	case res := <-reply:
		if res.Error != nil {
			return fmt.Errorf("%s: %s", method, res.Error.Message)
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(res.Result, out)
	}
}

type item struct {
	ID, Type, Text, Command, AggregatedOutput, Status string
	Content                                           []struct{ Type, Text string }
	Changes                                           []struct{ Path string }
}
type turn struct {
	ID, Status string
	Items      []item
	Error      *struct{ Message string }
}
type thread struct {
	ID, Name, Preview, Cwd string
	Status                 struct{ Type string }
	Turns                  []turn
}

func (t thread) model() agent.Thread {
	name := t.Name
	if name == "" {
		name = t.Preview
	}
	result := agent.Thread{ID: t.ID, Title: name, Path: t.Cwd, Status: t.Status.Type}
	for _, turn := range t.Turns {
		if turn.Status == "inProgress" {
			result.Status = "active"
		}
		for _, itm := range turn.Items {
			if kind, txt := itm.message(); txt != "" {
				result.History = append(result.History, protocol.Message{ID: itm.ID, Kind: kind, Text: txt})
			}
		}
	}
	return result
}
func (c *client) List(ctx context.Context) ([]agent.Thread, error) {
	var out struct{ Data []thread }
	err := c.call(ctx, "thread/list", obj{"cwd": c.root, "limit": 40, "archived": false, "sourceKinds": []string{"cli", "appServer", "vscode", "exec"}}, &out)
	var list []agent.Thread
	for _, t := range out.Data {
		if t.Cwd == c.root && t.ID != "" {
			list = append(list, t.model())
		}
	}
	return list, err
}
func (c *client) Resume(ctx context.Context, id string) (agent.Thread, error) {
	if id == "" {
		return agent.Thread{}, errors.New("缺少会话 ID")
	}
	var out struct{ Thread thread }
	if err := c.call(ctx, "thread/read", obj{"threadId": id, "includeTurns": true}, &out); err != nil {
		return agent.Thread{}, err
	}
	if out.Thread.Cwd != c.root || out.Thread.ID != id || out.Thread.model().Status == "active" {
		return agent.Thread{}, errors.New("会话仍在运行或项目不匹配，请先在原端检查")
	}
	return c.open(ctx, id)
}
func (c *client) Start(ctx context.Context) (agent.Thread, error) { return c.open(ctx, "") }
func (c *client) open(ctx context.Context, id string) (agent.Thread, error) {
	args := obj{"cwd": c.root, "approvalPolicy": "on-request", "approvalsReviewer": "user", "sandbox": "workspace-write"}
	method := "thread/start"
	if id != "" {
		args["threadId"] = id
		method = "thread/resume"
	}
	var out struct {
		Thread            thread
		Sandbox           struct{ Type string }
		ApprovalPolicy    string
		ApprovalsReviewer string
	}
	if err := c.call(ctx, method, args, &out); err != nil {
		return agent.Thread{}, err
	}
	t := out.Thread.model()
	if t.Path != c.root || t.ID == "" || id != "" && t.ID != id || t.Status == "active" {
		return agent.Thread{}, errors.New("Codex 返回的工作区或会话状态不匹配")
	}
	if out.Sandbox.Type != "workspaceWrite" || out.ApprovalPolicy != "on-request" || out.ApprovalsReviewer != "user" {
		return agent.Thread{}, fmt.Errorf("Codex 策略不符合项目写入和人工审批要求 (%s/%s/%s)", out.Sandbox.Type, out.ApprovalPolicy, out.ApprovalsReviewer)
	}
	return t, nil
}
func input(txt string) []obj { return []obj{{"type": "text", "text": txt, "text_elements": []any{}}} }
func (c *client) Send(ctx context.Context, id, txt string) (string, error) {
	var out struct{ Turn turn }
	err := c.call(ctx, "turn/start", obj{"threadId": id, "input": input(txt)}, &out)
	if err == nil && out.Turn.ID == "" {
		err = errors.New("未返回轮次 ID")
	}
	return out.Turn.ID, err
}
func (c *client) Steer(ctx context.Context, id, turn, txt string) error {
	return c.call(ctx, "turn/steer", obj{"threadId": id, "expectedTurnId": turn, "input": input(txt)}, nil)
}
func (c *client) Interrupt(ctx context.Context, id, turn string) error {
	return c.call(ctx, "turn/interrupt", obj{"threadId": id, "turnId": turn}, nil)
}
func (c *client) Decide(ctx context.Context, id, req string, yes bool) error {
	c.mu.Lock()
	p, ok := c.approvals[req]
	if ok && p.thread == id {
		delete(c.approvals, req)
	} else {
		ok = false
	}
	c.mu.Unlock()
	if !ok {
		return errors.New("审批已失效或会话不匹配")
	}
	decision := "decline"
	if yes {
		decision = "accept"
	}
	return c.write(obj{"id": p.raw, "result": obj{"decision": decision}})
}
