//go:build !android && !ios

package remote

import (
	"context"
	"io"
	"myagents/internal/protocol"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type isolated struct{}

func (isolated) Watch(context.Context, uint64) (protocol.Snapshot, error) {
	return protocol.Snapshot{Version: 1, Project: "network-test"}, nil
}
func (isolated) Do(context.Context, protocol.Command) (protocol.Result, error) {
	return protocol.Result{Session: "loopback-ok"}, nil
}
func TestNestedTLS(t *testing.T) {
	if !MeshIP(net.ParseIP("100.64.0.5")) || MeshIP(net.ParseIP("100.128.0.1")) {
		t.Fatal("mesh bounds")
	}
	s, e := Listen("127.0.0.1", isolated{})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	relay := newTunnel(t.Context(), s.Address())
	defer relay.close()
	ts := httptest.NewTLSServer(relay)
	defer ts.Close()
	code, _ := s.Info()
	r, e := Connect(t.Context(), code)
	if e != nil {
		t.Fatal(e)
	}
	stored := r.Credential() + "|fixture.app.lhr.life" + relay.route
	r.Close()
	r, e = Reconnect(t.Context(), stored)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if stored != r.Credential() {
		t.Fatal("lost route")
	}
	tr := r.client.Transport.(*http.Transport)
	tr.DialContext = tunnelDial(strings.TrimPrefix(ts.URL, "https://")+relay.route, ts.Client())
	state, e := r.Watch(t.Context(), 0)
	if e != nil || state.Project != "network-test" {
		t.Fatal(e)
	}
	result, e := r.Do(t.Context(), protocol.Command{Op: "refresh"})
	if e != nil || result.Session != "loopback-ok" {
		t.Fatal(e)
	}
	other, e := Listen("127.0.0.1", isolated{})
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	code2, _ := other.Info()
	fields := strings.Split(code2, "|")
	bad := strings.Split(stored, "|")
	bad[3] = fields[3]
	wrong, e := Reconnect(t.Context(), strings.Join(bad, "|"))
	if e != nil {
		t.Fatal(e)
	}
	defer wrong.Close()
	wrong.client.Transport.(*http.Transport).DialContext = tr.DialContext
	if _, e := wrong.Watch(t.Context(), 0); e == nil {
		t.Fatal("accepted another certificate")
	}
	if _, e := Reconnect(t.Context(), strings.Replace(stored, "fixture.app.lhr.life", "public.invalid", 1)); e == nil {
		t.Fatal("untrusted relay")
	}
}

func TestOpenSSHEd25519KeyValid(t *testing.T) {
	pemBytes, err := generateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, pemBytes, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/usr/bin/ssh-keygen", "-y", "-f", keyPath).CombinedOutput()
	if err != nil || !strings.HasPrefix(string(out), "ssh-ed25519 ") {
		t.Fatalf("ssh-keygen rejected key: %v (%s)", err, string(out))
	}
}

func proxyToLocalRelay(t *testing.T, currentTarget *atomic.Value) *httptest.Server {
	t.Helper()
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr, _ := currentTarget.Load().(string)
		if addr == "" {
			http.Error(w, "tunnel offline", http.StatusBadGateway)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", 500)
			return
		}
		up, err := net.DialTimeout("tcp4", addr, 2*time.Second)
		if err != nil {
			http.Error(w, "upstream down", http.StatusBadGateway)
			return
		}
		clientConn, buf, err := hj.Hijack()
		if err != nil {
			up.Close()
			return
		}
		defer clientConn.Close()
		defer up.Close()
		if err := r.Write(up); err != nil {
			return
		}
		if buf.Reader.Buffered() > 0 {
			pre := make([]byte, buf.Reader.Buffered())
			_, _ = buf.Read(pre)
			_, _ = up.Write(pre)
		}
		done := make(chan struct{}, 2)
		go func() { _, _ = io.Copy(up, clientConn); done <- struct{}{} }()
		go func() { _, _ = io.Copy(clientConn, up); done <- struct{}{} }()
		<-done
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestTunnelSupervisorAndRebootRestore(t *testing.T) {
	var upstream atomic.Value
	var runs atomic.Int32
	dropCh := make(chan struct{}, 1)

	edge := proxyToLocalRelay(t, &upstream)
	const fixedHost = "li3lj74n7l34eu2sw4ulxg2yju.srv.us"

	prevRun := relayRun
	prevBackoff := tunnelRetryDelay
	tunnelRetryDelay = func(int) time.Duration { return 25 * time.Millisecond }
	relayRun = func(ctx context.Context, localAddr, keyPath, knownPath string, onHost func(string) bool) error {
		st, err := os.Stat(keyPath)
		if err != nil || st.Mode().Perm() != 0600 {
			t.Errorf("expected 0600 key file, got err=%v", err)
			return err
		}
		runs.Add(1)
		upstream.Store(localAddr)
		defer upstream.Store("")
		if !onHost(fixedHost) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-dropCh:
			return io.EOF
		}
	}
	t.Cleanup(func() {
		relayRun = prevRun
		tunnelRetryDelay = prevBackoff
	})

	dir := t.TempDir()
	grant := filepath.Join(dir, "device.json")
	known := filepath.Join(dir, "known_hosts")

	s, err := ListenTunnel(t.Context(), isolated{}, grant, known)
	if err != nil {
		t.Fatal(err)
	}
	invite, paired := s.Info()
	if paired || !strings.Contains(invite, "|"+fixedHost+"/connect/") {
		t.Fatalf("unexpected invite: paired=%v invite=%q", paired, invite)
	}

	hookRemote := func(r *Remote) {
		_, routePath, _ := strings.Cut(fixedHost, "/")
		_ = routePath
		parts := strings.Split(r.Credential(), "|")
		routeSuffix := strings.TrimPrefix(parts[4], fixedHost)
		tr := r.client.Transport.(*http.Transport)
		tr.DialContext = tunnelDial(strings.TrimPrefix(edge.URL, "https://")+routeSuffix, edge.Client())
	}

	// Perform initial pairing through custom dialer targeting our TLS edge proxy.
	// First verify Reconnect/Connect format and "/pair" persistence:
	rawInviteParts := strings.Split(invite, "|")
	routeSuffix := strings.TrimPrefix(rawInviteParts[4], fixedHost)
	prevOuter := testOuterClient
	testOuterClient = func() (string, *http.Client) {
		return strings.TrimPrefix(edge.URL, "https://") + routeSuffix, edge.Client()
	}
	t.Cleanup(func() { testOuterClient = prevOuter })

	r, err := Connect(t.Context(), invite)
	if err != nil {
		s.Close()
		t.Fatal("initial pair failed:", err)
	}
	savedCred := r.Credential()
	if st, err := os.Stat(grant); err != nil || st.Mode().Perm() != 0600 {
		s.Close()
		t.Fatalf("device.json missing or wrong perm: %v", err)
	}
	_, paired = s.Info()
	if !paired || !s.Tunneled() {
		s.Close()
		t.Fatalf("expected paired tunneled server")
	}

	// 1. Simulate sudden SSH relay disconnect mid-session: supervisor must auto-reconnect without breaking pairing.
	dropCh <- struct{}{}
	deadline := time.Now().Add(3 * time.Second)
	for runs.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if runs.Load() < 2 {
		s.Close()
		t.Fatalf("supervisor did not reconnect after SSH drop: runs=%d", runs.Load())
	}
	snap, err := r.Watch(t.Context(), 0)
	if err != nil || snap.Project != "network-test" {
		s.Close()
		t.Fatalf("watch after SSH drop failed: %v", err)
	}
	r.Close()

	// 2. Simulate full Mac reboot: shut down original server completely, then Restore from device.json alone!
	oldAddr := s.Address()
	s.Close()

	restored, err := Restore(grant, isolated{})
	if err != nil {
		t.Fatal("Restore after reboot failed:", err)
	}
	defer restored.Close()
	if !restored.Tunneled() {
		t.Fatal("restored server lost tunnel flag")
	}
	_, paired = restored.Info()
	if !paired {
		t.Fatal("restored server should immediately report paired")
	}
	_ = oldAddr

	// Wait briefly for async supervisor on restored server to register upstream.
	deadline = time.Now().Add(3 * time.Second)
	for upstream.Load() == "" && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}

	// Phone reconnects using ONLY the originally saved credential (zero QR re-scan!).
	r2, err := Reconnect(t.Context(), savedCred)
	if err != nil {
		t.Fatal("Reconnect failed:", err)
	}
	defer r2.Close()
	hookRemote(r2)
	snap, err = r2.Watch(t.Context(), 0)
	if err != nil || snap.Project != "network-test" {
		t.Fatalf("Watch after simulated Mac reboot failed: %v", err)
	}
	res, err := r2.Do(t.Context(), protocol.Command{Op: "refresh"})
	if err != nil || res.Session != "loopback-ok" {
		t.Fatalf("Do after simulated Mac reboot failed: %v", err)
	}
}

