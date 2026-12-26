// Package agent separates the host from any particular agent protocol.
package agent

import (
	"context"
	"myagents/internal/protocol"
)

type Thread struct {
	ID, Title, Path, Status, Tool string
	History                       []protocol.Message
}
type Event struct {
	Thread, Turn, Kind, ID, Text, Status string
	Delta                                bool
	Request                              *protocol.Request
}
type Adapter interface {
	Tool() protocol.Tool
	Open(context.Context, string, func(Event)) (Connection, error)
}
type Connection interface {
	List(context.Context) ([]Thread, error)
	Resume(context.Context, string) (Thread, error)
	Start(context.Context) (Thread, error)
	Send(context.Context, string, string) (string, error)
	Steer(context.Context, string, string, string) error
	Interrupt(context.Context, string, string) error
	Decide(context.Context, string, string, bool) error
	Close()
}
type Registry map[string]Adapter

func (r Registry) Tools() []protocol.Tool {
	out := []protocol.Tool{}
	for _, item := range []protocol.Tool{{ID: "codex", Name: "Codex"}, {ID: "claude", Name: "Claude Code"}, {ID: "antigravity", Name: "Antigravity"}} {
		if impl, ok := r[item.ID]; ok {
			item = impl.Tool()
		}
		out = append(out, item)
	}
	return out
}
