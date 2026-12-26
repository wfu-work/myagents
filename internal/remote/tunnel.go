//go:build !android && !ios

package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"github.com/coder/websocket"
	"io"
	"myagents/internal/protocol"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type tunnel struct {
	life          context.Context
	cancel        context.CancelFunc
	web           *http.Server
	target, route string
	slots         chan struct{}
	keyFile       string

	mu        sync.Mutex
	host      string
	connected bool
}

func (t *tunnel) close() {
	t.cancel()
	_ = t.web.Close()
	if t.keyFile != "" {
		_ = os.Remove(t.keyFile)
	}
}
func (s *Server) Tunneled() bool { return s.tunnel != nil }

func (t *tunnel) hostName() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.host
}
func (t *tunnel) statusText() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.connected {
		return "外网通道已就绪"
	}
	return "正在自动重连外网通道…"
}
func (t *tunnel) setConnected(host string, ok bool) {
	t.mu.Lock()
	if host != "" {
		t.host = host
	}
	t.connected = ok
	t.mu.Unlock()
}

// This relay only copies an inner TLS byte stream to a fixed loopback port.
// It never handles the Authorization header or parses MyAgents commands.
func (t *tunnel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != t.route || r.Method != "GET" || r.Header.Get("Origin") != "" || t.life.Err() != nil {
		http.NotFound(w, r)
		return
	}
	select {
	case t.slots <- struct{}{}:
		defer func() { <-t.slots }()
	default:
		http.Error(w, "busy", 503)
		return
	}
	ws, e := websocket.Accept(w, r, nil)
	if e != nil {
		return
	}
	defer ws.CloseNow()
	peer := websocket.NetConn(t.life, ws, websocket.MessageBinary)
	ws.SetReadLimit(1 << 20)
	dst, e := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(t.life, "tcp4", t.target)
	if e != nil {
		return
	}
	defer dst.Close()
	done := make(chan struct{}, 2)
	copyTo := func(to, from net.Conn) { io.Copy(to, from); done <- struct{}{} }
	go copyTo(dst, peer)
	go copyTo(peer, dst)
	select {
	case <-done:
	case <-t.life.Done():
	}
}

func newTunnel(ctx context.Context, address string) *tunnel {
	return newTunnelRoute(ctx, address, "/connect/"+protocol.ID())
}

func newTunnelRoute(ctx context.Context, address, route string) *tunnel {
	if route == "" {
		route = "/connect/" + protocol.ID()
	}
	life, cancel := context.WithCancel(ctx)
	t := &tunnel{life: life, cancel: cancel, target: address, slots: make(chan struct{}, 8), route: route}
	t.web = &http.Server{Handler: t, ReadHeaderTimeout: 6 * time.Second, IdleTimeout: 14 * time.Second, MaxHeaderBytes: 8192}
	return t
}

func sshBytes(w *bytes.Buffer, b []byte) {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(b)))
	w.Write(n[:])
	w.Write(b)
}

func generateSSHKey() ([]byte, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	const keyType = "ssh-ed25519"
	var pubWire bytes.Buffer
	sshBytes(&pubWire, []byte(keyType))
	sshBytes(&pubWire, pub)

	var check [4]byte
	if _, err := rand.Read(check[:]); err != nil {
		return nil, err
	}
	var privBlock bytes.Buffer
	privBlock.Write(check[:])
	privBlock.Write(check[:])
	sshBytes(&privBlock, []byte(keyType))
	sshBytes(&privBlock, pub)
	sshBytes(&privBlock, priv)
	sshBytes(&privBlock, nil)
	for pad := byte(1); privBlock.Len()%8 != 0; pad++ {
		privBlock.WriteByte(pad)
	}

	var out bytes.Buffer
	out.WriteString("openssh-key-v1\x00")
	sshBytes(&out, []byte("none"))
	sshBytes(&out, []byte("none"))
	sshBytes(&out, nil)
	var one [4]byte
	binary.BigEndian.PutUint32(one[:], 1)
	out.Write(one[:])
	sshBytes(&out, pubWire.Bytes())
	sshBytes(&out, privBlock.Bytes())
	return pem.EncodeToMemory(&pem.Block{Type: "OPENSSH PRIVATE KEY", Bytes: out.Bytes()}), nil
}

var tunnelRetryDelay = func(attempt int) time.Duration {
	switch {
	case attempt <= 0:
		return time.Second
	case attempt == 1:
		return 2 * time.Second
	case attempt == 2:
		return 4 * time.Second
	case attempt == 3:
		return 8 * time.Second
	default:
		return 15 * time.Second
	}
}

var relayRun = runSrvUsSSH

