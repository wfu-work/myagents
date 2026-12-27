package ui

import (
	"fmt"
	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
	"myagents/internal/agent"
	"myagents/internal/protocol"
	"strings"
)

type menu struct {
	key, title string
	draw       svg
}

var sections = []menu{
	{"work", "工作台", i.PanelsTopLeft},
	{"grid", "多窗会话", i.LayoutGrid},
	{"inbox", "待处理", i.Inbox},
	{"project", "项目", i.FolderClosed},
	{"review", "变更审查", i.GitPullRequest},
	{"history", "活动记录", i.Activity},
}

func (d desk) mode() node {
	sym := i.Moon
	if d.dark {
		sym = i.Sun
	}
	return d.symbol("theme", "切换主题", sym, func() { r := d.r; r.dark = !r.dark; d.nav.Set(r) })
}
func (d desk) screen() node {
	if d.r.page == "" {
		return d.welcome()
	}
	if d.r.page == "connect" && d.backend == nil {
		return d.connectPage()
	}
	var body node
	switch d.r.page {
	case "startup", "computer":
		body = d.localHome()
	case "connect":
		body = d.connectPage()
	case "add":
		body = d.addProject()
	case "work":
		if d.r.epoch == "" {
			if d.localMode() {
				body = d.localHome()
			} else {
				body = d.remoteEmpty()
			}
		} else if !d.small {
			body = box(css{FlexGrow: 1, Direction: c.Row}, box(css{Width: c.Pt(d.railWidth()), Borders: c.Edges{Right: .6}, BorderColor: d.line}, d.rail()), flexBox(d.chat(d.r.sel, false)))
		} else if d.r.detail {
			body = d.chat(d.r.sel, false)
		} else {
			body = d.rail()
		}
	case "new":
		body = d.create()
	case "projects":
		body = d.projects()
	case "project":
		body = d.project()
	case "review":
		body = d.review()
	case "devices":
		body = d.devices()
	case "alerts":
		body = d.alerts()
	case "history":
		body = d.history()
	case "restore":
		body = d.restore()
	case "grid":
		body = d.grid()
	case "inbox":
		body = d.inbox()
	case "more":
		var links []node
		for _, m := range d.navigation() {
			switch m.key {
			case "work", "grid", "inbox", "project":
				continue
			}
			links = append(links, d.menuButton(m, false))
		}
		body = colGrow(d.bar("更多", d.mode()), d.content(links...))
	}
	if d.small {
		kids := []node{flexBox(body)}
		if !d.r.detail && d.r.page != "new" && d.backend != nil {
			var tabs []node
			entries := append([]menu{}, sections[:4]...)
			entries[0].title, entries[1].title = "任务", "多窗"
			if d.r.epoch == "" {
				entries = []menu{sections[0], {"projects", "项目", i.FolderClosed}}
			}
			entries = append(entries, menu{"more", "更多", i.Ellipsis})
			current := "more"
			for _, m := range entries {
				if d.r.page == m.key {
					current = m.key
				}
			}
			for _, m := range entries {
				name := m.title
				fg := d.soft
				if current == m.key {
					fg = d.blue
				}
				tabs = append(tabs, press(m.key, name, d.jump(m.key), css{FlexGrow: 1, FlexBasis: c.Pt(0), Height: c.Pt(58), AlignItems: c.AlignCenter, JustifyContent: c.JustifyCenter, Gap: 3}, icon(m.draw, 19, fg), text(name, 11, fg, true)))
			}
			kids = append(kids, box(css{Direction: c.Row, Borders: c.Edges{Top: .6}, BorderColor: d.line}, tabs...))
		}
		return box(css{FlexGrow: 1, FlexBasis: c.Pt(0), Background: d.sheet}, kids...)
	}
	pane := d.border(d.sheet)
	pane.FlexGrow = 1
	pane.FlexBasis = c.Pt(0)
	pane.CornerRadius = 14
	pane.Margin = c.Edges{Top: 10, Right: 10, Bottom: 10}
	return dragArea(css{Direction: c.Row, FlexGrow: 1, FlexBasis: c.Pt(0)}, d.sidebar(),
		c.View{Style: pane, Desktop: c.DesktopViewProps{WindowDrag: c.WindowDragOff}, Children: []node{body}})
}
func (d desk) navigation() []menu {
	if d.backend == nil {
		return []menu{sections[0]}
	}
	items := []menu{sections[0]}
	if d.r.epoch != "" {
		items = append(items, sections[1:]...)
	} else {
		items = append(items, menu{"projects", "全部项目", i.FolderClosed})
	}
	if d.local != nil {
		items = append(items, menu{"add", "添加项目", i.FolderPlus})
	}
	items = append(items, menu{"alerts", "通知中心", i.Bell})
	if d.localMode() {
		if d.r.epoch != "" {
			items = append(items, menu{"computer", "我的电脑", i.Laptop})
		}
		return append(items, menu{"devices", "手机配对", i.Smartphone}, menu{"connect", "连接其他电脑", i.MonitorUp})
	}
	return append(items, menu{"devices", "远程电脑", i.MonitorSmartphone})
}

