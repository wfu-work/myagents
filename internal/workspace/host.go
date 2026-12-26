// Package workspace lives on the execution machine. All operations, including local
// UI actions, use the same command checks. A host is bound to one worktree.
package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
)

type saved struct {
	Read  map[string]string
	Notes []protocol.Note
}
type memo struct {
	Command protocol.Command
	Result  protocol.Result
}
type Host struct {
	listeners           []func(protocol.Alert)
	repo                Repo
	ctx                 context.Context
	cancel              context.CancelFunc
	connections         map[string]agent.Connection
	mu, operation, scan sync.Mutex
	data                protocol.Snapshot
	changed             chan struct{}
	refresh             chan struct{}
	offline             map[string]bool
	stateFile           string
	saved               saved
	recent              map[string]memo
	history             map[string]agent.Thread
}

func OpenHost(parent context.Context, path, stateDir string, reg agent.Registry, listeners ...func(protocol.Alert)) (*Host, error) {
	repo, err := OpenRepo(parent, path)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	name, _ := os.Hostname()
	h := &Host{listeners: listeners, repo: repo, offline: map[string]bool{}, ctx: ctx, cancel: cancel, changed: make(chan struct{}), refresh: make(chan struct{}, 1), connections: map[string]agent.Connection{}, history: map[string]agent.Thread{}, recent: map[string]memo{},
		data: protocol.Snapshot{Version: 1, Epoch: protocol.ID(), Project: filepath.Base(repo.Root), Machine: name, Tools: reg.Tools()}}
	if stateDir != "" {
		if e := os.MkdirAll(stateDir, 0700); e != nil {
			cancel()
			return nil, e
		}
		h.stateFile = filepath.Join(stateDir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(repo.Root))))
		raw, e := os.ReadFile(h.stateFile)
		if e == nil {
			if json.Unmarshal(raw, &h.saved) != nil {
				cancel()
				return nil, errors.New("审查记录损坏，已保留原文件")
			}
		} else if !os.IsNotExist(e) {
			cancel()
			return nil, e
		}
	}
	if h.saved.Read == nil {
		h.saved.Read = map[string]string{}
	}
	h.data.Notes = h.saved.Notes
	if e := h.reload(); e != nil {
		cancel()
		return nil, e
	}
	for id, a := range reg {
		conn, e := a.Open(ctx, repo.Root, func(e agent.Event) { h.receive(id, e) })
		if e != nil {
			h.mu.Lock()
			for j, t := range h.data.Tools {
				if t.ID == id {
					h.data.Tools[j].Available = false
				}
			}
			h.mu.Unlock()
			continue
		}
		h.connections[id] = conn
	}
	go h.monitor()
	return h, nil
}
func (h *Host) Close() {
	h.cancel()
	for _, conn := range h.connections {
		conn.Close()
	}
}
func (h *Host) monitor() {
	tick := time.NewTicker(12 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-tick.C:
		case <-h.refresh:
		}
		if err := h.reload(); err != nil && h.ctx.Err() == nil {
			h.mu.Lock()
			h.data.Warning = err.Error()
			h.notify()
			h.mu.Unlock()
		}
	}
}
func (h *Host) reload() error {
	h.scan.Lock()
	defer h.scan.Unlock()
	branch, files, warn, err := h.repo.Snapshot(h.ctx)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, f := range files {
		files[i].Read = h.saved.Read[f.Path] == f.Revision
	}
	if h.data.Branch != branch || h.data.Warning != warn || !reflect.DeepEqual(files, h.data.Files) {
		h.data.Files = files
		h.data.Warning = warn
		h.data.Branch = branch
		h.notify()
	}
	return nil
}
func (h *Host) save(next saved) error {
	if h.stateFile != "" {
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		f, err := os.CreateTemp(filepath.Dir(h.stateFile), "review-")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		_, err = f.Write(raw)
		e := f.Close()
		if err != nil {
			return err
		}
		if e != nil {
			return e
		}
		if err = os.Rename(f.Name(), h.stateFile); err != nil {
			return err
		}
	}
	h.saved = next
	h.data.Notes = next.Notes
	for i, f := range h.data.Files {
		h.data.Files[i].Read = next.Read[f.Path] == f.Revision
	}
	h.notify()
	return nil
}
func (h *Host) notify() { h.data.Version++; close(h.changed); h.changed = make(chan struct{}) }
func (h *Host) Watch(ctx context.Context, after uint64) (protocol.Snapshot, error) {
	for {
		h.mu.Lock()
		if h.data.Version != after {
			out := h.data
			out.Alerts = append([]protocol.Alert(nil), out.Alerts...)
			out.Tools = append([]protocol.Tool(nil), out.Tools...)
			out.Sessions = append([]protocol.Session(nil), out.Sessions...)
			for i, s := range out.Sessions {
				out.Sessions[i].Messages = append([]protocol.Message(nil), s.Messages...)
				out.Sessions[i].Pending = append([]protocol.Request(nil), s.Pending...)
			}
			out.Files = append([]protocol.File(nil), out.Files...)
			out.Notes = append([]protocol.Note(nil), out.Notes...)
			h.mu.Unlock()
			return out, nil
		}
		ch := h.changed
		h.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return protocol.Snapshot{}, ctx.Err()
		case <-h.ctx.Done():
			return protocol.Snapshot{}, errors.New("项目已关闭")
		}
	}
}
func (h *Host) find(id string) *protocol.Session {
	for j := range h.data.Sessions {
		if h.data.Sessions[j].ID == id {
			return &h.data.Sessions[j]
		}
	}
	return nil
}
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
func put(s *protocol.Session, m protocol.Message, delta bool) {
	if m.ID != "" {
		for j := len(s.Messages) - 1; j >= 0; j-- {
			if s.Messages[j].ID == m.ID {
				if delta {
					m.Text = s.Messages[j].Text + m.Text
				}
				s.Messages[j].Text = clip(m.Text, 24000)
				return
			}
		}
	}
	m.Text = clip(m.Text, 24000)
	s.Messages = append(s.Messages, m)
	if len(s.Messages) > 120 {
		s.Messages = s.Messages[len(s.Messages)-120:]
	}
	for total, j := 0, len(s.Messages)-1; j >= 0; j-- {
		total += len(s.Messages[j].Text)
		if total > 150000 {
			s.Messages = s.Messages[j+1:]
			break
		}
	}
}
func removeRequest(s *protocol.Session, id string) {
	for i, r := range s.Pending {
		if r.ID == id {
			s.Pending = append(s.Pending[:i], s.Pending[i+1:]...)
			break
		}
	}
	if len(s.Pending) == 0 && s.Status == "waiting" {
		s.Status = "running"
	}
}

