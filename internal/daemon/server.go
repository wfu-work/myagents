//go:build !ios && !android

// Package daemon owns the user's project processes. Local administration
// is available only on the per-user Unix socket, never through the TLS API.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"myagents/internal/agent"
	"myagents/internal/agent/antigravity"
	"myagents/internal/agent/claude"
	"myagents/internal/agent/codex"
	"myagents/internal/protocol"
	"myagents/internal/remote"
	"myagents/internal/workspace"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

type service struct {
	ctx    context.Context
	hub    *workspace.Hub
	mu     sync.Mutex
	mobile *remote.Server
	grant  string
}

func DefaultDir() (string, error) {
	if d := os.Getenv("MYAGENTS_STATE_DIR"); filepath.IsAbs(d) {
		return d, nil
	}
	d, e := os.UserConfigDir()
	return filepath.Join(d, "MyAgents"), e
}
func socket(dir string) string { return filepath.Join(dir, "myagentsd.sock") }
func Run(ctx context.Context, dir, bridge string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("请指定绝对路径")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if st, e := os.Lstat(dir); e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return errors.New("MyAgents 数据目录必须是当前用户的私有目录 (0700)")
	}
	lock, e := os.OpenFile(filepath.Join(dir, "myagentsd.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("后台服务正在运行")
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	if info, e := os.Lstat(socket(dir)); e == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return errors.New("服务端口路径已被占用")
		}
		if e = os.Remove(socket(dir)); e != nil {
			return e
		}
	}
	l, e := net.Listen("unix", socket(dir))
	if e != nil {
		return e
	}
	defer l.Close()
	if e = os.Chmod(socket(dir), 0600); e != nil {
		return e
	}
	reg := agent.Registry{"codex": codex.Adapter{}}
	if a, ok := claude.Locate(bridge); ok {
		reg["claude"] = a
	}
	if a, ok := antigravity.Locate(); ok {
		reg["antigravity"] = a
	}
	life, cancel := context.WithCancel(ctx)
	defer cancel()
	_ = os.Remove(filepath.Join(dir, "notification.json"))
	hub, e := workspace.NewHub(life, dir, reg)
	if e != nil {
		return e
	}
	defer hub.Close()
	s := &service{ctx: life, hub: hub, grant: filepath.Join(dir, "device.json")}
	s.sharing("info", "")
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.sharing("info", "")
			case <-life.Done():
				srv.Close()
				return
			}
		}
	}()
	err := srv.Serve(l)
	cancel()
	s.mu.Lock()
	if s.mobile != nil {
		s.mobile.Close()
	}
	s.mu.Unlock()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
func (s *service) sharing(action, ip string) (protocol.ShareInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out protocol.ShareInfo

	if err := s.ctx.Err(); err != nil {
		return out, err
	}
	if action == "stop" {
		if s.mobile != nil {
			s.mobile.Close()
			s.mobile = nil
		}
		if e := os.Remove(s.grant); e != nil && !os.IsNotExist(e) {
			return out, e
		}
		return out, nil
	}
	if s.mobile != nil {
		code, paired := s.mobile.Info()
		if code == "" && !paired {
			s.mobile.Close()
			s.mobile = nil
		}
	}
	if s.mobile == nil {
		if _, err := os.Stat(s.grant); err == nil {
			restored, e := remote.Restore(s.grant, s.hub)
			if e != nil {
				out.Enabled = true
				out.Address = "原共享地址不可用，请检查网络或撤销后重新配对"
				return out, nil
			}
			s.mobile = restored
		}
	}
	if action == "start" || action == "relay" {
		if s.mobile != nil {
			return out, errors.New("已有共享，请先撤销")
		}
		var shared *remote.Server
		var e error
		if action == "relay" {
			shared, e = remote.ListenTunnel(s.ctx, s.hub, s.grant, filepath.Join(filepath.Dir(s.grant), "known_hosts"))
		} else {
			shared, e = remote.ListenPersistent(ip, s.hub, s.grant)
		}
		if e != nil {
			return out, e
		}
		s.mobile = shared
	}
	if s.mobile != nil {
		out.Enabled = true
		out.Address = s.mobile.Endpoint()
		out.Status = s.mobile.Status()
		out.Tunnel = s.mobile.Tunneled()
		if out.Tunnel && out.Address == "" {
			out.Address = "持久外网通道"
		}
		out.Invite, out.Paired = s.mobile.Info()
		if out.Invite != "" {
			out.Image = s.mobile.Image()
		}
	}
	return out, nil
}

type request struct {
	Epoch, Path, Thread, Action, IP string
	Version                         uint64
	Command                         protocol.Command
}
type response struct {
	ID, Error string
	Threads   []agent.Thread      `json:",omitempty"`
	State     *protocol.Snapshot  `json:",omitempty"`
	Result    *protocol.Result    `json:",omitempty"`
	Share     *protocol.ShareInfo `json:",omitempty"`
	PID       int                 `json:",omitempty"`
}

func (s *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != "" || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "bad request", 400)
		return
	}
	var x request
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&x) != nil {
		http.Error(w, "invalid input", 400)
		return
	}
	var y response
	var err error
	ctx := r.Context()
	switch r.URL.Path {
	case "/health":
		y.PID = os.Getpid()
	case "/watch":
		poll, cancel := context.WithTimeout(ctx, 16*time.Second)
		defer cancel()
		v, e := s.hub.Watch(poll, x.Version)
		y.State = &v
		if !errors.Is(e, context.DeadlineExceeded) {
			err = e
		}
	case "/do":
		// Once accepted, a command belongs to the service even if the UI exits.
		op, cancel := context.WithTimeout(s.ctx, 60*time.Second)
		defer cancel()
		v, e := s.hub.Do(op, x.Command)
		y.Result = &v
		err = e
	case "/add":
		y.ID, err = s.hub.Add(x.Path)
	case "/remove":
		err = s.hub.Remove(x.Epoch)
	case "/discover":
		y.Threads, err = s.hub.Discover(ctx, x.Epoch)
	case "/resume":
		y.ID, err = s.hub.Resume(ctx, x.Epoch, x.Thread)
	case "/share":
		v, e := s.sharing(x.Action, x.IP)
		err = e
		y.Share = &v
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		y.Error = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(y)
}