func (d desk) menuButton(m menu, mini bool) node {
	active := m.key == d.r.page || m.key == "work" && d.r.page == "startup"
	s := css{Height: c.Pt(37), Direction: c.Row, Gap: 11, AlignItems: c.AlignCenter, Padding: c.Symmetric(0, 11), CornerRadius: 8, Hover: &css{Background: d.active}}
	if d.small {
		s.Height = c.Pt(52)
	}
	fg := d.mid
	if active {
		s.Background = d.active
		fg = d.blue
	}
	parts := []node{icon(m.draw, 17, fg)}
	if !mini {
		parts = append(parts, text(m.title, 14, d.fg, active), gap(), dynamic(func() node {
			n := 0
			switch m.key {
			case "inbox":
				for _, p := range d.all.Get().Projects {
					for _, s := range p.Sessions {
						n += len(s.Pending)
					}
				}
			case "review":
				for _, f := range d.snap.Get().Files {
					if !f.Read {
						n++
					}
				}
			}
			if n == 0 {
				return box(css{})
			}
			return box(css{Background: d.primary(), Padding: c.Symmetric(0, 6), CornerRadius: 6}, text(fmt.Sprint(n), 12, ink, true))
		}))
	} else {
		s.JustifyContent = c.JustifyCenter
	}
	id := m.key
	if id == "connect" {
		id = "remote"
	}
	return press(id, m.title, d.jump(m.key), s, parts...)
}
func (d desk) sidebar() node {
	mini := d.width < 1040 || d.r.compact
	toggle := func() { r := d.r; r.compact = !r.compact; d.nav.Set(r) }
	nav := d.navigation()
	if mini {
		var items []node
		if d.r.epoch != "" {
			items = append(items, d.symbol("new", "新建任务", i.SquarePen, d.jump("new")))
		}
		for _, m := range nav {
			items = append(items, d.menuButton(m, true))
		}
		if d.width >= 1040 {
			items = append(items, d.symbol("expand", "展开侧栏", i.PanelLeftOpen, toggle))
		}
		items = append(items, d.mode())
		padding := c.Symmetric(20, 8)
		padding.Top = max(padding.Top, d.titleBar.Top)
		return box(css{Width: c.Pt(max(64, d.titleBar.Left+6)), Padding: padding, Gap: 9},
			box(css{AlignItems: c.AlignCenter}, brand(32)), scroll(box(css{AlignItems: c.AlignCenter, Gap: 9}, items...)))
	}
	title := line(9, brand(32), text("MyAgents", 18, d.fg, true), gap(), d.symbol("collapse", "收起侧栏", i.PanelLeftClose, toggle))
	var items []node
	if d.r.epoch != "" {
		items = append(items, box(css{Padding: c.Edges{Top: 3, Bottom: 13}}, d.button("new", "新建任务", i.Plus, true, d.jump("new"))))
	}
	for _, m := range nav {
		label := ""
		switch m.key {
		case "work":
			label = "工作空间"
		case "project":
			label = "项目管理"
		case "computer":
			label = "设备"
		case "devices":
			if d.r.epoch == "" || d.local == nil {
				label = "设备"
			}
		}
		if label != "" {
			items = append(items, box(css{Padding: c.Edges{Top: 12, Bottom: 5, Left: 10}}, d.smallLabel(label)))
		}
		items = append(items, d.menuButton(m, false))
	}
	if d.r.epoch != "" {
		manage := []node{d.smallLabel("后台项目"), gap(), d.actionLink("projects", "管理", d.jump("projects"))}
		items = append(items, box(css{Padding: c.Edges{Top: 18, Left: 10, Bottom: 5}}, line(3, manage...)), dynamic(func() node {
			var list []node
			for j, p := range d.all.Get().Projects {
				mark, fg := i.FolderClosed, d.soft
				bg := d.shell
				if p.Epoch == d.r.epoch {
					bg = d.active
					fg = d.blue
				}
				for _, s := range p.Sessions {
					if active(s.Status) {
						mark = i.CircleDotDashed
						fg = d.good
					}
					if len(s.Pending) > 0 {
						mark = i.ShieldCheck
						fg = d.warn
						break
					}
				}
				list = append(list, press(fmt.Sprint("workspace", j), p.Project, func() { d.selectProject(p.Epoch, "work", "") }, css{Padding: c.All(10), CornerRadius: 7, Background: bg, Hover: &css{Background: d.active}}, line(8, icon(mark, 16, fg), flexBox(short(p.Project, 14, d.fg, p.Epoch == d.r.epoch)))))
			}
			return col(2, list...)
		}))
	}
	base := dynamic(func() node {
		fg := d.good
		if d.backend == nil || d.connection.Get() != "" {
			fg = d.warn
		}
		name := d.machineName()
		if d.localMode() && d.r.epoch == "" {
			name = "本机"
		}
		return line(7, dot(fg), flexBox(short(name, 12, d.mid, false)), d.mode())
	})
	padding := c.Symmetric(22, 14)
	padding.Top = max(padding.Top, d.titleBar.Top)
	return box(css{Width: c.Pt(208), Padding: padding, Gap: 12}, title, scroll(col(2, items...)), d.rule(), base)
}
func (d desk) status(s protocol.Session) node {
	name := map[string]string{"idle": "可继续", "completed": "已完成", "failed": "失败", "interrupted": "已停止", "starting": "启动中", "running": "进行中", "waiting": "待批准", "stopping": "停止中", "offline": "已离线", "unknown": "待核实"}[s.Status]
	sym, fg := i.CircleCheck, d.good
	switch s.Status {
	case "waiting":
		sym = i.ShieldCheck
		fg = d.warn
	case "starting", "running", "stopping":
		sym = i.CircleDotDashed
		fg = d.blue
	case "failed", "unknown", "offline":
		sym = i.CircleAlert
		fg = d.red
	case "idle", "interrupted":
		sym = i.Circle
		fg = d.soft
	}
	return line(5, icon(sym, 14, fg), text(name, 12, fg, true))
}
func (d desk) sessionRow(s protocol.Session) node {
	style := css{CornerRadius: 10, Padding: c.Symmetric(12, 11), Gap: 7, Hover: &css{Background: d.card}}
	if !d.small && d.r.sel == s.ID {
		style.Background = d.tint
	}
	snippet := toolName(s.Tool)
	if n := len(s.Messages); n > 0 {
		snippet = strings.ReplaceAll(s.Messages[n-1].Text, "\n", " ")
	}
	return press("task-"+s.ID, s.Title, d.focus(s.ID), style, line(8, icon(i.SquareTerminal, 16, d.blue), flexBox(short(s.Title, 14, d.fg, true)), text(toolName(s.Tool), 11, d.soft, false)), line(6, flexBox(short(snippet, 12, d.mid, false)), d.status(s)))
}
func (d desk) rail() node {
	parts := []node{text("任务", 21, d.fg, true), gap()}
	if d.local != nil {
		parts = append(parts, d.actionLink("restore", "恢复历史", d.loadHistory))
	}
	parts = append(parts, d.symbol("compose", "新建任务", i.SquarePen, d.jump("new")))
	rows := dynamic(func() node {
		var items []node
		q := strings.ToLower(strings.TrimSpace(d.search.Get()))
		for g, title := range []string{"需要你处理", "正在运行", "最近会话"} {
			var group []node
			for _, s := range d.snap.Get().Sessions {
				cat := 2
				if len(s.Pending) > 0 {
					cat = 0
				} else if active(s.Status) {
					cat = 1
				}
				if cat == g && strings.Contains(strings.ToLower(s.Title), q) {
					group = append(group, d.sessionRow(s))
				}
			}
			if len(group) > 0 {
				items = append(items, box(css{Padding: c.Edges{Top: 14, Bottom: 6, Left: 10}}, d.smallLabel(title)), col(4, group...))
			}
		}
		if len(items) == 0 {
			if q != "" {
				return d.empty(i.Search, "没有匹配的任务", "换一个标题关键词试试。", d.actionLink("clearSearch", "清除搜索", func() { d.search.Set("") }))
			}
			if !d.small {
				return box(css{Gap: 10, Padding: c.All(20)}, d.smallLabel("最近会话"), text("还没有打开的会话。创建任务后，运行状态和最新输出会显示在这里。", 14, d.mid, false))
			}
			return d.empty(i.MessagesSquare, "还没有打开的会话", "可以为当前项目创建任务。", d.actionLink("createFirst", "新建任务", d.jump("new")))
		}
		return box(css{Gap: 3, Padding: c.All(10)}, items...)
	})
	return colGrow(dragArea(css{Padding: c.All(17), Gap: 12}, line(8, parts...), d.switcher(), d.input("search", "搜索任务标题", d.search, 39, false)), scroll(rows))
}
func (d desk) loadHistory() {
	if d.local == nil || d.busy.GetUntracked() {
		return
	}
	ctx, h := d.ctx, d.local
	d.busy.Set(true)
	go func() {
		list, e := h.Discover(ctx, d.r.epoch)
		d.cx.Post(func() {
			if ctx != d.ctx {
				return
			}
			d.busy.Set(false)
			if d.snap.GetUntracked().Epoch != d.r.epoch {
				return
			}
			if e != nil {
				d.notice.Set(e.Error())
				return
			}
			d.imports.Set(&list)
			d.jump("restore")()
		})
	}()
}
func (d desk) resume(t agent.Thread) func() {
	return func() {
		if d.local == nil || d.busy.GetUntracked() {
			return
		}
		ctx, h := d.ctx, d.local
		d.busy.Set(true)
		go func() {
			id, e := h.Resume(ctx, d.r.epoch, t.ID)
			d.cx.Post(func() {
				if ctx != d.ctx {
					return
				}
				d.busy.Set(false)
				if d.snap.GetUntracked().Epoch != d.r.epoch {
					return
				}
				if e != nil {
					d.notice.Set(e.Error())
					return
				}
				d.focus(id)()
			})
		}()
	}
}
func (d desk) restore() node {
	items := []node{text("仅列出该目录下最近的会话。请先确认原客户端已停止运行，再恢复。已配对的手机可见恢复后的内容。", 14, d.mid, false)}
	for j, t := range *d.imports.Get() {
		title := t.Title
		if title == "" {
			title = t.ID
		}
		items = append(items, line(10, icon(i.SquareTerminal, 17, d.blue), text(toolName(t.Tool), 12, d.mid, true), flexBox(short(title, 14, d.fg, true)), d.button(fmt.Sprintf("restore%d", j), "恢复", i.ArrowUpRight, false, d.resume(t))))
	}
	if len(items) == 1 {
		items = append(items, text("没有更多可恢复的会话", 14, d.soft, false))
	}
	return colGrow(d.bar("恢复历史", d.button("back", "返回", i.ArrowLeft, false, d.jump("work"))), d.content(items...))
}
