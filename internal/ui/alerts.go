package ui

import (
	"context"
	"encoding/json"
	"errors"
	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
	"myagents/internal/protocol"
	"myagents/internal/remote"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const (
	notificationPref = "myagents.alerts.v1"
	notifyConfigKey  = "myagents.notify.cfg.v1"
	notifySeenKey    = "myagents.notify.seen.v1"
)

type notifyConfig struct {
	Enabled, Approval, Completed, Failed, KeepAlive bool
}

type alertCursor struct {
	Initialized bool
	Seen        []string
}

var (
	alertMu       sync.Mutex
	liveConnected atomic.Bool
)

func defaultNotifyConfig(enabled bool) notifyConfig {
	return notifyConfig{
		Enabled:   enabled,
		Approval:  true,
		Completed: true,
		Failed:    true,
		KeepAlive: true,
	}
}

func loadNotifyConfig(store c.Storage) notifyConfig {
	raw, ok := store.GetItem(notifyConfigKey)
	if !ok || raw == "" {
		return defaultNotifyConfig(false)
	}
	var cfg notifyConfig
	if json.Unmarshal([]byte(raw), &cfg) != nil {
		return defaultNotifyConfig(false)
	}
	return cfg
}

func saveNotifyConfig(store c.Storage, cfg notifyConfig) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return
	}
	_ = store.SetItem(notifyConfigKey, string(raw))
}

func loadDeviceSecret(s c.Secrets) (string, bool, error) {
	s.Accessible = c.SecretAfterFirstUnlockThisDeviceOnly
	v, ok, err := s.Get(deviceKey)
	if ok && err == nil && v != "" {
		return v, true, nil
	}
	legacy := s
	legacy.Accessible = c.SecretWhenUnlockedThisDeviceOnly
	lv, lok, lerr := legacy.Get(deviceKey)
	if lok && lerr == nil && lv != "" {
		_ = s.Set(deviceKey, lv)
		return lv, true, nil
	}
	return v, ok, err
}

func saveDeviceSecret(s c.Secrets, cred string) error {
	s.Accessible = c.SecretAfterFirstUnlockThisDeviceOnly
	return s.Set(deviceKey, cred)
}

func deleteDeviceSecret(s c.Secrets) error {
	s.Accessible = c.SecretAfterFirstUnlockThisDeviceOnly
	err := s.Delete(deviceKey)
	legacy := s
	legacy.Accessible = c.SecretWhenUnlockedThisDeviceOnly
	_ = legacy.Delete(deviceKey)
	return err
}

func resetAlertCursor(store c.Storage) {
	alertMu.Lock()
	defer alertMu.Unlock()
	store.RemoveItem(notifySeenKey)
}

func seedAlertCursor(store c.Storage, state *protocol.Snapshot) {
	alertMu.Lock()
	defer alertMu.Unlock()
	var ids []string
	if state != nil {
		projects := state.Projects
		if state.Epoch != "" {
			projects = []protocol.Snapshot{*state}
		}
		for _, p := range projects {
			for _, v := range p.Alerts {
				ids = append(ids, v.ID)
			}
		}
	}
	if len(ids) > 256 {
		ids = ids[len(ids)-256:]
	}
	if raw, err := json.Marshal(alertCursor{Initialized: true, Seen: ids}); err == nil {
		_ = store.SetItem(notifySeenKey, string(raw))
	}
}