// Store a short in-memory event history. Listeners must never block the host.
func (h *Host) alert(s *protocol.Session, kind string) {
	event := protocol.Alert{ID: protocol.ID(), Kind: kind, Session: s.ID, At: time.Now().Unix()}
	a := append(h.data.Alerts, event)
	if len(a) > 50 {
		a = a[len(a)-50:]
	}
	h.data.Alerts = a
	for _, send := range h.listeners {
		send(event)
	}
}
func (h *Host) receive(tool string, e agent.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if e.Kind == "offline" {
		h.offline[tool] = true
		for i, t := range h.data.Tools {
			if t.ID == tool {
				h.data.Tools[i].Available = false
			}
		}
		for j := range h.data.Sessions {
			s := &h.data.Sessions[j]
			if s.Tool != tool {
				continue
			}
			s.Status = "offline"
			s.Pending = nil
			put(s, protocol.Message{Kind: "notice", Text: e.Text}, false)
		}
		h.notify()
		return
	}
	s := h.find(e.Thread)
	if s == nil || s.Tool != tool {
		return
	}
	if e.Turn != "" && s.Turn != "" && e.Turn != s.Turn {
		return
	}
	if s.Status != "starting" && s.Status != "running" && s.Status != "waiting" && s.Status != "stopping" {
		return
	}
	if s.Turn == "" && e.Turn != "" {
		s.Turn = e.Turn
	}
	switch e.Kind {
	case "started":
		s.Status = "running"
	case "finished":
		s.Status = e.Status
		if s.Status == "completed" || s.Status == "failed" {
			h.alert(s, s.Status)
		}
		s.Pending = nil
		if e.Text != "" {
			put(s, protocol.Message{Kind: "notice", Text: e.Text}, false)
		}
		select {
		case h.refresh <- struct{}{}:
		default:
		}
	case "approval":
		if e.Request == nil {
			return
		}
		for _, p := range s.Pending {
			if p.ID == e.Request.ID {
				return
			}
		}
		s.Pending = append(s.Pending, *e.Request)
		h.alert(s, "approval")
		s.Status = "waiting"
	case "resolved":
		removeRequest(s, e.ID)
	case "file", "command", "user", "assistant", "notice":
		put(s, protocol.Message{ID: e.ID, Kind: e.Kind, Text: e.Text}, e.Delta)
		if e.Kind == "file" {
			select {
			case h.refresh <- struct{}{}:
			default:
			}
		}
	default:
		return
	}
	h.notify()
}

