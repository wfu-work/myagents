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
}

func Root(cx *c.Scope) node {
	sig := func() *c.Signal[string] { return c.NewSignal(cx, "") }
	a := &app{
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
				if !desktop && os.Getenv("MYAGENTS_TEST_INVITE") == "" && !a.manualDisconnect && a.backend == nil {
					a.begin("__saved__", true)
				}
			})
		}
	}()
	envStart(a)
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
		d := desk{a, p, r, w.Width, w.Width < 760, r.dark}
		root := css{Width: c.Pct(100), Height: c.Pct(100), Background: p.shell, Language: "zh-Hans", Padding: safe}
		return c.View{Style: root, StyleFunc: func() css {
			pad := safe
			pad.Bottom = max(safe.Bottom, x.Env().KeyboardHeight())
			return css{Padding: pad}
		}, Children: []node{d.banner(), d.screen()}}
	})
}
func (a *app) close() {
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
	a.close()
	a.ctx = nil
	a.busy.Set(false)
	a.waitingReconnect.Set(false)
	a.connection.Set("")
	a.notice.Set("")
}
func (a *app) disconnect() {
	a.manualDisconnect = true
	a.close()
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
	a.nav.Set(route{dark: a.nav.GetUntracked().dark})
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
func (a *app) begin(value string, isRemote bool) {
	if a.busy.GetUntracked() || a.waitingReconnect.GetUntracked() || a.backend != nil {
		return
	}
	isSaved := isRemote && value == "__saved__"
	ctx, cancel := context.WithCancel(context.Background())
	a.ctx = ctx
	a.cancel = cancel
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
		var chosen, warning string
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
				if e == nil && saveDeviceSecret(a.secrets, peer.Credential()) != nil {
					warning = "系统安全存储不可用，下次需要重新配对"
				}
			}
			b = peer
		} else {
			b, chosen, e = openLocal(ctx, value)
		}
		if e != nil {
			cancel()
			a.cx.Post(func() {
				if a.ctx == ctx {
					a.busy.Set(false)
					a.waitingReconnect.Set(false)
					a.connection.Set("")
					a.notice.Set(e.Error())
				}
			})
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
				if a.ctx == ctx {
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
			cancel()
			b.Close()
			a.cx.Post(func() {
				if a.ctx == ctx {
					a.busy.Set(false)
					a.waitingReconnect.Set(false)
					a.connection.Set("")
					a.notice.Set(e.Error())
				}
			})
			return
		}
		if ctx.Err() != nil {
			b.Close()
			return
		}
		a.cx.Post(func() {
			if a.ctx != ctx || ctx.Err() != nil {
				b.Close()
				return
			}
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
			a.switching = chosen
			a.update(&state, true)
			a.syncAndroidKeepAlive(a.notifyCfg.GetUntracked())
			if a.nextAlert != "" {
				a.openAlert(a.nextAlert)
				a.nextAlert = ""
			}
			if warning != "" {
				a.notice.Set(warning)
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
			a.selectProject("", "projects", "")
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
		s = &protocol.Snapshot{}
	}
	r := a.nav.GetUntracked()
	if r.epoch != "" {
		a.selected[r.epoch] = r.sel
	}
	a.switching = ""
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
		if r.epoch == "" && page != "devices" && page != "more" && page != "projects" && page != "alerts" {
			page = "projects"
		}
		r.page = page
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
		if d.busy.Get() {
			msg = "正在处理…"
			color = d.blue
		}
		if s := d.connection.Get(); s != "" {
			msg = s
		}
		if msg == "" {
			return box(css{})
		}
		t := text(msg, 13, color, true)
		t.MaxLines = 3
		return box(css{Padding: c.Symmetric(3, 14), Background: d.card}, line(8, icon(i.Info, 15, color), flexBox(t), d.symbol("dismiss", "关闭提示", i.X, func() { d.notice.Set("") })))
	})
}
func (d desk) input(id, placeholder string, val *c.Signal[string], height pts, multi bool) node {
	return c.Input{TestID: id, Multiline: multi, Placeholder: placeholder, Value: val.Get, OnChange: val.Set, NoAutoCorrect: true, Style: css{Height: c.Pt(height), FontSize: 14, CornerRadius: 8, Background: d.card, Color: d.fg, CaretColor: d.blue, PlaceholderColor: d.soft, Padding: c.Symmetric(9, 12)}}
}
func (d desk) welcome() node {
	var items []node
	head := line(11, brand(36), text("MyAgents", 24, d.fg, true))
	items = append(items, head)
	if desktop {
		choose := func() {
			d.cx.PickDirectories(c.PickDirectoriesOptions{}, func(list []c.Directory, e error) {
				if e != nil {
					d.notice.Set(e.Error())
					return
				}
				if len(list) > 0 {
					d.path.Set(list[0].Path)
				}
			})
		}
		items = append(items, d.button("rejoin", "返回后台工作区", i.PanelsTopLeft, true, func() { d.begin("", false) }), d.rule(), text("添加本机项目", 18, d.fg, true), text("选择受信任的 Git 根目录。后台使用本机 Codex、Claude Code 或 Antigravity，可写入文件。已授权的手机也能操作新项目。", 14, d.mid, false), d.input("path", "Git 仓库的绝对路径", d.path, 44, false), line(10, d.button("pick", "选择目录", i.FolderOpen, false, choose), gap(), d.button("open", "打开项目", i.ArrowRight, true, func() {
			p := strings.TrimSpace(d.path.GetUntracked())
			if p == "" {
				d.notice.Set("请先选择仓库目录")
				return
			}
			d.begin(p, false)
		})), d.rule())
	}
	items = append(items, dynamic(func() node {
		if d.waitingReconnect.Get() {
			return col(10, text("正在自动连接已配对的电脑…", 15, d.blue, true), text("若电脑刚重启或网络切换中，恢复在线后将自动进入工作区，无需重新扫码。", 13, d.mid, false), d.button("cancelConnect", "取消连接", i.X, false, d.cancelPendingConnect), d.rule())
		}
		if !d.remembered.Get() {
			return box(css{})
		}
		return col(10, d.button("reconnect", "重新连接已配对的电脑", i.Monitor, true, func() { d.begin("__saved__", true) }), d.actionLink("forget", "忘记这台电脑", func() {
			if e := deleteDeviceSecret(d.secrets); e != nil {
				d.notice.Set(e.Error())
				return
			}
			resetAlertCursor(d.cx.Storage())
			if d.cx.Env().CanBackgroundRefresh() {
				_ = c.CancelBackgroundRefresh()
			}
			d.remembered.Set(false)
		}), d.rule())
	}))
	scan := func() {
		d.cx.ScanCode(c.ScanOptions{}, func(code *c.ScannedCode, e error) {
			if e != nil {
				d.notice.Set(e.Error())
				return
			}
			if code != nil {
				d.begin(code.Text, true)
			}
		})
	}
	items = append(items, text("连接电脑", 18, d.fg, true), text("首次配对请在电脑「设备」开启外网或局域网共享，扫码一次后即可长期自动重连。", 14, d.mid, false), d.button("scan", "扫描配对码", i.ScanLine, true, scan), d.input("invite", "粘贴一次性配对内容", d.address, 46, false), d.button("connect", "连接工作区", i.Link, false, func() { d.begin(d.address.GetUntracked(), true) }))
	pad := d.inset()
	panel := d.border(d.sheet)
	panel.Padding = c.All(pad)
	panel.Gap = 17
	panel.Width = c.Pct(100)
	panel.MaxWidth = c.Pt(550)
	panel.AlignSelf = c.AlignCenter
	return scroll(box(css{Padding: c.Symmetric(pad*1.8, pad)}, box(panel, items...)))
}