func collectNewAlerts(store c.Storage, state *protocol.Snapshot, cfg notifyConfig) []c.Notification {
	if state == nil || !cfg.Enabled {
		return nil
	}
	projects := state.Projects
	if state.Epoch != "" {
		projects = []protocol.Snapshot{*state}
	}
	alertMu.Lock()
	defer alertMu.Unlock()

	var cur alertCursor
	if raw, ok := store.GetItem(notifySeenKey); ok && raw != "" {
		_ = json.Unmarshal([]byte(raw), &cur)
	}
	if !cur.Initialized {
		for _, p := range projects {
			for _, v := range p.Alerts {
				cur.Seen = append(cur.Seen, v.ID)
			}
		}
		cur.Initialized = true
		if len(cur.Seen) > 256 {
			cur.Seen = cur.Seen[len(cur.Seen)-256:]
		}
		if raw, err := json.Marshal(cur); err == nil {
			_ = store.SetItem(notifySeenKey, string(raw))
		}
		return nil
	}

	seen := make(map[string]bool, len(cur.Seen))
	for _, id := range cur.Seen {
		seen[id] = true
	}
	var out []c.Notification
	changed := false
	for _, p := range projects {
		for _, v := range p.Alerts {
			if seen[v.ID] {
				continue
			}
			seen[v.ID] = true
			cur.Seen = append(cur.Seen, v.ID)
			changed = true
			switch v.Kind {
			case "approval":
				if !cfg.Approval {
					continue
				}
				s := get(&p, v.Session)
				if s == nil || len(s.Pending) == 0 {
					continue
				}
			case "completed":
				if !cfg.Completed {
					continue
				}
			case "failed":
				if !cfg.Failed {
					continue
				}
			default:
				continue
			}
			title := "MyAgents"
			if p.Project != "" {
				title = "MyAgents · " + p.Project
			}
			body := eventTitle(v.Kind) + "，打开应用查看。"
			if s := get(&p, v.Session); s != nil && s.Title != "" {
				body = eventTitle(v.Kind) + "：" + s.Title
			}
			out = append(out, c.Notification{ID: v.ID, Title: title, Body: body})
		}
	}
	if changed {
		if len(cur.Seen) > 256 {
			cur.Seen = cur.Seen[len(cur.Seen)-256:]
		}
		if raw, err := json.Marshal(cur); err == nil {
			_ = store.SetItem(notifySeenKey, string(raw))
		}
	}
	return out
}

func RegisterBackgroundPush() {
	c.OnBackgroundRefresh(handleBackgroundRefresh)
}

func handleBackgroundRefresh(r *c.BackgroundRefresh) error {
	cfg := loadNotifyConfig(r.Storage())
	if !cfg.Enabled || liveConnected.Load() {
		return nil
	}
	saved, ok, err := loadDeviceSecret(r.Secrets())
	if err != nil || !ok || saved == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 22*time.Second)
	defer cancel()
	peer, err := remote.Reconnect(ctx, saved)
	if err != nil {
		return nil
	}
	defer peer.Close()
	snap, err := peer.Watch(ctx, 0)
	if err != nil {
		if errors.Is(err, remote.ErrDenied) {
			return nil
		}
		return err
	}
	for _, n := range collectNewAlerts(r.Storage(), &snap, cfg) {
		_, _ = r.Notify(n)
	}
	return nil
}

type locatedAlert struct {
	protocol.Alert
	project, epoch, title string
}

func events(state *protocol.Snapshot) []locatedAlert {
	var rows []locatedAlert
	for _, p := range state.Projects {
		for _, a := range p.Alerts {
			if s := get(&p, a.Session); s != nil {
				rows = append(rows, locatedAlert{a, p.Project, p.Epoch, s.Title})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].At > rows[j].At })
	return rows
}

func (a *app) setupNotifications() {
	a.cx.OnNotificationPress(func(id string) {
		if id == "" || id == "test" {
			return
		}
		if a.backend == nil {
			a.nextAlert = id
			if a.remembered.GetUntracked() {
				a.begin("__saved__", true)
			}
			return
		}
		a.openAlert(id)
	})
	cfg := loadNotifyConfig(a.cx.Storage())
	if cfg.Enabled {
		a.notifyCfg.Set(cfg)
		a.syncBackgroundSchedule(cfg)
	} else {
		go func() {
			s := a.secrets
			s.Accessible = c.SecretWhenUnlockedThisDeviceOnly
			v, ok, e := s.Get(notificationPref)
			if ok && e == nil && v == "yes" {
				a.cx.Post(func() {
					migrated := defaultNotifyConfig(true)
					a.applyNotifyConfig(migrated, false)
				})
			}
		}()
	}
	a.cx.Effect(func() {
		if a.cx.Env().Lifecycle() == c.LifecycleActive {
			a.syncAndroidKeepAlive(a.notifyCfg.GetUntracked())
		}
	})
}

func (a *app) applyNotifyConfig(cfg notifyConfig, seed bool) {
	store := a.cx.Storage()
	saveNotifyConfig(store, cfg)
	if seed {
		seedAlertCursor(store, a.all.GetUntracked())
	}
	a.notifyCfg.Set(cfg)
	a.syncBackgroundSchedule(cfg)
	a.syncBadge(a.all.GetUntracked(), cfg)
}

