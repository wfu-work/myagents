// Package protocol is shared between NSGo controllers and the local host.
// It intentionally contains no filesystem, subprocess or provider operations.
package protocol

import (
	"context"
	"crypto/rand"
	"encoding/base64"
)

func ID() string { var b [24]byte; rand.Read(b[:]); return base64.RawURLEncoding.EncodeToString(b[:]) }

type Tool struct {
	ID, Name                                      string
	Available, Resume, Interrupt, Approval, Steer bool
}
type Message struct{ ID, Kind, Text string }
type Request struct{ ID, Kind, Description string }
type Session struct {
	ID, Title, Tool, Status, Turn string
	Messages                      []Message
	Pending                       []Request
}
type File struct {
	Path, Revision, Diff, Warning string
	Added, Removed                int
	Read                          bool
}
type Note struct {
	ID, Session, Path, Revision, Location, Quote, Text string
	Line                                               int
	Resolved                                           bool
}
type Alert struct {
	ID, Kind, Session string
	At                int64
}
type ShareInfo struct {
	Tunnel                  bool
	Invite, Address, Status string
	Image                   []byte
	Enabled, Paired         bool
}
type Snapshot struct {
	Alerts   []Alert    `json:",omitempty"`
	Projects []Snapshot `json:",omitempty"`

	Epoch, Project, Branch, Machine, Warning string
	Version                                  uint64
	Tools                                    []Tool
	Sessions                                 []Session
	Files                                    []File
	Notes                                    []Note
}
type Command struct {
	ID, Epoch, Op, Session, Tool, Turn, Text, Request, Path, Revision, NoteID string
	Line                                                                      int // one-based line of the exact unified diff; zero means the whole file
	Value                                                                     bool
}
type Result struct{ Session, Error string }
type Controller interface {
	Watch(context.Context, uint64) (Snapshot, error)
	Do(context.Context, Command) (Result, error)
}
type Row struct {
	Old, New   int
	Sign, Body string
	Index      int
}
