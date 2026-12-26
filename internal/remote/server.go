//go:build !android && !ios

package remote

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"myagents/internal/protocol"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func Addresses() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		if n, ok := addr.(*net.IPNet); ok && allowedIP(n.IP) && !n.IP.IsLoopback() {
			out = append(out, n.IP.String())
		}
	}
	return out
}

type Server struct {
	mu                 sync.Mutex
	http               *http.Server
	control            protocol.Controller
	token, key, invite string
	image              []byte
	until, expires     time.Time
	closed             bool
	grant              string
	identity           identity
	tunnel             *tunnel
}

func Listen(ip string, control protocol.Controller) (*Server, error) {
	return ListenPersistent(ip, control, "")
}

type identity struct {
	Address       string
	Cert, Private []byte
	Digest        string
	Tunnel        bool   `json:",omitempty"`
	Endpoint      string `json:",omitempty"`
	SSHKey        []byte `json:",omitempty"`
}

func digest(v string) string {
	h := sha256.Sum256([]byte(v))
	return encoding.EncodeToString(h[:])
}

// Persist a grant only after a successful one-time pairing.
func ListenPersistent(ip string, control protocol.Controller, grant string) (*Server, error) {
	host := net.ParseIP(ip)
	if !allowedIP(host) {
		return nil, errors.New("仅支持指定的私网 IPv4 地址")
	}
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return nil, e
	}
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 126))
	if e != nil {
		return nil, e
	}
	now := time.Now()
	leaf := &x509.Certificate{SerialNumber: serial, NotBefore: now.Add(-5 * time.Minute), NotAfter: now.Add(365 * 24 * time.Hour), IPAddresses: []net.IP{host}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if e != nil {
		return nil, e
	}
	listener, e := net.Listen("tcp4", net.JoinHostPort(ip, "0"))
	if e != nil {
		return nil, e
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	priv, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		listener.Close()
		return nil, err
	}
	s := &Server{grant: grant, identity: identity{Address: listener.Addr().String(), Cert: der, Private: priv}, control: control, expires: leaf.NotAfter, until: now.Add(3 * time.Minute), token: protocol.ID()}
	for range 16 {
		s.token = protocol.ID()
		s.invite = fmt.Sprintf("myagents1|%s|%s|%s", listener.Addr(), s.token, encoding.EncodeToString(der))
		if image, err := testedImage(s.invite); err == nil {
			s.image = image
			break
		}
	}
	s.serve(listener, cert)
	return s, nil
}
func Restore(grant string, control protocol.Controller) (*Server, error) {
	b, err := os.ReadFile(grant)
	if err != nil {
		return nil, err
	}
	var who identity
	if json.Unmarshal(b, &who) != nil || len(who.Digest) != 43 {
		return nil, errors.New("无效的手机配对记录")
	}
	host, _, err := net.SplitHostPort(who.Address)
	ip := net.ParseIP(host)
	if err != nil || !allowedIP(ip) {
		return nil, errors.New("共享地址无效")
	}
	if who.Tunnel && (!ip.IsLoopback() || !quickRoute.MatchString(who.Endpoint) || len(who.SSHKey) == 0) {
		return nil, errors.New("外网配对记录无效")
	}
	leaf, err := x509.ParseCertificate(who.Cert)
	if err != nil || leaf.VerifyHostname(host) != nil || !time.Now().Before(leaf.NotAfter) {
		return nil, errors.New("配对已过期")
	}
	key, err := x509.ParseECPrivateKey(who.Private)
	if err != nil || !key.PublicKey.Equal(leaf.PublicKey) {
		return nil, errors.New("配对文件异常")
	}
	bindAddr := who.Address
	if who.Tunnel {
		bindAddr = "127.0.0.1:0"
	}
	listener, err := net.Listen("tcp4", bindAddr)
	if err != nil {
		return nil, err
	}
	who.Address = listener.Addr().String()
	s := &Server{grant: grant, control: control, key: who.Digest, identity: who, expires: leaf.NotAfter}
	if who.Tunnel {
		expectedHost, suffix, ok := strings.Cut(who.Endpoint, "/")
		if !ok {
			listener.Close()
			return nil, errors.New("外网路由记录无效")
		}
		t, err := restoreTunnel(context.Background(), s.Address(), "/"+suffix, filepath.Join(filepath.Dir(grant), "known_hosts"), who.SSHKey, expectedHost)
		if err != nil {
			listener.Close()
			return nil, err
		}
		s.tunnel = t
	}
	s.serve(listener, tls.Certificate{Certificate: [][]byte{who.Cert}, PrivateKey: key})
	return s, nil
}
func (s *Server) Address() string { return s.identity.Address }
func (s *Server) Status() string {
	if s.tunnel == nil {
		return ""
	}
	return s.tunnel.statusText()
}
func (s *Server) Endpoint() string {
	if s.tunnel != nil {
		if h := s.tunnel.hostName(); h != "" {
			return h
		}
	}
	return s.identity.Address
}
func (s *Server) save(digest string) error {
	if s.grant == "" {
		return nil
	}
	who := s.identity
	who.Digest = digest
	f, e := os.CreateTemp(filepath.Dir(s.grant), ".device-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(0600); e != nil {
		f.Close()
		return e
	}
	e = json.NewEncoder(f).Encode(who)
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), s.grant)
}
func (s *Server) serve(listener net.Listener, cert tls.Certificate) {
	s.http = &http.Server{Handler: s, ReadHeaderTimeout: 24 * time.Second, ReadTimeout: 32 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 35 * time.Second, MaxHeaderBytes: 4096}
	go func() {
		_ = s.http.Serve(tls.NewListener(listener, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}))
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
	}()
}
func (s *Server) Info() (invitation string, paired bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || time.Now().After(s.expires) || s.tunnel != nil && s.tunnel.life.Err() != nil {
		return "", false
	}
	if s.key != "" {
		return "", true
	}
	if s.token == "" || time.Now().After(s.until) {
		return "", false
	}
	return s.invite, false
}
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	s.key = ""
	s.token = ""
	s.invite = ""
	s.image = nil
	s.mu.Unlock()
	if s.tunnel != nil {
		s.tunnel.close()
	}
	_ = s.http.Close()
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" || r.Header.Get("Origin") != "" || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "invalid request", 400)
		return
	}
	s.mu.Lock()
	pair := r.URL.Path == "/pair"
	want := s.key
	if pair {
		want = digest(s.token)
		if time.Now().After(s.until) {
			want = ""
		}
	}
	given, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if pair && s.token == "" {
		want = ""
	}
	if !bearer || len(given) != 32 || s.closed || time.Now().After(s.expires) || want == "" || subtle.ConstantTimeCompare([]byte(want), []byte(digest(given))) != 1 {
		s.mu.Unlock()
		http.Error(w, "unauthorized", 401)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	if pair {
		reply := protocol.ID()
		if err := s.save(digest(reply)); err != nil {
			s.mu.Unlock()
			http.Error(w, "pairing unavailable", 503)
			return
		}
		s.token = ""
		s.invite = ""
		s.image = nil
		s.key = digest(reply)
		s.mu.Unlock()
		_ = enc.Encode(map[string]string{"Key": reply})
		return
	}
	s.mu.Unlock()
	body := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	body.DisallowUnknownFields()
	switch r.URL.Path {
	case "/v1/watch":
		var v uint64
		if body.Decode(&v) != nil {
			http.Error(w, "bad input", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 16*time.Second)
		defer cancel()
		state, e := s.control.Watch(ctx, v)
		if e != nil && !errors.Is(e, context.DeadlineExceeded) {
			http.Error(w, "closed", 503)
			return
		}
		_ = enc.Encode(state)
	case "/v1/do":
		var cmd protocol.Command
		if body.Decode(&cmd) != nil {
			http.Error(w, "bad input", 400)
			return
		}
		res, e := s.control.Do(r.Context(), cmd)
		if e != nil {
			res.Error = e.Error()
		}
		_ = enc.Encode(res)
	default:
		http.NotFound(w, r)
	}
}