func (a *app) syncBackgroundSchedule(cfg notifyConfig) {
	if a.cx.Env().CanBackgroundRefresh() {
		if cfg.Enabled {
			_ = c.ScheduleBackgroundRefresh(c.MinBackgroundRefreshInterval)
		} else {
			_ = c.CancelBackgroundRefresh()
		}
	}
	a.syncAndroidKeepAlive(cfg)
}

func (a *app) syncAndroidKeepAlive(cfg notifyConfig) {
	if !c.DataSyncSupported() {
		return
	}
	want := cfg.Enabled && cfg.KeepAlive && a.backend != nil && a.local == nil
	if !want {
		if a.syncHandle != nil {
			a.syncHandle.Stop()
			a.syncHandle = nil
		}
		return
	}
	if a.syncHandle != nil && a.syncHandle.Active() {
		return
	}
	go func() {
		h, err := c.StartDataSync(c.DataSyncOptions{
			Notification: c.DataSyncNotification{
				Title: "MyAgents 后台实时连接中",
				Body:  "正在接收任务完成与待审批通知",
			},
		})
		if err != nil {
			return
		}
		a.cx.Post(func() {
			cur := a.notifyCfg.GetUntracked()
			if a.backend == nil || a.local != nil || !cur.Enabled || !cur.KeepAlive {
				h.Stop()
				return
			}
			if a.syncHandle != nil && a.syncHandle != h {
				a.syncHandle.Stop()
			}
			a.syncHandle = h
		})
	}()
}

func (a *app) syncBadge(h *protocol.Snapshot, cfg notifyConfig) {
	if !cfg.Enabled || h == nil {
		a.cx.SetBadge(0)
		return
	}
	pending := 0
	for _, p := range h.Projects {
		for _, s := range p.Sessions {
			pending += len(s.Pending)
		}
	}
	a.cx.SetBadge(pending)
}

func (a *app) openAlert(id string) {
	for _, row := range events(a.all.GetUntracked()) {
		if row.ID == id {
			a.selectProject(row.epoch, "work", row.Session)
			return
		}
	}
	a.jump("alerts")()
}

func eventTitle(kind string) string {
	switch kind {
	case "approval":
		return "有任务请求批准"
	case "failed":
		return "任务执行失败"
	}
	return "任务已完成"
}

func (d desk) nativeNotificationPreferences() node {
	return dynamic(func() node {
		cfg := d.notifyCfg.Get()
		heading := "手机原生推送"
		desc := "直接通过与电脑的加密连接接收系统原生通知，无需任何第三方推送应用。开启后支持后台定时同步与实时提醒，点击通知直达对应会话。"
		if d.local != nil {
			heading = "本机系统通知"
			desc = "在电脑端显示任务完成、失败和待审批系统通知。所有通知均在本机生成，不经过任何第三方推送服务。"
		}
		label := "开启系统通知"
		if cfg.Enabled {
			label = "关闭系统通知"
		}
		toggle := func() {
			if cfg.Enabled {
				next := cfg
				next.Enabled = false
				d.applyNotifyConfig(next, false)
				return
			}
			d.cx.RequestNotificationPermission(func(p c.NotificationPermission) {
				if p != c.NotificationsGranted {
					d.notice.Set("未获得系统通知权限，请检查系统设置")
					return
				}
				next := defaultNotifyConfig(true)
				d.applyNotifyConfig(next, true)
				_ = d.cx.ShowNotification(c.Notification{ID: "test", Title: "MyAgents", Body: "系统通知已开启"}, nil)
			})
		}
		rows := []node{
			line(9, icon(i.Bell, 19, d.blue), text(heading, 17, d.fg, true)),
			text(desc, 13, d.mid, false),
			d.button("nativeNotify", label, i.Bell, !cfg.Enabled, toggle),
		}
		if cfg.Enabled {
			rows = append(rows, d.rule())
			toggles := []struct {
				id, name string
				on       bool
				flip     func(notifyConfig) notifyConfig
			}{
				{"notify-approval", "等待批准", cfg.Approval, func(x notifyConfig) notifyConfig { x.Approval = !x.Approval; return x }},
				{"notify-completed", "任务完成", cfg.Completed, func(x notifyConfig) notifyConfig { x.Completed = !x.Completed; return x }},
				{"notify-failed", "任务失败", cfg.Failed, func(x notifyConfig) notifyConfig { x.Failed = !x.Failed; return x }},
			}
			for _, item := range toggles {
				fn := item.flip
				stateLabel := "开启"
				if item.on {
					stateLabel = "已开启"
				}
				rows = append(rows, line(10, text(item.name, 14, d.fg, true), gap(), d.button(item.id, stateLabel, nil, item.on, func() {
					d.applyNotifyConfig(fn(d.notifyCfg.GetUntracked()), false)
				})))
			}
			if d.local == nil && c.DataSyncSupported() {
				liveLabel := "开启"
				if cfg.KeepAlive {
					liveLabel = "已开启"
				}
				rows = append(rows,
					d.rule(),
					line(10, text("后台实时常驻", 14, d.fg, true), gap(), d.button("bgLive", liveLabel, nil, cfg.KeepAlive, func() {
						next := d.notifyCfg.GetUntracked()
						next.KeepAlive = !next.KeepAlive
						d.applyNotifyConfig(next, false)
					})),
					text("在 Android 后台保持加密长连接以秒级接收提醒；关闭后仅通过系统定时任务在后台同步。", 12, d.soft, false),
				)
			} else if d.local == nil && d.cx.Env().CanBackgroundRefresh() {
				rows = append(rows, text("系统后台定时刷新已启用：即使应用退至后台或重启，也会自动连接已配对电脑检查新提醒。", 12, d.soft, false))
			}
			rows = append(rows, d.rule(), line(8, d.button("testNotify", "发送测试", i.Bell, false, func() {
				_ = d.cx.ShowNotification(c.Notification{ID: "test", Title: "MyAgents", Body: "测试提醒，原生系统通知工作正常。"}, nil)
				d.notice.Set("已发送本机测试通知")
			})))
		}
		return d.frame(rows...)
	})
}

