// Package antigravity uses the public agy ACP stdio endpoint.
// Only the local CLI executes tools. No client fs, shell or persistent grants.
package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	acp "github.com/coder/acp-go-sdk"
	"io"
	"log/slog"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const prefix = "agy:"

type Adapter struct{ Binary string }

func Locate() (Adapter, bool) {
	home, _ := os.UserHomeDir()
	p, _ := exec.LookPath("agy")
	for _, path := range []string{p, filepath.Join(home, ".local/bin/agy"), "/opt/homebrew/bin/agy", "/usr/local/bin/agy"} {
		if fi, e := os.Stat(path); filepath.IsAbs(path) && e == nil && fi.Mode().IsRegular() && fi.Mode()&0111 != 0 {
			return Adapter{path}, true
		}
	}
	return Adapter{}, false
}
func (Adapter) Tool() protocol.Tool {
	return protocol.Tool{ID: "antigravity", Name: "Antigravity", Available: true, Resume: true, Interrupt: true, Approval: true}
}

type running struct {
	thread, turn string
	stopping     bool
}
type request struct {
	run      *running
	decision chan bool
}
type client struct {
	root, exe string
	life      context.Context
	cancel    context.CancelFunc
	emit      func(agent.Event)
	startup   sync.Mutex
	rpc       *acp.ClientSideConnection
	mu        sync.Mutex
	loaded    map[string]bool
	replay    map[string]*agent.Thread
	active    *running
	questions map[string]request
}

