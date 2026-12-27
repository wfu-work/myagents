package ui

import (
	"context"
	"errors"
	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"myagents/internal/remote"
	"os"
	"reflect"
	"strings"
	"time"
)

type controller interface {
	protocol.Controller
	Close()
}
type localController interface {
	controller
	Add(context.Context, string) (string, error)
	Remove(context.Context, string) error
	Discover(context.Context, string) ([]agent.Thread, error)
	Resume(context.Context, string, string) (string, error)
	Sharing(context.Context, string, string) (protocol.ShareInfo, error)
}
type route struct {
	page, sel, path, revision, epoch, tool, remove string
	line                                           int
	detail, dark, compact, confirm                 bool
}
type app struct {
	onDesktop                                 bool
	dial                                      context.Context
	cancelDial                                context.CancelFunc
	localDrafts                               map[string]*c.Signal[string]
	localSelected                             map[string]string
	recent                                    *c.Signal[[]string]
	notifyCfg                                 *c.Signal[notifyConfig]
	tunneling, waitingReconnect               *c.Signal[bool]
	syncHandle                                *c.DataSync
	manualDisconnect                          bool
	nextAlert                                 string
	members                                   *c.Signal[string]
	all                                       *c.Signal[*protocol.Snapshot]
	shareInfo                                 *c.Signal[*protocol.ShareInfo]
	secrets                                   c.Secrets
	remembered                                *c.Signal[bool]
	selected                                  map[string]string
	switching                                 string
	manifest                                  *c.Signal[uint64]
	cx                                        *c.Scope
	ctx                                       context.Context
	cancel                                    context.CancelFunc
	backend                                   controller
	local                                     localController
	shareSeq                                  uint64
	nav                                       *c.Signal[route]
	snap                                      *c.Signal[*protocol.Snapshot]
	notice, connection, search, address, path *c.Signal[string]
	busy                                      *c.Signal[bool]
	drafts                                    map[string]*c.Signal[string]
	imports                                   *c.Signal[*[]agent.Thread]
}
type desk struct {
	*app
	palette
	r           route
	width       pts
	small, dark bool
	titleBar    c.Edges
}

func Root(cx *c.Scope) node { return root(cx, desktop) }