func runSrvUsSSH(ctx context.Context, localAddr, keyPath, knownPath string, onHost func(string) bool) error {
	// Use the OS ssh client with an isolated generated Ed25519 key.
	// Never read user SSH config, personal keys, or the user's SSH agent.
	cmd := exec.CommandContext(ctx, "/usr/bin/ssh", "-T", "-F", "/dev/null",
		"-o", "UserKnownHostsFile="+strconv.Quote(knownPath),
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "BatchMode=yes",
		"-o", "IdentityAgent=none",
		"-o", "IdentitiesOnly=yes",
		"-o", "ConnectTimeout=15",
		"-o", "ServerAliveInterval=20",
		"-o", "ServerAliveCountMax=3",
		"-o", "ExitOnForwardFailure=yes",
		"-i", keyPath,
		"-R", "1:"+localAddr,
		"srv.us")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pw.Close()
		pr.Close()
		return errors.New("系统 SSH 客户端不可用")
	}
	waitDone := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		pw.Close()
		waitDone <- err
	}()
	scan := bufio.NewScanner(pr)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		_, rest, ok := strings.Cut(line, "1: https://")
		if !ok {
			continue
		}
		h := strings.TrimSuffix(strings.TrimSpace(rest), "/")
		if !strings.HasSuffix(h, ".srv.us") {
			_ = cmd.Process.Kill()
			break
		}
		if !onHost(h) {
			_ = cmd.Process.Kill()
			break
		}
	}
	_ = pr.Close()
	return <-waitDone
}

func (t *tunnel) writeKeyFile(dir string, sshKey []byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tunnel-key-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if err := f.Chmod(0600); err != nil {
		f.Close()
		os.Remove(name)
		return err
	}
	if _, err := f.Write(sshKey); err != nil {
		f.Close()
		os.Remove(name)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return err
	}
	t.keyFile = name
	return nil
}

func (t *tunnel) supervise(localAddr, known, expectedHost string, firstReady chan<- string) {
	attempt := 0
	reportedFirst := false
	for t.life.Err() == nil {
		started := time.Now()
		matched := false
		_ = relayRun(t.life, localAddr, t.keyFile, known, func(h string) bool {
			if !quickRoute.MatchString(h + t.route) {
				return false
			}
			if expectedHost != "" && h != expectedHost {
				return false
			}
			expectedHost = h
			matched = true
			t.setConnected(h, true)
			if !reportedFirst && firstReady != nil {
				reportedFirst = true
				firstReady <- h
			}
			return true
		})
		t.setConnected("", false)
		if t.life.Err() != nil {
			return
		}
		if matched && time.Since(started) >= 20*time.Second {
			attempt = 0
		} else {
			attempt++
		}
		select {
		case <-t.life.Done():
			return
		case <-time.After(tunnelRetryDelay(attempt)):
		}
	}
}

func (t *tunnel) start(known string, sshKey []byte) (string, error) {
	if err := t.writeKeyFile(filepath.Dir(known), sshKey); err != nil {
		return "", err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	go t.web.Serve(listener)
	ready := make(chan string, 1)
	go t.supervise(listener.Addr().String(), known, "", ready)
	select {
	case h := <-ready:
		return h + t.route, nil
	case <-t.life.Done():
		return "", errors.New("外网中继连接已取消")
	case <-time.After(26 * time.Second):
		return "", errors.New("外网中继连接超时，请检查网络或改用组网地址")
	}
}

func restoreTunnel(ctx context.Context, target, route, known string, sshKey []byte, expectedHost string) (*tunnel, error) {
	t := newTunnelRoute(ctx, target, route)
	t.setConnected(expectedHost, false)
	if err := t.writeKeyFile(filepath.Dir(known), sshKey); err != nil {
		t.close()
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.close()
		return nil, err
	}
	go t.web.Serve(listener)
	go t.supervise(listener.Addr().String(), known, expectedHost, nil)
	return t, nil
}

func ListenTunnel(ctx context.Context, control protocol.Controller, grant, known string) (*Server, error) {
	if !filepath.IsAbs(known) || (grant != "" && !filepath.IsAbs(grant)) {
		return nil, errors.New("需要独立的主机记录路径")
	}
	sshKey, err := generateSSHKey()
	if err != nil {
		return nil, err
	}
	s, err := ListenPersistent("127.0.0.1", control, grant)
	if err != nil {
		return nil, err
	}
	t := newTunnel(ctx, s.Address())
	endpoint, err := t.start(known, sshKey)
	if err != nil {
		t.close()
		s.Close()
		return nil, err
	}
	s.mu.Lock()
	s.tunnel = t
	s.identity.Tunnel = true
	s.identity.Endpoint = endpoint
	s.identity.SSHKey = sshKey
	s.until = time.Now().Add(3 * time.Minute)
	s.image = nil
	s.invite += "|" + endpoint
	for range 16 {
		newToken := protocol.ID()
		s.invite = strings.Replace(s.invite, "|"+s.token+"|", "|"+newToken+"|", 1)
		s.token = newToken
		if image, err := testedImage(s.invite); err == nil {
			s.image = image
			break
		}
	}
	s.mu.Unlock()
	return s, nil
}