// Discover and Resume exist only on the desktop host, never on the phone API.
func (h *Host) Discover(ctx context.Context) ([]agent.Thread, error) {
	var recent []agent.Thread
	var failures []string
	count := 0
	for _, tool := range []string{"codex", "claude", "antigravity"} {
		conn := h.connections[tool]
		if conn == nil {
			continue
		}
		list, err := conn.List(ctx)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		count++
		h.mu.Lock()
		for _, t := range list {
			if t.Path == h.repo.Root && t.Status != "active" && h.find(t.ID) == nil {
				t.Tool = tool
				h.history[t.ID] = t
				recent = append(recent, t)
			}
		}
		h.mu.Unlock()
	}
	if count == 0 {
		return nil, fmt.Errorf("未找到可用的工具连接 %s", strings.Join(failures, " · "))
	}
	return recent, nil
}
func (h *Host) Resume(ctx context.Context, id string) (string, error) {
	h.operation.Lock()
	defer h.operation.Unlock()
	h.mu.Lock()
	entry, ok := h.history[id]
	existing := h.find(id) != nil
	h.mu.Unlock()
	if !ok || existing {
		return "", errors.New("请重新选择历史会话")
	}
	t, err := h.connections[entry.Tool].Resume(ctx, id)
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if t.ID != id || t.Path != h.repo.Root {
		return "", errors.New("工作区不匹配")
	}
	s := protocol.Session{ID: id, Title: clip(t.Title, 45), Tool: entry.Tool, Status: "idle"}
	if s.Title == "" {
		s.Title = "已恢复的会话"
	}
	for _, m := range t.History {
		put(&s, m, false)
	}
	h.data.Sessions = append([]protocol.Session{s}, h.data.Sessions...)
	h.notify()
	return id, nil
}
func (h *Host) Do(ctx context.Context, cmd protocol.Command) (protocol.Result, error) {
	h.operation.Lock()
	defer h.operation.Unlock()
	var r protocol.Result
	if cmd.ID == "" || len(cmd.ID) > 100 || cmd.Epoch != h.data.Epoch {
		return r, errors.New("控制请求过期，请重新连接")
	}
	if e := ctx.Err(); e != nil {
		return r, e
	}
	if e := h.ctx.Err(); e != nil {
		return r, e
	}
	if prior, ok := h.recent[cmd.ID]; ok {
		if prior.Command != cmd {
			return r, errors.New("重复操作编号不匹配")
		}
		return prior.Result, nil
	}
	if len(h.recent) >= 8192 {
		return r, errors.New("本次工作区操作数已达上限，请重新打开项目")
	}
	if len(cmd.Text) > 32000 {
		return r, errors.New("内容超过 32 KB")
	}
	id, err := h.execute(ctx, cmd)
	r.Session = id
	if err != nil {
		r.Error = err.Error()
	}
	h.recent[cmd.ID] = memo{cmd, r}
	return r, nil
}
func (h *Host) execute(ctx context.Context, x protocol.Command) (string, error) {
	if x.Op == "refresh" {
		return "", h.reload()
	}
	if x.Op == "read" || x.Op == "note" || x.Op == "resolve" {
		if err := h.reload(); err != nil {
			return "", err
		}
		return "", h.review(x)
	}
	if x.Op != "start" && x.Op != "send" && x.Op != "steer" && x.Op != "stop" && x.Op != "decide" {
		return "", errors.New("不支持的操作")
	}
	if (x.Op == "start" || x.Op == "send" || x.Op == "steer") && strings.TrimSpace(x.Text) == "" {
		return "", errors.New("请输入内容")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	target := x.Tool
	if s := h.find(x.Session); x.Op != "start" && s != nil {
		target = s.Tool
	}
	if h.offline[target] {
		return "", errors.New("执行工具已断开，请重新打开项目")
	}
	if x.Op == "start" || x.Op == "send" {
		for _, s := range h.data.Sessions {
			switch s.Status {
			case "starting", "running", "waiting", "stopping", "unknown":
				return "", errors.New("当前工作树有未结束的任务，请先完成或停止它")
			}
		}
	}
	if x.Op == "start" {
		c := h.connections[x.Tool]
		if c == nil {
			return "", errors.New("执行工具未接入")
		}
		h.mu.Unlock()
		t, e := c.Start(ctx)
		h.mu.Lock()
		if e != nil {
			return "", e
		}
		if t.Path != h.repo.Root || t.ID == "" || h.find(t.ID) != nil {
			return "", errors.New("创建会话失败，项目或会话标识异常")
		}
		h.data.Sessions = append([]protocol.Session{{ID: t.ID, Tool: x.Tool, Title: clip(strings.TrimSpace(x.Text), 40), Status: "idle"}}, h.data.Sessions...)
		x.Session = t.ID
	}
	s := h.find(x.Session)
	if s == nil {
		return "", errors.New("目标会话未在这台电脑上打开")
	}
	c := h.connections[s.Tool]
	if c == nil {
		return "", errors.New("执行工具未接入")
	}
	if s.Turn != x.Turn {
		return "", errors.New("轮次已改变，请核对后重试")
	}
	switch x.Op {
	case "start", "send":
		s.Status = "starting"
		s.Turn = ""
		h.notify()
		h.mu.Unlock()
		turn, err := c.Send(ctx, x.Session, x.Text)
		h.mu.Lock()
		if err != nil {
			if s.Status == "starting" {
				s.Status = "failed"
				if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
					s.Status = "unknown"
				}
			}
			put(s, protocol.Message{Kind: "notice", Text: err.Error()}, false)
		} else if s.Status == "starting" {
			s.Turn = turn
			s.Status = "running"
		}
		h.notify()
		return s.ID, err
	case "steer":
		if s.Status != "running" || s.Turn == "" {
			return "", errors.New("当前无法补充")
		}
		h.mu.Unlock()
		err := c.Steer(ctx, x.Session, x.Turn, x.Text)
		h.mu.Lock()
		return s.ID, err
	case "stop":
		if s.Turn == "" || (s.Status != "running" && s.Status != "waiting") {
			return "", errors.New("当前无法停止")
		}
		prev := s.Status
		s.Status = "stopping"
		h.notify()
		h.mu.Unlock()
		err := c.Interrupt(ctx, x.Session, x.Turn)
		h.mu.Lock()
		if err != nil && s.Status == "stopping" {
			s.Status = prev
			h.notify()
		}
		return s.ID, err
	case "decide":
		if s.Status != "waiting" {
			return "", errors.New("请求已失效")
		}
		for _, p := range s.Pending {
			if p.ID == x.Request {
				h.mu.Unlock()
				err := c.Decide(ctx, s.ID, p.ID, x.Value)
				h.mu.Lock()
				if err == nil {
					removeRequest(s, p.ID)
					txt := "已拒绝请求"
					if x.Value {
						txt = "已发送单次许可"
					}
					put(s, protocol.Message{Kind: "notice", Text: txt}, false)
					h.notify()
				}
				return s.ID, err
			}
		}
	}
	return "", errors.New("请求已处理或已失效")
}

// CloseIdle serializes removal with starting a turn. Never detach an active writer.
func (h *Host) CloseIdle(before func() error) error {
	h.operation.Lock()
	defer h.operation.Unlock()
	h.mu.Lock()
	for _, s := range h.data.Sessions {
		switch s.Status {
		case "starting", "running", "waiting", "stopping", "unknown":
			h.mu.Unlock()
			return errors.New("这个项目还有未结束的任务，请先停止或等待完成")
		}
	}
	h.mu.Unlock()
	if err := before(); err != nil {
		return err
	}
	h.Close()
	return nil
}