func root(cx *c.Scope, onDesktop bool) node {
	sig := func() *c.Signal[string] { return c.NewSignal(cx, "") }
	a := &app{
		onDesktop:        onDesktop,
		recent:           c.NewSignalFunc(cx, loadRecent(cx.Storage()), nil),
		cx:               cx,
		notifyCfg:        c.NewSignal(cx, loadNotifyConfig(cx.Storage())),
		tunneling:        c.NewSignal(cx, false),
		waitingReconnect: c.NewSignal(cx, false),
		members:          sig(),
		all:              c.NewSignal(cx, &protocol.Snapshot{}),
		shareInfo:        c.NewSignal(cx, &protocol.ShareInfo{}),
		secrets:          cx.Secrets(),
		remembered:       c.NewSignal(cx, false),
		selected:         map[string]string{},
		manifest:         c.NewSignal(cx, uint64(0)),
		nav:              c.NewSignal(cx, route{}),
		snap:             c.NewSignal(cx, &protocol.Snapshot{}),
		search:           sig(),
		address:          sig(),
		path:             sig(),
		notice:           sig(),
		connection:       sig(),
		busy:             c.NewSignal(cx, false),
		drafts:           map[string]*c.Signal[string]{},
		imports:          c.NewSignal(cx, &[]agent.Thread{}),
	}
	cx.Cleanup(a.close)
	a.secrets.Accessible = c.SecretAfterFirstUnlockThisDeviceOnly
	a.setupNotifications()
	go func() {
		_, ok, err := loadDeviceSecret(a.secrets)
		if ok && err == nil {
			a.cx.Post(func() {
				a.remembered.Set(true)
				if !onDesktop && os.Getenv("MYAGENTS_TEST_INVITE") == "" && !a.manualDisconnect && a.backend == nil {
					a.begin("__saved__", true)
				}
			})
		}
	}()
	if onDesktop {
		a.startLocal()
	}
	return c.Dynamic(func(x *c.Scope) node {
		r := a.nav.Get()
		w := x.Env().Window()
		safe := x.Env().SafeArea()
		p := theme(r.dark)
		if r.dark {
			p.blue = c.RGB(0x80afff)
			p.tint = c.RGB(0x26374e)
		} else {
			p.shell = c.RGB(0xeff1f5)
			p.line = c.RGB(0xdce0e7)
			p.card = c.RGB(0xf6f7fa)
			p.fg = c.RGB(0x1c2330)
			p.mid = c.RGB(0x525e70)
			p.soft = c.RGB(0x687489)
			p.active = c.RGB(0xe1e6ee)
			p.tint = c.RGB(0xeaf2ff)
			p.blue = c.RGB(0x1969dc)
			p.good = c.RGB(0x168160)
		}
		d := desk{a, p, r, w.Width, w.Width < 760, r.dark, x.Env().TitleBar()}
		background := p.shell
		if d.small && r.page != "" {
			background = p.sheet
		}
		if !onDesktop {
			foreground := c.StatusBarDark
			if r.dark {
				foreground = c.StatusBarLight
			}
			x.SetStatusBar(c.StatusBarSetting{Foreground: foreground})
		}
		root := css{Width: c.Pct(100), Height: c.Pct(100), Background: background, Language: "zh-Hans", Padding: safe}
		return c.View{Style: root, StyleFunc: func() css {
			pad := safe
			pad.Bottom = max(safe.Bottom, x.Env().KeyboardHeight())
			return css{Padding: pad}
		}, Children: []node{d.banner(), d.screen()}}
	})
}
func (a *app) close() {
	a.stopDial()
	a.stopWatching()
}
func (a *app) stopDial() {
	if a.cancelDial != nil {
		a.cancelDial()
		a.dial, a.cancelDial = nil, nil
	}
}
func (a *app) stopWatching() {
	liveConnected.Store(false)
	if a.syncHandle != nil {
		a.syncHandle.Stop()
		a.syncHandle = nil
	}
	if a.cancel != nil {
		a.cancel()
	}
	if a.backend != nil {
		a.backend.Close()
		a.backend = nil
		a.local = nil
	}
}
func (a *app) cancelPendingConnect() {
	a.manualDisconnect = true
	a.stopDial()
	a.busy.Set(false)
	a.waitingReconnect.Set(false)
	a.connection.Set("")
	a.notice.Set("")
}
func (a *app) startLocal() {
	r := a.nav.GetUntracked()
	a.nav.Set(route{page: "startup", dark: r.dark, compact: r.compact})
	a.begin("", false)
}
func (a *app) disconnect() {
	a.manualDisconnect = true
	a.stopDial()
	a.resetWorkspace()
	if a.onDesktop {
		a.startLocal()
	} else {
		a.nav.Set(route{dark: a.nav.GetUntracked().dark})
	}
}