func (d desk) desktopMobilePushCard() node {
	return dynamic(func() node {
		info := d.shareInfo.Get()
		if info.Paired {
			addr := info.Address
			if info.Status != "" {
				addr += " · " + info.Status
			}
			return d.frame(
				line(8, icon(i.MonitorSmartphone, 18, d.good), text("已配对手机原生推送就绪", 16, d.fg, true)),
				text(addr, 13, d.good, true),
				text("手机在 MyAgents「通知中心」开启系统通知后，将通过加密连接直接弹出原生提醒，无需安装任何第三方推送应用。", 13, d.mid, false),
			)
		}
		return d.frame(
			line(8, icon(i.MonitorSmartphone, 18, d.blue), text("手机端原生推送", 16, d.fg, true)),
			text("前往「手机配对」扫码一次后，手机即可长期自动重连，并由 MyAgents 直接接收任务完成、失败与待审批系统通知。", 13, d.mid, false),
			d.actionLink("pairForPush", "前往手机配对", d.jump("devices")),
		)
	})
}

func (d desk) alerts() node {
	parts := []node{d.nativeNotificationPreferences()}
	if d.local != nil {
		parts = append(parts, d.desktopMobilePushCard())
	}
	parts = append(parts, dynamic(func() node {
		rows := []node{line(8, text("最近提醒", 17, d.fg, true), gap(), d.actionLink("pendingAll", "待处理", d.jump("inbox")))}
		for j, v := range events(d.all.Get()) {
			if j >= 40 {
				break
			}
			glyph, color := i.CircleCheck, d.good
			if v.Kind == "approval" {
				glyph, color = i.ShieldCheck, d.warn
			} else if v.Kind == "failed" {
				glyph, color = i.CircleAlert, d.red
			}
			rows = append(rows, d.rule(), press("alert-"+v.ID, eventTitle(v.Kind), func() { d.openAlert(v.ID) }, css{Padding: c.Symmetric(6, 3), Gap: 5}, line(7, icon(glyph, 16, color), text(eventTitle(v.Kind), 14, d.fg, true), gap(), text(time.Unix(v.At, 0).Format("01/02 15:04"), 12, d.mid, false)), short(v.project+"  /  "+v.title, 13, d.mid, false)))
		}
		if len(rows) == 1 {
			rows = append(rows, text("完成、失败和审批事件将显示在这里。", 14, d.soft, false))
		}
		return col(12, rows...)
	}))
	linkTitle := "远程电脑"
	if d.local != nil {
		linkTitle = "手机配对"
	}
	return colGrow(d.bar("通知中心", d.actionLink("alertDevices", linkTitle, d.jump("devices"))), scroll(box(css{Padding: c.All(d.inset()), Width: c.Pct(100), MaxWidth: c.Pt(760), AlignSelf: c.AlignCenter, Gap: 22}, parts...)))
}
