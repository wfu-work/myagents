package codex

import (
	"encoding/json"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"strings"
)

func (it item) message() (string, string) {
	switch it.Type {
	case "agentMessage", "plan":
		return "assistant", it.Text
	case "userMessage":
		var lines []string
		for _, c := range it.Content {
			if c.Type == "text" {
				lines = append(lines, c.Text)
			}
		}
		return "user", strings.Join(lines, "\n")
	case "commandExecution":
		return "command", strings.TrimSpace(it.Command + "\n" + it.AggregatedOutput)
	case "fileChange":
		var paths []string
		for _, f := range it.Changes {
			paths = append(paths, f.Path)
		}
		return "file", strings.Join(paths, " · ")
	}
	return "", ""
}
func (c *client) receive(p packet) {
	if p.Method == "" {
		c.mu.Lock()
		ch := c.calls[string(p.ID)]
		delete(c.calls, string(p.ID))
		c.mu.Unlock()
		if ch != nil {
			ch <- p
		}
		return
	}
	var x struct {
		ThreadID, TurnID, ItemID, Delta, Command, Reason, Cwd, GrantRoot string
		RequestID                                                        json.RawMessage
		Item                                                             item
		Turn                                                             turn
	}
	if json.Unmarshal(p.Params, &x) != nil {
		return
	}
	ev := agent.Event{Thread: x.ThreadID, Turn: x.TurnID, ID: x.ItemID}
	if len(p.ID) > 0 {
		if p.Method != "item/commandExecution/requestApproval" && p.Method != "item/fileChange/requestApproval" {
			// Unsupported calls cannot receive an affirmative answer.
			c.write(obj{"id": p.ID, "error": obj{"code": -32601, "message": "Unsupported request in MyAgents"}})
			ev.Kind = "notice"
			ev.Text = "不支持此请求，未授予权限 · " + p.Method
			c.emit(ev)
			return
		}
		req := protocol.Request{ID: protocol.ID(), Kind: "command", Description: strings.TrimSpace(x.Command + "\n" + x.Cwd + "\n" + x.Reason)}
		if p.Method == "item/fileChange/requestApproval" {
			req.Kind = "file"
			req.Description = strings.TrimSpace("文件写入 " + x.GrantRoot + "\n" + x.Reason + "\n操作 " + x.ItemID)
		}
		if ev.Thread == "" || ev.Turn == "" || req.Kind == "command" && x.Command == "" {
			c.write(obj{"id": p.ID, "result": obj{"decision": "decline"}})
			return
		}
		c.mu.Lock()
		c.approvals[req.ID] = pending{x.ThreadID, x.TurnID, p.ID}
		c.mu.Unlock()
		ev.Request = &req
		ev.Kind = "approval"
		c.emit(ev)
		return
	}
	switch p.Method {
	case "error":
		var failure struct {
			Error     struct{ Message string }
			WillRetry bool
		}
		_ = json.Unmarshal(p.Params, &failure)
		ev.Kind = "notice"
		ev.Text = failure.Error.Message
		if failure.WillRetry {
			ev.Text = "正在重试 · " + ev.Text
		}
	case "turn/started":
		ev.Kind = "started"
		ev.Turn = x.Turn.ID
	case "turn/completed":
		ev.Kind = "finished"
		ev.Turn = x.Turn.ID
		ev.Status = x.Turn.Status
		if x.Turn.Error != nil {
			ev.Text = x.Turn.Error.Message
		}
		c.mu.Lock()
		for id, v := range c.approvals {
			if v.thread == ev.Thread && v.turn == ev.Turn {
				delete(c.approvals, id)
			}
		}
		c.mu.Unlock()
	case "item/started", "item/completed":
		ev.ID = x.Item.ID
		ev.Kind, ev.Text = x.Item.message()
		if ev.Text == "" {
			return
		}
	case "item/agentMessage/delta", "item/plan/delta", "item/commandExecution/outputDelta":
		ev.Kind = "assistant"
		if p.Method == "item/commandExecution/outputDelta" {
			ev.Kind = "command"
		}
		ev.Text = x.Delta
		ev.Delta = true
	case "serverRequest/resolved":
		c.mu.Lock()
		for id, v := range c.approvals {
			if v.thread == ev.Thread && string(v.raw) == string(x.RequestID) {
				ev.Kind = "resolved"
				ev.ID = id
				ev.Turn = v.turn
				delete(c.approvals, id)
				break
			}
		}
		c.mu.Unlock()
		if ev.Kind == "" {
			return
		}
	default:
		return
	}
	c.emit(ev)
}
