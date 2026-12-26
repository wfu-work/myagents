// Package remote carries the same task API over HTTPS over private IPs or a pinned TLS stream inside WSS.
package remote

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/coder/websocket"
	"io"
	"myagents/internal/protocol"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Remote struct {
	client                    *http.Client
	address, key, cert, route string
}

var encoding = base64.RawURLEncoding
var ErrDenied = errors.New("配对失效或已被撤销，请在电脑上重新开启共享")

func Connect(ctx context.Context, invitation string) (*Remote, error) {
	return connect(ctx, invitation, false)
}
func Reconnect(ctx context.Context, saved string) (*Remote, error) { return connect(ctx, saved, true) }
func (c *Remote) Credential() string {
	return "device1|" + strings.TrimPrefix(c.address, "https://") + "|" + c.key + "|" + c.cert + c.route
}

// Tailscale IPv4 assignments live in the shared address space.
func MeshIP(ip net.IP) bool {
	b := ip.To4()
	return b != nil && b[0] == 100 && b[1] >= 64 && b[1] <= 127
}
func allowedIP(ip net.IP) bool {
	return ip.To4() != nil && (ip.IsPrivate() || ip.IsLoopback() || MeshIP(ip))
}

var quickRoute = regexp.MustCompile("^[a-z0-9-]{1,63}(([.]app)?[.]lhr[.]life|[.]srv[.]us)/connect/[A-Za-z0-9_-]{32}$")
var testOuterClient func() (string, *http.Client)

func tunnelDial(endpoint string, outer *http.Client) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, 28*time.Second)
		defer cancel()
		ws, response, err := websocket.Dial(ctx, "wss://"+endpoint, &websocket.DialOptions{HTTPClient: outer})
		if err != nil {
			if response != nil {
				return nil, fmt.Errorf("外网中继拒绝连接 (%d)", response.StatusCode)
			}
			return nil, errors.New("外网通道暂不可达，检查网络或在 Mac 上重新开启")
		}
		// A transport's dial context ends as soon as the connection is pooled.
		stream := websocket.NetConn(context.Background(), ws, websocket.MessageBinary)
		ws.SetReadLimit(1 << 20)
		return stream, nil
	}
}
func connect(ctx context.Context, invitation string, saved bool) (*Remote, error) {
	tag := "myagents1"
	if saved {
		tag = "device1"
	}
	invitation = strings.TrimSpace(invitation)
	parts := strings.Split(strings.TrimSpace(invitation), "|")
	invalid := errors.New("配对内容无效，请重新扫码")
	var route string
	if len(parts) == 5 && quickRoute.MatchString(parts[4]) {
		route = "|" + parts[4]
		parts = parts[:4]
	}
	if len(parts) != 4 || parts[0] != tag || len(parts[2]) != 32 || len(invitation) > 2048 {
		return nil, invalid
	}
	host, port, e := net.SplitHostPort(parts[1])
	ip := net.ParseIP(host)
	num, er := strconv.Atoi(port)
	if e != nil || er != nil || num <= 0 || num > 65535 || !allowedIP(ip) || route != "" && !ip.IsLoopback() {
		return nil, invalid
	}
	raw, e := encoding.DecodeString(parts[3])
	if e != nil {
		return nil, invalid
	}
	cert, e := x509.ParseCertificate(raw)
	if e != nil || cert.VerifyHostname(host) != nil {
		return nil, invalid
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}, MaxIdleConnsPerHost: 3, TLSHandshakeTimeout: 6 * time.Second, DialContext: (&net.Dialer{Timeout: 6 * time.Second}).DialContext}
	c := &Remote{address: "https://" + parts[1], key: parts[2], client: &http.Client{Transport: transport, Timeout: 46 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("拒绝重定向") }}}
	c.cert = parts[3]
	c.route = route
	if route != "" {
		dialEndpoint := route[1:]
		outer := &http.Client{CheckRedirect: c.client.CheckRedirect}
		if testOuterClient != nil {
			dialEndpoint, outer = testOuterClient()
		}
		c.client.Timeout = 75 * time.Second
		transport.TLSHandshakeTimeout = 24 * time.Second
		transport.DialContext = tunnelDial(dialEndpoint, outer)
	}
	if saved {
		return c, nil
	}
	var reply struct{ Key string }
	if e := c.call(ctx, "/pair", nil, &reply); e != nil {
		c.Close()
		return nil, e
	}
	if reply.Key == "" {
		c.Close()
		return nil, invalid
	}
	c.key = reply.Key
	return c, nil
}
func (c *Remote) Close() { c.client.CloseIdleConnections() }
func (c *Remote) call(ctx context.Context, path string, payload, out any) error {
	data, e := json.Marshal(payload)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", c.address+path, bytes.NewReader(data))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	res, e := c.client.Do(req)
	if e != nil {
		c.client.CloseIdleConnections()
		return fmt.Errorf("无法连接电脑，请检查网络及共享状态: %w", e)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return ErrDenied
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("电脑返回 %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 128<<20)).Decode(out)
}
func (c *Remote) Watch(ctx context.Context, version uint64) (protocol.Snapshot, error) {
	for {
		var s protocol.Snapshot
		e := c.call(ctx, "/v1/watch", version, &s)
		if e != nil || s.Version != 0 {
			return s, e
		}
	}
}
func (c *Remote) Do(ctx context.Context, cmd protocol.Command) (protocol.Result, error) {
	var r protocol.Result
	err := c.call(ctx, "/v1/do", cmd, &r)
	return r, err
}
