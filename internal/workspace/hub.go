// Package workspace supervises independent working trees for one logged-in user.
// The host's epoch is the only valid routing key. It changes on every reopen.
package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type entry struct {
	path  string
	state protocol.Snapshot
	host  *Host
}
type Hub struct {
	listeners []func(protocol.Alert)
	ctx       context.Context
	cancel    context.CancelFunc
	dir       string
	reg       agent.Registry
	edit      sync.Mutex
	mu        sync.Mutex
	roots     []string
	projects  []*entry
	version   uint64
	changed   chan struct{}
}

func NewHub(ctx context.Context, dir string, reg agent.Registry, listeners ...func(protocol.Alert)) (*Hub, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	h := &Hub{listeners: listeners, dir: dir, ctx: ctx, cancel: cancel, reg: reg, version: uint64(time.Now().UnixNano()), changed: make(chan struct{})}
	b, e := os.ReadFile(filepath.Join(dir, "projects.json"))
	if e == nil {
		if json.Unmarshal(b, &h.roots) != nil {
			cancel()
			return nil, errors.New("项目记录损坏，未覆盖原文件")
		}
	} else if !os.IsNotExist(e) {
		cancel()
		return nil, e
	}
	// Keep unavailable, e.g. unmounted, roots in the file. Never submit a turn on restart.
	for _, p := range h.roots {
		_, _ = h.add(p, false)
	}
	return h, nil
}
func (h *Hub) persist(roots []string) error {
	raw, err := json.Marshal(roots)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(h.dir, ".projects-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(h.dir, "projects.json"))
}
func (h *Hub) Add(path string) (string, error) { return h.add(path, true) }
func (h *Hub) add(path string, persist bool) (string, error) {
	h.edit.Lock()
	defer h.edit.Unlock()
	r, e := OpenRepo(h.ctx, path)
	if e != nil {
		return "", e
	}
	path = r.Root
	h.mu.Lock()
	for _, p := range h.projects {
		if path == p.path {
			id := p.state.Epoch
			h.mu.Unlock()
			return id, nil
		}
		if strings.HasPrefix(path, p.path+"/") || strings.HasPrefix(p.path, path+"/") {
			h.mu.Unlock()
			return "", errors.New("已有项目包含这个目录或其子目录，无法并行写入")
		}
	}
	if len(h.projects) >= 12 {
		h.mu.Unlock()
		return "", errors.New("同时打开的项目已达 12 个")
	}
	h.mu.Unlock()
	engine, e := OpenHost(h.ctx, path, filepath.Join(h.dir, "review"), h.reg, h.listeners...)
	if e != nil {
		return "", e
	}
	s, e := engine.Watch(h.ctx, 0)
	if e != nil {
		engine.Close()
		return "", e
	}
	item := &entry{path, s, engine}
	known := false
	for _, v := range h.roots {
		if v == path {
			known = true
		}
	}
	if persist && !known {
		roots := append(h.roots, path)
		if e = h.persist(roots); e != nil {
			engine.Close()
			return "", e
		}
		h.roots = roots
	}
	h.mu.Lock()
	h.projects = append(h.projects, item)
	h.notify()
	h.mu.Unlock()
	go h.follow(item, s.Version)
	return s.Epoch, nil
}
func (h *Hub) follow(p *entry, v uint64) {
	for {
		next, e := p.host.Watch(h.ctx, v)
		if e != nil {
			return
		}
		v = next.Version
		h.mu.Lock()
		if h.lookup(next.Epoch) != p {
			h.mu.Unlock()
			return
		}
		p.state = next
		h.notify()
		h.mu.Unlock()
	}
}
func (h *Hub) notify() { h.version++; close(h.changed); h.changed = make(chan struct{}) }
func (h *Hub) lookup(id string) *entry {
	for _, p := range h.projects {
		if p.state.Epoch == id {
			return p
		}
	}
	return nil
}
func (h *Hub) target(id string) (*Host, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p := h.lookup(id); p != nil {
		return p.host, nil
	}
	return nil, errors.New("项目已关闭或服务已重启，请重新选择")
}
func (h *Hub) Discover(ctx context.Context, id string) ([]agent.Thread, error) {
	p, e := h.target(id)
	if e != nil {
		return nil, e
	}
	return p.Discover(ctx)
}
func (h *Hub) Resume(ctx context.Context, id, thread string) (string, error) {
	p, e := h.target(id)
	if e != nil {
		return "", e
	}
	return p.Resume(ctx, thread)
}
func (h *Hub) Do(ctx context.Context, x protocol.Command) (protocol.Result, error) {
	p, e := h.target(x.Epoch)
	if e != nil {
		return protocol.Result{}, e
	}
	return p.Do(ctx, x)
}
func (h *Hub) Watch(ctx context.Context, after uint64) (protocol.Snapshot, error) {
	for {
		h.mu.Lock()
		if h.version != after {
			s := protocol.Snapshot{Version: h.version}
			for _, p := range h.projects {
				s.Projects = append(s.Projects, p.state)
			}
			h.mu.Unlock()
			// An empty workspace still identifies its host. Discover installed
			// adapters without opening a repository or starting any sessions.
			if len(s.Projects) == 0 {
				s.Machine, _ = os.Hostname()
				s.Tools = h.reg.Tools()
			}
			return s, nil
		}
		ch := h.changed
		h.mu.Unlock()
		select {
		case <-ctx.Done():
			return protocol.Snapshot{}, ctx.Err()
		case <-h.ctx.Done():
			return protocol.Snapshot{}, errors.New("服务已关闭")
		case <-ch:
		}
	}
}
func (h *Hub) Remove(id string) error {
	h.edit.Lock()
	defer h.edit.Unlock()
	h.mu.Lock()
	p := h.lookup(id)
	h.mu.Unlock()
	if p == nil {
		return errors.New("项目不存在")
	}
	var roots []string
	for _, r := range h.roots {
		if r != p.path {
			roots = append(roots, r)
		}
	}
	return p.host.CloseIdle(func() error {
		if e := h.persist(roots); e != nil {
			return e
		}
		h.roots = roots
		h.mu.Lock()
		defer h.mu.Unlock()
		for j, target := range h.projects {
			if target == p {
				h.projects = append(h.projects[:j], h.projects[j+1:]...)
				break
			}
		}
		h.notify()
		return nil
	})
}
func (h *Hub) Close() {
	h.edit.Lock()
	defer h.edit.Unlock()
	h.cancel()
	h.mu.Lock()
	ps := h.projects
	h.projects = nil
	h.mu.Unlock()
	for _, p := range ps {
		p.host.Close()
	}
}