// Switch controllers only after the new host has returned a snapshot. A
// failed or cancelled pairing must leave the local workspace intact.
func (a *app) resetWorkspace() {
	if a.local != nil {
		a.localDrafts, a.localSelected = a.drafts, a.selected
	}
	a.stopWatching()
	a.ctx = nil
	a.snap.Set(&protocol.Snapshot{})
	a.members.Set("")
	a.all.Set(&protocol.Snapshot{})
	a.selected = map[string]string{}
	a.switching = ""
	a.manifest.Set(0)
	a.connection.Set("")
	a.notice.Set("")
	a.busy.Set(false)
	a.waitingReconnect.Set(false)
	a.search.Set("")
	a.shareInfo.Set(&protocol.ShareInfo{})
	a.tunneling.Set(false)
	a.address.Set("")
	a.path.Set("")
	a.imports.Set(&[]agent.Thread{})
	a.drafts = map[string]*c.Signal[string]{}
}
func (a *app) draft(key string) *c.Signal[string] {
	return a.projectDraft(a.snap.GetUntracked().Epoch, key)
}
func (a *app) projectDraft(id, key string) *c.Signal[string] {
	key = id + "/" + key
	if a.drafts[key] == nil {
		a.drafts[key] = c.NewSignal(a.cx, "")
	}
	return a.drafts[key]
}
func (a *app) dialFailed(ctx context.Context, err error) {
	a.cx.Post(func() {
		if a.dial != ctx {
			return
		}
		a.stopDial()
		a.busy.Set(false)
		a.waitingReconnect.Set(false)
		a.connection.Set("")
		a.notice.Set(err.Error())
	})
}
func (a *app) begin(value string, isRemote bool) {
	if a.busy.GetUntracked() || a.dial != nil || (a.backend != nil && !(isRemote && a.local != nil)) {
		return
	}
	isSaved := isRemote && value == "__saved__"
	ctx, cancel := context.WithCancel(context.Background())
	a.dial, a.cancelDial = ctx, cancel
	a.notice.Set("")
	if isSaved {
		a.waitingReconnect.Set(true)
		a.connection.Set("正在连接已配对的电脑…")
	} else {
		a.busy.Set(true)
	}
	go func() {
		var b controller
		var e error
		var credential string
		if isRemote {
			var peer *remote.Remote
			if isSaved {
				var saved string
				var ok bool
				saved, ok, e = loadDeviceSecret(a.secrets)
				if e == nil && !ok {
					e = errors.New("未找到已保存的配对记录，请重新扫码")
				}
				if e == nil {
					peer, e = remote.Reconnect(ctx, saved)
				}
			} else {
				peer, e = remote.Connect(ctx, strings.TrimSpace(value))
				if e == nil {
					credential = peer.Credential()
				}
			}
			b = peer
		} else {
			b, e = openLocal()
		}
		if e != nil {
			a.dialFailed(ctx, e)
			return
		}
		var state protocol.Snapshot
		attempt := 0
		for {
			state, e = b.Watch(ctx, 0)
			if e == nil || ctx.Err() != nil || !isSaved || errors.Is(e, remote.ErrDenied) {
				break
			}
			attempt++
			a.cx.Post(func() {
				if a.dial == ctx {
					a.connection.Set("电脑离线或正在重启，正在自动等待重连…")
				}
			})
			delay := 400 * time.Millisecond
			if attempt > 4 {
				delay = 1500 * time.Millisecond
			}
			select {
			case <-ctx.Done():
			case <-time.After(delay):
			}
		}
		if e != nil {
			b.Close()
			a.dialFailed(ctx, e)
			return
		}
		if ctx.Err() != nil {
			b.Close()
			return
		}
		a.cx.Post(func() {
			if a.dial != ctx || ctx.Err() != nil {
				b.Close()
				return
			}
			a.dial, a.cancelDial = nil, nil
			if a.backend != nil {
				a.resetWorkspace()
			}
			a.ctx, a.cancel = ctx, cancel
			if isRemote && !isSaved {
				resetAlertCursor(a.cx.Storage())
			}
			a.manualDisconnect = false
			a.backend = b
			a.local, _ = b.(localController)
			if a.local == nil {
				liveConnected.Store(true)
			}
			a.busy.Set(false)
			a.waitingReconnect.Set(false)
			a.connection.Set("")
			a.address.Set("")
			a.path.Set("")
			if a.local != nil {
				envStart(a)
				if a.localDrafts != nil {
					a.drafts, a.selected = a.localDrafts, a.localSelected
					a.localDrafts, a.localSelected = nil, nil
				}
				if last, ok := a.cx.Storage().GetItem(lastProjectKey); ok && projectBy(&state, last) != nil {
					a.switching = last
				}
			}
			a.update(&state, true)
			a.syncAndroidKeepAlive(a.notifyCfg.GetUntracked())
			if a.nextAlert != "" {
				a.openAlert(a.nextAlert)
				a.nextAlert = ""
			}
			if credential != "" && saveDeviceSecret(a.secrets, credential) != nil {
				a.notice.Set("系统安全存储不可用，下次需要重新配对")
			} else if isRemote {
				a.remembered.Set(true)
			}
			if a.local != nil {
				a.monitorSharing(ctx)
			}
			go a.watch(ctx, b, state.Version, a.local != nil)
		})
	}()
}
func (a *app) watch(ctx context.Context, b controller, v uint64, isLocal bool) {
	for ctx.Err() == nil {
		next, e := b.Watch(ctx, v)
		if ctx.Err() != nil {
			return
		}
		if e != nil {
			if !isLocal {
				liveConnected.Store(false)
				if errors.Is(e, remote.ErrDenied) {
					a.cx.Post(func() {
						if a.ctx == ctx {
							a.disconnect()
							a.notice.Set(e.Error())
						}
					})
					return
				}
			}
			v = 0
			a.cx.Post(func() {
				if a.ctx == ctx {
					if isLocal {
						a.connection.Set("正在重新连接后台服务…")
					} else {
						a.connection.Set("电脑连接中断或正在重启，正在自动重连…")
					}
				}
			})
			select {
			case <-ctx.Done():
				return
			case <-time.After(1500 * time.Millisecond):
			}
			continue
		}
		if !isLocal {
			liveConnected.Store(true)
		}
		v = next.Version
		a.cx.Post(func() {
			if a.ctx != ctx {
				return
			}
			a.connection.Set("")
			a.update(&next, false)
		})
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return
		}
	}
}

