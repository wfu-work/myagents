package ui

import (
	"fmt"
	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
	"myagents/internal/protocol"
	"strings"
)

func active(status string) bool {
	return status == "starting" || status == "running" || status == "waiting" || status == "stopping" || status == "unknown"
}
func (d desk) workspace(tracked bool) *protocol.Snapshot {
	var all *protocol.Snapshot
	if tracked {
		all = d.all.Get()
	} else {
		all = d.all.GetUntracked()
	}
	if s := projectBy(all, d.r.epoch); s != nil {
		return s
	}
	return &protocol.Snapshot{}
}
func (d desk) create() node {
	s := d.snap.GetUntracked()
	field := d.draft("new")
	var items []node
	selected := ""
	for _, t := range s.Tools {
		if t.Available && (selected == "" || t.ID == d.r.tool) {
			selected = t.ID
		}
	}
	for _, t := range s.Tools {
		fg := d.soft
		name := "未连接"

		sym := i.Circle
		style := css{CornerRadius: 9, Padding: c.Symmetric(12, 12), Background: d.card}
		if t.Available {
			name = "可用"
			fg = d.mid
			style.Hover = &css{Background: d.active}
		}
		if selected == t.ID {
			fg = d.blue
			name = "已选择"
			style.Background = d.tint
			sym = i.CircleCheck
		}
		items = append(items, press("tool-"+t.ID, t.Name, func() {
			if t.Available {
				r := d.r
				r.tool = t.ID
				d.nav.Set(r)
			}
		}, style, line(9, icon(sym, 17, fg), text(t.Name, 14, fg, true), gap(), text(name, 13, fg, false))))
	}
	send := func() {
		if selected == "" {
			d.notice.Set("未连接可用的本机工具，请检查后台和 CLI 安装")
			return
		}
		goal := strings.TrimSpace(field.GetUntracked())
		if goal == "" {
			d.notice.Set("请填写任务目标")
			return
		}
		d.command(protocol.Command{Epoch: d.r.epoch, Op: "start", Tool: selected, Text: goal}, func(r protocol.Result) {
			if goal == strings.TrimSpace(field.GetUntracked()) {
				field.Set("")
			}
			d.focus(r.Session)()
		})
	}
	intro := line(9, icon(i.FolderClosed, 17, d.blue), flexBox(short(s.Project, 16, d.fg, true)), short(s.Machine, 13, d.soft, false))
	content := col(16, intro, line(7, icon(i.GitBranch, 14, d.mid), short(s.Branch, 13, d.mid, false)), d.rule(), text("任务目标", 16, d.fg, true), d.input("goal", "描述要完成的工作…", field, 115, true), col(7, items...), d.rule(), text("任务使用电脑上所选工具的账户、服务地址和权限。工具可以修改工作区，部分操作会请求批准。", 13, d.mid, false))
	submit := d.button("start", "启动 "+toolName(selected), i.ArrowUpRight, true, send)
	footer := box(css{Borders: c.Edges{Top: .6}, BorderColor: d.line, Padding: c.Symmetric(12, d.inset())}, line(8, flexBox(short(s.Project, 13, d.mid, true)), submit))
	return colGrow(d.bar("新建任务", d.button("cancel", "取消", nil, false, d.jump("work"))), scroll(box(css{Width: c.Pct(100), MaxWidth: c.Pt(720), AlignSelf: c.AlignCenter, Padding: c.All(d.inset())}, content)), footer)
}
func (d desk) message(m protocol.Message, grid bool, tool string) node {
	sz := pts(15)
	if grid {
		sz = 13
	}
	body := text(m.Text, sz, d.fg, false)
	body.Style.LineHeight = sz + 8
	switch m.Kind {
	case "user":
		return box(css{Background: d.tint, Padding: c.Symmetric(10, 13), MaxWidth: c.Pct(94), AlignSelf: c.AlignEnd, CornerRadius: 11}, body)
	case "command":
		txt := mono(m.Text, 12, d.mid)
		txt.MaxLines = 24
		return box(css{Gap: 5, Background: d.card, Padding: c.All(11), CornerRadius: 9}, line(6, icon(i.SquareTerminal, 14, d.mid), text("命令与输出", 12, d.mid, true)), txt)
	case "file":
		return line(8, icon(i.FileDiff, 16, d.good), flexBox(short(m.Text, 13, d.mid, true)), d.actionLink("viewPatch", "查看差异", func() { d.selectProject(d.r.epoch, "review", "") }))
	case "notice":
		return line(6, icon(i.Info, 15, d.warn), flexBox(text(m.Text, 13, d.mid, false)))
	}
	return col(6, line(7, icon(i.SquareTerminal, 16, d.blue), text(toolName(tool), 13, d.fg, true)), body)
}
func (d desk) approval(s protocol.Session, p protocol.Request) node {
	label := "请求执行命令"
	if p.Kind == "tool" {
		label = "请求使用工具"
	}
	if p.Kind == "file" {
		label = "请求文件写入"
	}
	decide := func(ok bool) func() {
		return func() {
			d.command(protocol.Command{Epoch: d.r.epoch, Op: "decide", Session: s.ID, Turn: s.Turn, Request: p.ID, Value: ok}, nil)
		}
	}
	return box(css{Gap: 9, Background: d.card, CornerRadius: 10, Padding: c.All(12)}, line(7, icon(i.ShieldCheck, 16, d.warn), text(label, 14, d.fg, true)), mono(p.Description, 13, d.fg), line(8, gap(), d.button("deny-"+p.ID, "拒绝", nil, false, decide(false)), d.button("allow-"+p.ID, "允许一次", nil, true, decide(true))))
}
func (d desk) chat(id string, grid bool) node {
	if id == "" {
		s := d.snap.GetUntracked()
		head := d.bar(s.Project, d.refresh(), d.actionLink("changes", "变更审查", d.jump("review")))
		summary := line(8, icon(i.GitBranch, 15, d.mid), flexBox(short(s.Branch, 13, d.mid, false)), icon(i.Monitor, 15, d.soft), short(s.Machine, 13, d.soft, false))
		entry := d.draft("new")
		start := d.button("emptyNew", "新建任务", i.ArrowUpRight, true, d.jump("new"))
		boxTitle := line(8, icon(i.SquareTerminal, 18, d.blue), text("新任务", 17, d.fg, true))
		compose := d.frame(boxTitle, d.input("quickGoal", "描述要完成的工作，在下一步核对后启动…", entry, 96, true), line(8, text("工作区可写", 13, d.mid, false), gap(), start))
		review := dynamic(func() node { return d.files(d.snap.Get()) })
		return colGrow(head, d.content(summary, compose, d.rule(), text("当前工作区变更", 16, d.fg, true), review))
	}
	pad := d.inset()
	if grid {
		pad = 12
	}
	header := dynamic(func() node {
		data := d.workspace(true)
		s := get(data, id)
		if s == nil {
			return text("正在读取会话…", 14, d.mid, false)
		}
		if grid {
			return box(css{Padding: c.Symmetric(6, 10)}, line(7, icon(i.SquareTerminal, 16, d.blue), flexBox(short(data.Project+"  /  "+s.Title, 14, d.fg, true)), d.status(*s), d.symbol("zoom-"+id, "打开会话", i.Maximize2, func() { d.selectProject(d.r.epoch, "work", id) })))
		}
		nav := []node{}
		if d.small {
			nav = append(nav, d.symbol("back", "返回任务", i.ChevronLeft, d.jump("work")))
		}
		nav = append(nav, flexBox(short(s.Title, 18, d.fg, true)), d.status(*s))
		return dragArea(css{Padding: c.Symmetric(10, pad), Gap: 4, Borders: c.Edges{Bottom: .6}, BorderColor: d.line}, line(8, nav...), line(8, icon(i.GitBranch, 14, d.mid), flexBox(short(data.Project+"  /  "+data.Branch, 13, d.mid, false)), d.actionLink("changes", fmt.Sprintf("变更审查 (%d)", len(data.Files)), d.jump("review"))))
	})
	ref := &c.Ref{}
	messages := c.List{TestID: "messages-" + id, Ref: ref, Count: func() int {
		s := get(d.workspace(true), id)
		if s == nil {
			return 0
		}
		return len(s.Messages) + len(s.Pending)
	}, EstimatedSize: 78, Gap: 13,
		MaintainVisibleContentPosition: &c.VisibleContentPosition{AutoscrollToBottomThreshold: 36},
		Style:                          css{Padding: c.Symmetric(15, pad), FlexGrow: 1, FlexBasis: c.Pt(0)},
		Row: func(_ *c.Scope, row c.ListRow) node {
			return dynamic(func() node {
				s := get(d.workspace(true), id)
				idx := row.Index()
				if s == nil || idx < 0 {
					return box(css{})
				}
				if idx < len(s.Messages) {
					return d.message(s.Messages[idx], grid, s.Tool)
				}
				idx -= len(s.Messages)
				if idx < len(s.Pending) {
					return d.approval(*s, s.Pending[idx])
				}
				return box(css{})
			})
		}}
	editor := d.composer(id, ref, grid)
	return colGrow(header, messages, editor)
}
func (d desk) composer(id string, ref *c.Ref, grid bool) node {
	draft := d.projectDraft(d.r.epoch, "send:"+id)
	composing := false
	send := func() {
		s := get(d.workspace(false), id)
		if s == nil || composing {
			return
		}
		value := draft.GetUntracked()
		if strings.TrimSpace(value) == "" {
			return
		}
		op := "send"
		if s.Status == "running" {
			if s.Tool != "codex" {
				d.notice.Set("草稿已保留，请在本轮结束后发送")
				return
			}
			op = "steer"
		} else if active(s.Status) {
			d.notice.Set("请等待当前操作完成，草稿已保留")
			return
		}
		d.command(protocol.Command{Epoch: d.r.epoch, Op: op, Session: id, Turn: s.Turn, Text: value}, func(r protocol.Result) {
			if draft.GetUntracked() == value {
				draft.Set("")
			}
			ref.ScrollToEnd(false)
		})
	}
	h := pts(54)
	pad := d.inset()
	if grid {
		h = 38
		pad = 10
	}
	field := c.Input{TestID: "input-" + id, Value: draft.Get, OnChange: draft.Set, Placeholder: "输入问题或补充要求…", Multiline: true, SubmitBehavior: c.SubmitBehaviorSubmit, ReturnKeyType: c.ReturnKeySend, OnSubmit: func(string) { send() }, OnCompositionChange: func(m c.Composition) { composing = m.Composing }, Style: css{Height: c.Pt(h), Padding: c.All(5), FontSize: 14, Background: d.sheet, Color: d.fg, PlaceholderColor: d.soft, CaretColor: d.blue}}
	actions := dynamic(func() node {
		s := get(d.workspace(true), id)
		if s == nil {
			return box(css{})
		}
		parts := []node{icon(i.SquareTerminal, 16, d.blue), text(toolName(s.Tool), 13, d.mid, true), gap(), d.symbol("latest-"+id, "回到最新", i.ArrowDown, func() { ref.ScrollToEnd(true) })}
		if s.Status == "running" || s.Status == "waiting" {
			parts = append(parts, d.symbol("stop-"+id, "停止本轮", i.CircleStop, func() { d.command(protocol.Command{Epoch: d.r.epoch, Op: "stop", Session: id, Turn: s.Turn}, nil) }))
		}
		label := "发送"
		if s.Status == "running" {
			label = "补充"
		}
		if s.Status == "waiting" {
			parts = append(parts, d.actionLink("pending-"+id, "处理请求", d.jump("inbox")))
		} else if s.Status == "running" && s.Tool != "codex" {
			parts = append(parts, text("可先写草稿", 12, d.soft, false))
		} else if s.Status == "running" || !active(s.Status) && s.Status != "offline" {
			parts = append(parts, d.button("send-"+id, label, i.ArrowUp, true, send))
		}
		return line(6, parts...)
	})
	style := d.border(d.sheet)
	style.Padding = c.Symmetric(7, 10)
	style.Margin = c.Edges{Left: pad, Right: pad, Top: 5, Bottom: pad * .8}
	style.CornerRadius = 13
	style.ShadowColor = c.RGBA(0x151f31, .07)
	style.ShadowRadius = 5
	return box(style, field, actions)
}
func (d desk) inbox() node {
	return colGrow(d.bar("待处理"), dynamic(func() node {
		var items []node
		for _, project := range d.all.Get().Projects {
			scoped := d
			scoped.r.epoch = project.Epoch
			for _, s := range project.Sessions {
				for _, p := range s.Pending {
					items = append(items, col(9, line(8, flexBox(short(project.Project+"  /  "+s.Title, 16, d.fg, true)), d.actionLink("origin-"+p.ID, "原会话", func() { d.selectProject(project.Epoch, "work", s.ID) })), scoped.approval(s, p)))
				}
			}
		}
		if len(items) == 0 {
			return d.empty(i.CircleCheck, "暂无待处理请求", "需要批准的命令和文件写入会显示在这里。", d.actionLink("goWork", "返回工作台", d.jump("work")))
		}
		return d.content(items...)
	}))
}
func (d desk) grid() node {
	return colGrow(d.bar("多窗会话", d.button("addGrid", "新建任务", i.Plus, false, d.jump("new"))), dynamic(func() node {
		// Keep editors mounted as tokens arrive: this signal changes only on membership changes.
		_ = d.members.Get()
		type slot struct{ epoch, id string }
		var ss []slot
		projects := d.all.GetUntracked().Projects
		for n := 0; ; n++ {
			more := false
			for _, p := range projects {
				if n < len(p.Sessions) {
					more = true
					ss = append(ss, slot{p.Epoch, p.Sessions[n].ID})
				}
			}
			if !more {
				break
			}
		}
		cols := 1
		if d.width >= 920 {
			cols = 2
		}
		if d.width >= 1430 {
			cols = 3
		}
		var rows []node
		for n := 0; n < len(ss); n += cols {
			var cards []node
			for j := n; j < min(n+cols, len(ss)); j++ {
				style := d.border(d.sheet)
				style.FlexGrow = 1
				style.FlexBasis = c.Pt(0)
				scoped := d
				scoped.r.epoch = ss[j].epoch
				cards = append(cards, box(style, scoped.chat(ss[j].id, true)))
			}
			if len(ss) <= cols && !d.small {
				return box(css{FlexGrow: 1, FlexBasis: c.Pt(0), Direction: c.Row, Gap: 12, Padding: c.All(12), Background: d.card}, cards...)
			}
			rows = append(rows, box(css{Height: c.Pt(406), Direction: c.Row, Gap: 12}, cards...))
		}
		if len(ss) == 0 {
			return d.empty(i.LayoutGrid, "暂无会话", "新建或恢复会话后可以并排查看输出。", d.actionLink("goWork", "返回工作台", d.jump("work")))
		}
		return scroll(box(css{Gap: 12, Padding: c.All(12), Background: d.card}, rows...))
	}))
}
