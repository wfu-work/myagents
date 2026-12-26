//go:build !android && !ios

package daemon

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"myagents/internal/protocol"
	"myagents/internal/remote"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testServer(t *testing.T, dir string) (*Client, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	js, _ := filepath.Abs("../agent/claude/bridge/claude.mjs")
	go func() { done <- Run(ctx, dir, js) }()
	c := Dial(dir)
	for i := 0; i < 500; i++ {
		select {
		case e := <-done:
			cancel()
			t.Fatal(e)
		default:
		}
		if _, err := c.call(ctx, "health", request{}); err == nil {
			stop := func() {
				c.Close()
				cancel()
				if e := <-done; e != nil {
					t.Error(e)
				}
			}
			return c, sync.OnceFunc(stop)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	t.Fatal("startup timeout")
	return nil, nil
}
func scratch(t *testing.T) string {
	dir, e := os.MkdirTemp("/tmp", "ad-test-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}
func newProject(t *testing.T, dir, name string) string {
	path := filepath.Join(dir, name)
	if e := exec.Command("git", "init", "-q", path).Run(); e != nil {
		t.Fatal(e)
	}
	return path
}
func project(t *testing.T, c *Client, path string) string {
	t.Helper()
	id, e := c.Add(t.Context(), path)
	if e != nil {
		t.Fatal(e)
	}
	return id
}
func pair(t *testing.T, c *Client) *remote.Remote {
	t.Helper()
	grant, e := c.Sharing(t.Context(), "start", "127.0.0.1")
	if e != nil {
		t.Fatal(e)
	}
	r, e := remote.Connect(t.Context(), grant.Invite)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = remote.Connect(t.Context(), grant.Invite); e == nil {
		t.Fatal("reused invite")
	}
	return r
}
func TestPrivateService(t *testing.T) {
	ctx := t.Context()
	dir := scratch(t)
	c, stop := testServer(t, dir)
	if e := Run(ctx, dir, ""); e == nil {
		t.Fatal("duplicate server")
	}
	if v, e := os.Stat(socket(dir)); e != nil || v.Mode().Perm() != 0600 {
		t.Fatal("socket permissions")
	}
	r := pair(t, c)
	key := r.Credential()
	r.Close()
	raw, e := os.ReadFile(filepath.Join(dir, "device.json"))
	if e != nil || bytes.Contains(raw, []byte(strings.Split(key, "|")[2])) {
		t.Fatal("bad grant")
	}
	stop()
	c, stop = testServer(t, dir)
	defer stop()
	r, e = remote.Reconnect(ctx, key)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	s, e := r.Watch(ctx, 0)
	if e != nil || len(s.Projects) != 0 {
		t.Fatal("reconnect", e)
	}
	if _, e = c.Sharing(ctx, "stop", ""); e != nil {
		t.Fatal(e)
	}
	if _, e = r.Watch(ctx, 0); e == nil {
		t.Fatal("grant still works")
	}
	if _, e = os.Stat(filepath.Join(dir, "device.json")); !os.IsNotExist(e) {
		t.Fatal("still persisted")
	}
}

func TestDaemonRestoresPairedTunnel(t *testing.T) {
	ctx := t.Context()
	dir := scratch(t)
	keyPath := filepath.Join(dir, "tmp_ed25519")
	if err := exec.Command("/usr/bin/ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", keyPath).Run(); err != nil {
		t.Fatal(err)
	}
	sshKey, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(keyPath)
	_ = os.Remove(keyPath + ".pub")

	privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(42),
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(24 * time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &privKey.PublicKey, privKey)
	if err != nil {
		t.Fatal(err)
	}
	privDER, err := x509.MarshalECPrivateKey(privKey)
	if err != nil {
		t.Fatal(err)
	}
	token := protocol.ID()
	sum := sha256.Sum256([]byte(token))
	endpoint := "li3lj74n7l34eu2sw4ulxg2yju.srv.us/connect/" + protocol.ID()
	grantData, err := json.Marshal(map[string]any{
		"Address":  "127.0.0.1:59999",
		"Cert":     der,
		"Private":  privDER,
		"Digest":   base64.RawURLEncoding.EncodeToString(sum[:]),
		"Tunnel":   true,
		"Endpoint": endpoint,
		"SSHKey":   sshKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "device.json"), grantData, 0600); err != nil {
		t.Fatal(err)
	}

	c, stop := testServer(t, dir)
	info, err := c.Sharing(ctx, "info", "")
	if err != nil {
		stop()
		t.Fatal(err)
	}
	if !info.Enabled || !info.Paired || !info.Tunnel || info.Address != "li3lj74n7l34eu2sw4ulxg2yju.srv.us" || info.Status == "" {
		stop()
		t.Fatalf("unexpected tunnel ShareInfo: %+v", info)
	}
	stop()

	// Restart daemon again (simulating another Mac reboot) and confirm tunnel state survives.
	c, stop = testServer(t, dir)
	defer stop()
	info, err = c.Sharing(ctx, "info", "")
	if err != nil || !info.Enabled || !info.Paired || !info.Tunnel || info.Address != "li3lj74n7l34eu2sw4ulxg2yju.srv.us" {
		t.Fatalf("tunnel ShareInfo lost after second restart: %+v err=%v", info, err)
	}
	if _, err := c.Sharing(ctx, "stop", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "device.json")); !os.IsNotExist(err) {
		t.Fatal("device.json not removed on stop")
	}
}
func issue(t *testing.T, b protocol.Controller, x protocol.Command) string {
	t.Helper()
	x.ID = protocol.ID()
	res, e := b.Do(t.Context(), x)
	if e != nil || res.Error != "" {
		t.Fatal(x.Op, e, res.Error)
	}
	return res.Session
}
func waitFor(t *testing.T, b protocol.Controller, ids ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 375*time.Second)
	defer cancel()
	var v uint64
	for {
		s, e := b.Watch(ctx, v)
		if e != nil {
			t.Fatal(e)
		}
		v = s.Version
		count := 0
		for _, p := range s.Projects {
			for _, ss := range p.Sessions {
				for _, id := range ids {
					if ss.ID != id {
						continue
					}
					switch ss.Status {
					case "completed":
						ok := false
						for _, m := range ss.Messages {
							if m.Kind == "assistant" && m.Text != "" {
								ok = true
							}
						}
						if !ok {
							t.Fatal("missing assistant response")
						}
						count++
					case "waiting", "offline", "failed", "interrupted":
						t.Fatalf("%s %s", ss.Tool, ss.Status)
					}
				}
			}
		}
		if count == len(ids) {
			return
		}
	}
}
func TestParallelLive(t *testing.T) {
	if os.Getenv("MYAGENTS_LIVE") != "1" {
		t.Skip("uses actual Claude Code and Codex")
	}
	ctx := t.Context()
	dir := scratch(t)
	c, stop := testServer(t, dir)
	defer func() { stop() }()
	a := newProject(t, dir, "alpha")
	b := newProject(t, dir, "beta")
	pa, pb := project(t, c, a), project(t, c, b)
	if project(t, c, a) != pa {
		t.Fatal("duplicate")
	}
	if _, e := c.Add(ctx, newProject(t, a, "nested")); e == nil {
		t.Fatal("overlap")
	}
	r := pair(t, c)
	key := r.Credential()
	r.Close()
	first := issue(t, c, protocol.Command{Epoch: pa, Op: "start", Tool: "codex", Text: "Reply only ALPHA_OK. Do not use any tools or access files."})
	second := issue(t, c, protocol.Command{Epoch: pb, Op: "start", Tool: "claude", Text: "Reply only BETA_OK. Do not use any tools or access files."})
	if e := c.Remove(ctx, pb); e == nil {
		t.Fatal("removed active project")
	}
	c.Close()
	r, e := remote.Reconnect(ctx, key)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	state, e := r.Watch(ctx, 0)
	if e != nil || len(state.Projects) != 2 {
		t.Fatal("wrong count", e)
	}
	for _, p := range state.Projects {
		if len(p.Sessions) == 0 {
			t.Fatal("missing session")
		}
		t.Log(p.Project, p.Sessions[0].Tool, p.Sessions[0].Status)
	}
	waitFor(t, r, first, second)
	t.Log("both live agents completed after desktop detach")
	stop()
	c, stop = testServer(t, dir)
	state, e = r.Watch(ctx, 0)
	if e != nil || len(state.Projects) != 2 {
		t.Fatal("restore", e)
	}
	if res, e := r.Do(ctx, protocol.Command{ID: protocol.ID(), Epoch: pa, Op: "refresh"}); e != nil || res.Error == "" {
		t.Fatal("stale epoch")
	}
	fresh := state.Projects[1].Epoch
	history, e := c.Discover(ctx, fresh)
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, x := range history {
		if x.ID == second && x.Tool == "claude" {
			found = true
		}
	}
	if !found {
		t.Fatal("offline session not listed")
	}
	id, e := c.Resume(ctx, fresh, second)
	if e != nil {
		t.Fatal(e)
	}
	state, e = r.Watch(ctx, 0)
	if e != nil || len(state.Projects[1].Sessions) == 0 || len(state.Projects[1].Sessions[0].Messages) < 2 {
		t.Fatal("history missing")
	}
	t.Log("restored both projects and phone grant, loaded Claude history")
	issue(t, r, protocol.Command{Epoch: fresh, Session: id, Op: "send", Text: "Reply only BETA_FOLLOWUP_OK. No tools."})
	waitFor(t, r, id)
	t.Log("remote follow-up completed")
	if e = c.Remove(ctx, fresh); e != nil {
		t.Fatal(e)
	}
}

func TestAntigravityLive(t *testing.T) {
	if os.Getenv("MYAGENTS_AGY_LIVE") != "1" {
		t.Skip("uses Antigravity credentials")
	}
	dir := scratch(t)
	path := newProject(t, dir, "orbit")
	c, stop := testServer(t, dir)
	defer func() { stop() }()
	epoch := project(t, c, path)
	id := issue(t, c, protocol.Command{Epoch: epoch, Op: "start", Tool: "antigravity", Text: "Reply only ORBIT_OK. Do not use any tools or read files."})
	if !strings.HasPrefix(id, "agy:") {
		t.Fatal("missing prefix")
	}
	waitFor(t, c, id)
	t.Log("received real ACP response")
	stop()
	c, stop = testServer(t, dir)
	epoch = project(t, c, path)
	list, e := c.Discover(t.Context(), epoch)
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, item := range list {
		if item.Tool == "antigravity" && item.ID == id {
			found = true
		}
	}
	if !found {
		t.Fatal("missing conversation")
	}
	restored, e := c.Resume(t.Context(), epoch, id)
	if e != nil || restored != id {
		t.Fatal("restore", e)
	}
	var s protocol.Snapshot
	for j := 0; j < 50; j++ {
		s, e = c.Watch(t.Context(), 0)
		if e == nil && len(s.Projects[0].Sessions) > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(s.Projects[0].Sessions) != 1 || len(s.Projects[0].Sessions[0].Messages) < 2 {
		t.Fatal("missing replay")
	}
	t.Log("restored matching session and transcript after restart")
	r := pair(t, c)
	defer r.Close()
	issue(t, r, protocol.Command{Epoch: epoch, Session: id, Op: "send", Text: "Reply only FOLLOWUP_OK. No files or tools."})
	waitFor(t, r, id)
	t.Log("remote ACP follow-up complete")
}