const deviceKey = "myagents.device.v1"

func projectBy(h *protocol.Snapshot, id string) *protocol.Snapshot {
	for j := range h.Projects {
		if h.Projects[j].Epoch == id {
			return &h.Projects[j]
		}
	}
	return nil
}
func (a *app) update(h *protocol.Snapshot, initial bool) {
	if h.Epoch != "" {
		h = &protocol.Snapshot{Version: h.Version, Projects: []protocol.Snapshot{*h}}
	}
	a.all.Set(h)
	cfg := a.notifyCfg.GetUntracked()
	a.syncBadge(h, cfg)
	if cfg.Enabled {
		if initial && a.local != nil {
			seedAlertCursor(a.cx.Storage(), h)
		} else {
			for _, n := range collectNewAlerts(a.cx.Storage(), h, cfg) {
				_ = a.cx.ShowNotification(n, nil)
			}
		}
	}
	var members strings.Builder
	for _, p := range h.Projects {
		members.WriteString(p.Epoch)
		for _, s := range p.Sessions {
			members.WriteString("/" + s.ID)
		}
	}
	a.members.Set(members.String())
	old := a.snap.GetUntracked()
	p := projectBy(h, old.Epoch)
	if a.switching != "" && projectBy(h, a.switching) != nil {
		a.selectProject(a.switching, "work", "")
		return
	}
	if p == nil {
		if len(h.Projects) > 0 {
			a.selectProject(h.Projects[0].Epoch, "work", "")
		} else if old.Epoch != "" || initial {
			a.selectProject("", "work", "")
		}
		return
	}
	if old.Version == p.Version {
		return
	}
	if !reflect.DeepEqual(old.Files, p.Files) {
		a.manifest.Set(p.Version)
	}
	a.snap.Set(p)
	r := a.nav.GetUntracked()
	if r.sel == "" && len(p.Sessions) > 0 {
		r.sel = p.Sessions[0].ID
		a.nav.Set(r)
	}
}
func (a *app) selectProject(id, page, session string) {
	s := projectBy(a.all.GetUntracked(), id)
	if s == nil {
		if id != "" {
			a.notice.Set("项目已经关闭")
			return
		}
		host := a.all.GetUntracked()
		s = &protocol.Snapshot{Machine: host.Machine, Tools: host.Tools}
	}
	r := a.nav.GetUntracked()
	if r.page == "connect" && a.dial != nil {
		a.cancelPendingConnect()
		a.address.Set("")
	}
	if r.epoch != "" && projectBy(a.all.GetUntracked(), r.epoch) != nil {
		a.selected[r.epoch] = r.sel
	}
	a.switching = ""
	if a.local != nil && id != "" {
		_ = a.cx.Storage().SetItem(lastProjectKey, id)
	}
	a.snap.Set(s)
	a.manifest.Set(s.Version)
	a.search.Set("")
	a.notice.Set("")
	chosen := session
	if chosen == "" {
		chosen = a.selected[id]
	}
	if get(s, chosen) == nil && len(s.Sessions) > 0 {
		chosen = s.Sessions[0].ID
	}
	a.nav.Set(route{page: page, epoch: id, sel: chosen, detail: session != "", dark: r.dark, compact: r.compact})
}
func (a *app) command(x protocol.Command, done func(protocol.Result)) {
	if a.busy.GetUntracked() {
		return
	}
	if a.connection.GetUntracked() != "" {
		a.notice.Set("请在恢复连接后再操作")
		return
	}
	if x.Epoch == "" || projectBy(a.all.GetUntracked(), x.Epoch) == nil {
		a.notice.Set("请选择仍在后台运行的项目")
		return
	}
	x.ID = protocol.ID()
	b, ctx := a.backend, a.ctx
	a.notice.Set("")
	a.busy.Set(true)
	go func() {
		result, e := b.Do(ctx, x)
		a.cx.Post(func() {
			if ctx != a.ctx {
				return
			}
			a.busy.Set(false)
			if e != nil {
				a.notice.Set("操作结果未确认，请先检查任务状态。" + e.Error())
				return
			}
			if result.Error != "" {
				a.notice.Set(result.Error)
				return
			}
			if done != nil && (x.Epoch == a.snap.GetUntracked().Epoch || a.nav.GetUntracked().page == "grid") {
				done(result)
			}
		})
	}()
}
func (a *app) jump(page string) func() {
	return func() {
		r := a.nav.GetUntracked()
		if r.page == "connect" && page != "connect" {
			if a.dial != nil {
				a.cancelPendingConnect()
			}
			a.address.Set("")
		}
		target := page
		if r.epoch == "" {
			switch target {
			case "work", "devices", "more", "projects", "alerts", "connect", "add", "computer":
			default:
				target = "work"
			}
		}
		r.page = target
		r.detail = false
		r.confirm = false
		a.notice.Set("")
		a.nav.Set(r)
	}
}
func (a *app) focus(id string) func() {
	return func() { r := a.nav.GetUntracked(); r.sel = id; r.page = "work"; r.detail = true; a.nav.Set(r) }
}
func (a *app) inspect(f protocol.File) func() {
	return func() {
		r := a.nav.GetUntracked()
		r.page = "review"
		r.path = f.Path
		r.revision = f.Revision
		r.line = 0
		r.detail = true
		a.nav.Set(r)
	}
}
func get(s *protocol.Snapshot, id string) *protocol.Session {
	for j := range s.Sessions {
		if s.Sessions[j].ID == id {
			return &s.Sessions[j]
		}
	}
	return nil
}
func (d desk) banner() node {
	return dynamic(func() node {
		msg := d.notice.Get()
		color := d.warn
		if d.busy.Get() && d.r.page != "startup" && d.r.page != "connect" && d.r.page != "" {
			msg = "正在处理…"
			color = d.blue
		}
		if s := d.connection.Get(); s != "" {
			msg = s
		}
		if msg == "" {
			// A wide Mac window fits the controls in the sidebar. Elsewhere
			// keep a draggable strip clear of the page's own controls.
			if d.small || d.r.page == "" || (d.backend == nil && d.r.page == "connect") || d.titleBar.Right > 0 {
				return dragArea(css{Height: c.Pt(d.titleBar.Top)})
			}
			return box(css{})
		}
		t := text(msg, 13, color, true)
		t.MaxLines = 3
		padding := c.Symmetric(3, 14)
		padding.Left += d.titleBar.Left
		padding.Right += d.titleBar.Right
		return dragArea(css{Padding: padding, MinHeight: c.Pt(d.titleBar.Top), JustifyContent: c.JustifyCenter, Borders: c.Edges{Bottom: .6}, BorderColor: d.line},
			line(8, icon(i.Info, 15, color), flexBox(t), d.symbol("dismiss", "关闭提示", i.X, func() { d.notice.Set("") })))
	})
}
func (d desk) input(id, placeholder string, val *c.Signal[string], height pts, multi bool) node {
	return c.Input{TestID: id, Multiline: multi, Placeholder: placeholder, Value: val.Get, OnChange: val.Set, NoAutoCorrect: true, Style: css{Height: c.Pt(height), FontSize: 14, CornerRadius: 8, Background: d.card, Color: d.fg, CaretColor: d.blue, PlaceholderColor: d.soft, Padding: c.Symmetric(9, 12)}}
}