func TestExternalLive(t *testing.T) {
	bin := os.Getenv("MYAGENTS_TUNNEL_TEST")
	if bin == "" {
		t.Skip("isolated opt-in external check")
	}
	dir := t.TempDir()
	grant := filepath.Join(dir, "device.json")
	known := filepath.Join(dir, "known hosts")
	s, e := ListenTunnel(t.Context(), isolated{}, grant, known)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	code, _ := s.Info()
	if len(s.Image()) == 0 {
		t.Error("no QR")
	}
	var r *Remote
	for range 3 {
		ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
		r, e = Connect(ctx, code)
		cancel()
		if e == nil {
			break
		}
		t.Log(e)
		time.Sleep(2 * time.Second)
	}
	if e != nil {
		t.Fatal(e)
	}
	saved := r.Credential()
	r.Close()
	r, e = Reconnect(t.Context(), saved)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	state, e := r.Watch(t.Context(), 0)
	if e != nil || state.Project != "network-test" {
		t.Fatal(e)
	}
	result, e := r.Do(t.Context(), protocol.Command{Op: "refresh"})
	if e != nil || result.Session != "loopback-ok" {
		t.Fatal(e)
	}
	r.Close()
	s.Close()

	// Simulate full Mac reboot over live public srv.us tunnel!
	restored, e := Restore(grant, isolated{})
	if e != nil {
		t.Fatal("live restore:", e)
	}
	defer restored.Close()
	var r2 *Remote
	for range 12 {
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		r2, e = Reconnect(ctx, saved)
		if e == nil {
			state, e = r2.Watch(ctx, 0)
		}
		cancel()
		if e == nil && state.Project == "network-test" {
			break
		}
		if r2 != nil {
			r2.Close()
		}
		time.Sleep(2 * time.Second)
	}
	if e != nil {
		t.Fatal("live reconnect after simulated reboot failed:", e)
	}
	defer r2.Close()
	t.Log("paired, survived full server restart, and reconnected through deterministic public WSS and inner TLS")
}