func (a Adapter) Open(parent context.Context, root string, emit func(agent.Event)) (agent.Connection, error) {
	life, cancel := context.WithCancel(parent)
	return &client{root: root, exe: a.Binary, life: life, cancel: cancel, emit: emit, loaded: map[string]bool{}, replay: map[string]*agent.Thread{}, questions: map[string]request{}}, nil
}
func (c *client) Close() { c.cancel() }
func (c *client) connect(ctx context.Context) (*acp.ClientSideConnection, error) {
	c.startup.Lock()
	defer c.startup.Unlock()
	if c.life.Err() != nil {
		return nil, errors.New("Antigravity 已离线，请重新打开项目")
	}
	if c.rpc != nil {
		return c.rpc, nil
	}
	life, stop := context.WithCancel(c.life)
	cmd := exec.CommandContext(life, c.exe, "acp", "--stdio", "--disable-telemetry", "--include-default-customizations=false")
	cmd.Dir = c.root
	in, e := cmd.StdinPipe()
	if e != nil {
		stop()
		return nil, e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		stop()
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		stop()
		return nil, e
	}
	rpc := acp.NewClientSideConnection(c, in, out)
	rpc.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	go func() {
		<-rpc.Done()
		in.Close()
		unexpected := life.Err() == nil
		stop()
		cmd.Wait()
		if unexpected {
			c.startup.Lock()
			current := c.rpc == rpc
			c.startup.Unlock()
			if current && c.life.Err() == nil {
				c.cancel()
				c.emit(agent.Event{Kind: "offline", Text: "Antigravity 连接中断，请重新打开项目"})
			}
		}
	}()
	timeout, done := context.WithTimeout(ctx, 24*time.Second)
	defer done()
	init, e := rpc.Initialize(timeout, acp.InitializeRequest{ProtocolVersion: 1, ClientInfo: &acp.Implementation{Name: "MyAgents", Version: "0.7.0"}})
	if e != nil || init.ProtocolVersion != 1 {
		stop()
		return nil, errors.New("Antigravity 初始化失败，请检查 agy 版本和登录状态")
	}
	c.rpc = rpc
	return rpc, nil
}
func (c *client) List(ctx context.Context) ([]agent.Thread, error) {
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	rpc, e := c.connect(ctx)
	if e != nil {
		return nil, e
	}
	var cursor *string
	var list []agent.Thread
	for page := 0; page < 5 && len(list) < 80; page++ {
		res, e := rpc.ListSessions(ctx, acp.ListSessionsRequest{Cwd: &c.root, Cursor: cursor})
		if e != nil {
			return nil, e
		}
		for _, s := range res.Sessions {
			if s.SessionId == "" || !filepath.IsAbs(s.Cwd) || len(s.AdditionalDirectories) > 0 {
				continue
			}
			path, e := filepath.EvalSymlinks(s.Cwd)
			if e != nil || path != c.root {
				continue
			}
			title := "Antigravity"
			if s.Title != nil {
				title = *s.Title
			}
			list = append(list, agent.Thread{ID: prefix + string(s.SessionId), Path: path, Tool: "antigravity", Title: title})
			if len(list) >= 80 {
				break
			}
		}
		if res.NextCursor == nil || *res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	return list, nil
}
func (c *client) Start(ctx context.Context) (agent.Thread, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	rpc, e := c.connect(ctx)
	if e != nil {
		return agent.Thread{}, e
	}
	v, e := rpc.NewSession(ctx, acp.NewSessionRequest{Cwd: c.root, McpServers: []acp.McpServer{}})
	if e != nil || v.SessionId == "" {
		return agent.Thread{}, errors.New("无法创建 Antigravity 会话，请在终端确认 agy login 已登录")
	}
	t := agent.Thread{ID: prefix + string(v.SessionId), Path: c.root, Tool: "antigravity"}
	c.mu.Lock()
	c.loaded[t.ID] = true
	c.mu.Unlock()
	return t, nil
}
func sid(id string) acp.SessionId { return acp.SessionId(strings.TrimPrefix(id, prefix)) }
func (c *client) Resume(ctx context.Context, id string) (agent.Thread, error) {
	list, e := c.List(ctx)
	if e != nil {
		return agent.Thread{}, e
	}
	for _, t := range list {
		if t.ID != id {
			continue
		}
		c.mu.Lock()
		c.replay[id] = &t
		c.mu.Unlock()
		ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
		_, e = c.rpc.LoadSession(ctx, acp.LoadSessionRequest{Cwd: c.root, SessionId: sid(id), McpServers: []acp.McpServer{}})
		cancel()
		c.mu.Lock()
		delete(c.replay, id)
		if e == nil {
			c.loaded[id] = true
		}
		c.mu.Unlock()
		if e != nil {
			return agent.Thread{}, errors.New("无法加载此 Antigravity 会话")
		}
		return t, nil
	}
	return agent.Thread{}, errors.New("Antigravity 历史与当前工作树不匹配")
}
func (c *client) Send(ctx context.Context, id, body string) (string, error) {
	c.mu.Lock()
	if c.active != nil || !c.loaded[id] || ctx.Err() != nil || c.life.Err() != nil {
		c.mu.Unlock()
		return "", errors.New("Antigravity 会话不可用或有任务正在执行")
	}
	r := &running{thread: id, turn: protocol.ID()}
	c.active = r
	c.mu.Unlock()
	go func() {
		emit := func(e agent.Event) { e.Thread = id; e.Turn = r.turn; c.emit(e) }
		emit(agent.Event{Kind: "started"})
		emit(agent.Event{Kind: "user", ID: protocol.ID(), Text: body})
		res, e := c.rpc.Prompt(c.life, acp.PromptRequest{SessionId: sid(id), Prompt: []acp.ContentBlock{acp.TextBlock(body)}})
		c.mu.Lock()
		for key, p := range c.questions {
			if p.run == r {
				delete(c.questions, key)
				p.decision <- false
			}
		}
		c.active = nil
		c.mu.Unlock()
		state, problem := "completed", ""
		switch {
		case e != nil:
			state = "failed"
			problem = "Antigravity 请求失败，请核对登录、额度和网络。"
		case res.StopReason == "cancelled":
			state = "interrupted"
		case res.StopReason != "end_turn":
			state = "failed"
			problem = "Antigravity 提前结束 · " + string(res.StopReason)
		}
		emit(agent.Event{Kind: "finished", Status: state, Text: problem})
	}()
	return r.turn, nil
}
func (c *client) Steer(context.Context, string, string, string) error {
	return errors.New("请在本轮结束后发送草稿")
}
func (c *client) Interrupt(ctx context.Context, id, turn string) error {
	c.mu.Lock()
	r := c.active
	if r == nil || r.thread != id || r.turn != turn {
		c.mu.Unlock()
		return errors.New("轮次已结束")
	}
	r.stopping = true
	for key, q := range c.questions {
		if q.run == r {
			delete(c.questions, key)
			q.decision <- false
		}
	}
	c.mu.Unlock()
	err := c.rpc.Cancel(ctx, acp.CancelNotification{SessionId: sid(id)})
	if err != nil {
		c.mu.Lock()
		r.stopping = false
		c.mu.Unlock()
	}
	return err
}
func (c *client) Decide(ctx context.Context, id, key string, ok bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, found := c.questions[key]
	if !found || p.run != c.active || p.run.thread != id || p.run.stopping || ctx.Err() != nil {
		return errors.New("请求已过期")
	}
	delete(c.questions, key)
	p.decision <- ok
	return nil
}
func denied() acp.RequestPermissionResponse {
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Cancelled: &acp.RequestPermissionOutcomeCancelled{}}}
}
func (c *client) RequestPermission(ctx context.Context, x acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	var allow, reject acp.PermissionOptionId
	for _, o := range x.Options {
		switch o.Kind {
		case "allow_once":
			allow = o.OptionId
		case "reject_once":
			reject = o.OptionId
		}
	}
	raw, e := json.MarshalIndent(x.ToolCall, "", "  ")
	if e != nil || len(raw) > 24000 || allow == "" {
		return denied(), nil
	}
	c.mu.Lock()
	r := c.active
	if r == nil || r.thread != prefix+string(x.SessionId) || r.stopping {
		c.mu.Unlock()
		return denied(), nil
	}
	key := protocol.ID()
	q := request{r, make(chan bool, 1)}
	c.questions[key] = q
	c.mu.Unlock()
	c.emit(agent.Event{Kind: "approval", Thread: r.thread, Turn: r.turn, Request: &protocol.Request{ID: key, Kind: "tool", Description: "Antigravity\n" + string(raw)}})
	chosen := reject
	select {
	case <-ctx.Done():
		chosen = ""
	case <-c.life.Done():
		chosen = ""
	case ok := <-q.decision:
		if ok {
			chosen = allow
		}
	}
	c.mu.Lock()
	delete(c.questions, key)
	c.mu.Unlock()
	c.emit(agent.Event{Kind: "resolved", Thread: r.thread, Turn: r.turn, ID: key})
	if chosen == "" {
		return denied(), nil
	}
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Selected: &acp.RequestPermissionOutcomeSelected{OptionId: chosen}}}, nil
}
func (c *client) SessionUpdate(_ context.Context, n acp.SessionNotification) error {
	id := prefix + string(n.SessionId)
	u := n.Update
	m := protocol.Message{}
	var message *string
	switch {
	case u.AgentMessageChunk != nil && u.AgentMessageChunk.Content.Text != nil:
		m.Kind = "assistant"
		m.Text = u.AgentMessageChunk.Content.Text.Text
		message = u.AgentMessageChunk.MessageId
	case u.UserMessageChunk != nil && u.UserMessageChunk.Content.Text != nil:
		m.Kind = "user"
		m.Text = u.UserMessageChunk.Content.Text.Text
		message = u.UserMessageChunk.MessageId
	case u.ToolCall != nil:
		tool := u.ToolCall
		m.Kind = "command"
		m.Text = tool.Title
		m.ID = "tool:" + string(tool.ToolCallId)
		switch tool.Kind {
		case "edit", "delete", "move":
			m.Kind = "file"
		}
	case u.ToolCallUpdate != nil:
		change := u.ToolCallUpdate
		m.Kind = "command"
		m.ID = "result:" + string(change.ToolCallId)
		if change.Status != nil {
			m.Text = string(*change.Status)
		}
		for _, part := range change.Content {
			if part.Content != nil && part.Content.Content.Text != nil {
				m.Text += "\n" + part.Content.Content.Text.Text
			}
		}
	default:
		return nil
	}
	if m.Text == "" {
		return nil
	}
	if message != nil {
		m.ID = m.Kind + ":" + *message
	}
	c.mu.Lock()
	if t := c.replay[id]; t != nil {
		if m.ID == "" {
			m.ID = protocol.ID()
		}
		j := len(t.History) - 1
		if j >= 0 && t.History[j].ID == m.ID && len(t.History[j].Text) < 24000 {
			t.History[j].Text += m.Text
		} else {
			if len(m.Text) > 24000 {
				m.Text = m.Text[:24000]
			}
			t.History = append(t.History, m)
			if len(t.History) > 120 {
				t.History = t.History[1:]
			}
		}
		c.mu.Unlock()
		return nil
	}
	r := c.active
	c.mu.Unlock()
	if r == nil || r.thread != id || m.Kind == "user" {
		return nil
	}
	if m.ID == "" {
		m.ID = fmt.Sprintf("%s:%s", r.turn, m.Kind)
	}
	c.emit(agent.Event{Thread: id, Turn: r.turn, Kind: m.Kind, ID: m.ID, Text: m.Text, Delta: m.Kind == "assistant"})
	return nil
}

var unsupported = errors.New("MyAgents 未向 ACP 提供此能力")

func (*client) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, unsupported
}
func (*client) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, unsupported
}
func (*client) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, unsupported
}
func (*client) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, unsupported
}
func (*client) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, unsupported
}
func (*client) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, unsupported
}
func (*client) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, unsupported
}
