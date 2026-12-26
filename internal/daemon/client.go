//go:build !ios && !android

package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"net"
	"net/http"
	"time"
)

type Client struct{ client *http.Client }

func Dial(dir string) *Client {
	t := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "unix", socket(dir))
	}}
	return &Client{&http.Client{Transport: t, Timeout: 75 * time.Second}}
}
func (c *Client) Close() { c.client.CloseIdleConnections() }
func (c *Client) call(ctx context.Context, path string, x request) (response, error) {
	var y response
	data, e := json.Marshal(x)
	if e != nil {
		return y, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", "http://localhost/"+path, bytes.NewReader(data))
	if e != nil {
		return y, e
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := c.client.Do(req)
	if e != nil {
		return y, errors.New("无法连接 MyAgents 后台，请先运行安装服务脚本")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return y, errors.New("后台请求失败")
	}
	if e = json.NewDecoder(res.Body).Decode(&y); e != nil {
		return y, e
	}
	if y.Error != "" {
		return y, errors.New(y.Error)
	}
	return y, nil
}
func (c *Client) Watch(ctx context.Context, v uint64) (protocol.Snapshot, error) {
	for {
		y, e := c.call(ctx, "watch", request{Version: v})
		if e != nil {
			return protocol.Snapshot{}, e
		}
		if y.State != nil && y.State.Version != 0 {
			return *y.State, nil
		}
	}
}
func (c *Client) Do(ctx context.Context, x protocol.Command) (protocol.Result, error) {
	y, e := c.call(ctx, "do", request{Command: x})
	if e != nil {
		return protocol.Result{}, e
	}
	return *y.Result, nil
}
func (c *Client) Add(ctx context.Context, path string) (string, error) {
	y, e := c.call(ctx, "add", request{Path: path})
	return y.ID, e
}
func (c *Client) Remove(ctx context.Context, id string) error {
	_, e := c.call(ctx, "remove", request{Epoch: id})
	return e
}
func (c *Client) Discover(ctx context.Context, id string) ([]agent.Thread, error) {
	y, e := c.call(ctx, "discover", request{Epoch: id})
	return y.Threads, e
}
func (c *Client) Resume(ctx context.Context, id, thread string) (string, error) {
	y, e := c.call(ctx, "resume", request{Epoch: id, Thread: thread})
	return y.ID, e
}
func (c *Client) Sharing(ctx context.Context, action, ip string) (protocol.ShareInfo, error) {
	y, e := c.call(ctx, "share", request{Action: action, IP: ip})
	if e != nil {
		return protocol.ShareInfo{}, e
	}
	return *y.Share, nil
}
