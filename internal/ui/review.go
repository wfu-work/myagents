package ui

import (
	"fmt"
	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
	"myagents/internal/protocol"
	"strings"
)

func (d desk) fileRow(f protocol.File) node {
	sym, fg := i.FileDiff, d.mid
	if f.Read {
		sym = i.CircleCheck
		fg = d.good
	}
	if f.Warning != "" {
		sym = i.CircleAlert
		fg = d.warn
	}
	bg := d.card
	if d.r.page == "review" && f.Path == d.r.path {
		bg = d.tint
	}
	return press("file-"+f.Path, f.Path, d.inspect(f), css{Padding: c.Symmetric(13, 10), CornerRadius: 8, Background: bg, Hover: &css{Background: d.active}}, line(7, icon(sym, 15, fg), flexBox(short(f.Path, 13, d.fg, true)), text(fmt.Sprintf("+%d", f.Added), 12, d.good, true), text(fmt.Sprintf("−%d", f.Removed), 12, d.red, true)))
}
func (d desk) refresh() node {
	return d.symbol("refresh", "刷新 Git 差异", i.RotateCcw, func() { d.command(protocol.Command{Epoch: d.r.epoch, Op: "refresh"}, nil) })
}
func (d desk) files(s *protocol.Snapshot) node {
	var items []node
	read, plus, minus := 0, 0, 0
	if s.Warning != "" {
		items = append(items, text(s.Warning, 13, d.warn, false))
	}
	for _, f := range s.Files {
		if f.Read {
			read++
		}
		plus += f.Added
		minus += f.Removed
		items = append(items, d.fileRow(f))
	}
	if len(s.Files) == 0 {
		items = append(items, text("当前没有可预览的工作区差异。", 14, d.mid, false))
	}
	return col(11, line(7, text(fmt.Sprintf("已审 %d / %d", read, len(s.Files)), 13, d.mid, true), gap(), text(fmt.Sprintf("+%d", plus), 13, d.good, true), text(fmt.Sprintf("−%d", minus), 13, d.red, true)), col(6, items...))
}
func findFile(s *protocol.Snapshot, path string) *protocol.File {
	for i := range s.Files {
		if s.Files[i].Path == path {
			return &s.Files[i]
		}
	}
	return nil
}
func (d desk) project() node {
	return colGrow(d.bar("项目", d.actionLink("manage", "全部项目", d.jump("projects")), d.refresh(), d.button("createHere", "新建任务", i.Plus, true, d.jump("new"))), dynamic(func() node {
		s := d.snap.Get()
		devicePage, deviceTitle := "devices", "远程电脑"
		if d.local != nil {
			devicePage, deviceTitle = "computer", "我的电脑"
		}
		title := line(12, box(css{Background: d.primary(), Padding: c.All(11), CornerRadius: 11}, icon(i.FolderGit2, 24, ink)), flexBox(col(4, short(s.Project, 21, d.fg, true), line(5, icon(i.GitBranch, 14, d.soft), short(s.Branch, 13, d.mid, false)))), d.actionLink("currentHost", deviceTitle, d.jump(devicePage)))
		head := line(7, text("工作区变更", 17, d.fg, true), gap(), d.actionLink("openDiff", "查看差异", d.jump("review")))
		var tasks []node
		for _, item := range s.Sessions {
			tasks = append(tasks, d.sessionRow(item))
		}
		if len(tasks) == 0 {
			tasks = append(tasks, text("尚未打开会话", 13, d.soft, false))
		}
		main := col(15, head, text("相对 HEAD 的工作区差异，包含原有修改及未跟踪文件。", 13, d.soft, false), d.files(s), d.rule(), text("审查意见", 17, d.fg, true), d.notes(s))
		rail := col(8, text("关联会话", 17, d.fg, true), col(5, tasks...))
		if d.width >= 1080 {
			return d.content(title, d.rule(), box(css{Direction: c.Row, Gap: 30}, flexBox(main), box(css{Width: c.Pt(325), Padding: c.Edges{Left: 23}, Borders: c.Edges{Left: .5}, BorderColor: d.line}, rail)))
		}
		return d.content(title, d.rule(), main, d.rule(), rail)
	}))
}
func (d desk) carry(id, body string) {
	if get(d.snap.GetUntracked(), id) == nil {
		d.notice.Set("请先在电脑上恢复原会话")
		return
	}
	field := d.draft("send:" + id)
	field.Set(strings.TrimSpace(field.GetUntracked() + "\n" + body))
	d.focus(id)()
}
func (d desk) notes(s *protocol.Snapshot) node {
	var items []node
	for _, n := range s.Notes {
		file := findFile(s, n.Path)
		open := file != nil && file.Revision == n.Revision
		label := n.Path + " · " + n.Location
		var target node
		if open {
			target = press("note-"+n.ID, label, func() {
				r := d.r
				r.page = "review"
				r.path = n.Path
				r.revision = n.Revision
				r.detail = true
				r.line = n.Line
				d.nav.Set(r)
			}, css{Padding: c.Symmetric(6, 0)}, short(label, 13, d.blue, true))
		} else {
			target = text(label+" · 旧版本", 13, d.warn, true)
		}
		action := "标记解决"
		if n.Resolved {
			action = "重新打开"
		}
		actions := []node{}
		if open && get(s, n.Session) != nil {
			actions = append(actions, d.actionLink("carry-"+n.ID, "带回对话", func() { d.carry(n.Session, n.Draft()) }))
		}
		actions = append(actions, gap(), d.button("resolve-"+n.ID, action, nil, false, func() {
			d.command(protocol.Command{Epoch: d.r.epoch, Op: "resolve", NoteID: n.ID, Value: !n.Resolved}, nil)
		}))
		content := []node{target}
		if n.Quote != "" {
			content = append(content, mono(n.Quote, 12, d.soft))
		}
		content = append(content, text(n.Text, 14, d.fg, false), line(7, actions...), d.rule())
		items = append(items, col(7, content...))
	}
	if len(items) == 0 {
		return text("在差异页选择一行并保存意见，之后可在这里跟进。", 13, d.soft, false)
	}
	return col(15, items...)
}
func (d desk) review() node {
	rail := dynamic(func() node { return scroll(box(css{Padding: c.All(14), Gap: 14}, d.files(d.snap.Get()))) })
	var head node
	if d.small && d.r.detail {
		head = d.bar("审查", d.refresh(), d.button("files", "文件列表", i.ArrowLeft, false, d.jump("review")))
	} else {
		head = d.bar("变更审查", d.refresh(), d.actionLink("openNotes", "项目意见", d.jump("project")))
	}
	if d.small && !d.r.detail {
		return colGrow(head, rail)
	}
	detail := dynamic(func() node {
		// Rebuild only on file changes. Incoming tokens should not interrupt comments.
		_ = d.manifest.Get()
		s := d.snap.GetUntracked()
		if len(s.Files) == 0 {
			return d.empty(i.CheckCheck, "没有可审阅的差异", "文件修改后可刷新工作区。", d.actionLink("backProject", "返回项目", d.jump("project")))
		}
		f := findFile(s, d.r.path)
		if d.r.path == "" {
			f = &s.Files[0]
		}
		if f == nil {
			return text("此文件已移出变更列表。", 14, d.mid, false)
		}
		if d.r.path != "" && d.r.revision != f.Revision {
			return d.empty(i.FileDiff, "文件已经变化", "原有意见保留在旧版本，请重新选择代码行。", d.button("reloadDiff", "查看新版本", i.RotateCcw, false, d.inspect(*f)))
		}
		return d.diff(*f)
	})
	if d.small {
		return colGrow(head, detail)
	}
	return colGrow(head, box(css{Direction: c.Row, FlexBasis: c.Pt(0), FlexGrow: 1}, box(css{Width: c.Pt(d.railWidth()), Borders: c.Edges{Right: .6}, BorderColor: d.line}, rail), flexBox(detail)))
}
func (d desk) diff(f protocol.File) node {
	pad := d.inset()
	label := "标记已审"
	if f.Read {
		label = "撤销已审"
	}
	top := box(css{Padding: c.Symmetric(10, pad)}, line(7, flexBox(short(f.Path, 15, d.fg, true)), d.button("mark", label, i.CheckCheck, false, func() {
		d.command(protocol.Command{Epoch: d.r.epoch, Op: "read", Path: f.Path, Revision: f.Revision, Value: !f.Read}, nil)
	})))
	if f.Warning != "" {
		return d.empty(i.FileDiff, f.Path, f.Warning, d.actionLink("projectWarning", "查看项目", d.jump("project")))
	}
	key := "line:" + f.Revision
	selection := d.draft(key)
	if d.r.line != 0 {
		selection.Set(fmt.Sprint(d.r.line))
	}
	rows := protocol.Rows(f.Diff)
	code := c.List{TestID: "diff", Count: func() int { return len(rows) }, EstimatedSize: 30, Style: css{FlexGrow: 1, FlexBasis: c.Pt(0), Padding: c.Symmetric(4, pad)},
		Row: func(_ *c.Scope, r c.ListRow) node {
			return dynamic(func() node {
				idx := r.Index()
				if idx < 0 || idx >= len(rows) {
					return box(css{})
				}
				l := rows[idx]
				bg, fg, marker := d.sheet, d.fg, d.soft
				switch l.Sign {
				case "@":
					return box(css{Background: d.card, Padding: c.Symmetric(6, 8)}, mono(l.Body, 12, d.mid))
				case "+":
					bg = c.RGB(0xe7f7ee)
					marker = d.good
					if d.dark {
						bg = c.RGB(0x19382d)
					}
				case "-":
					bg = c.RGB(0xffeeee)
					marker = d.red
					if d.dark {
						bg = c.RGB(0x43292c)
					}
				}
				key := fmt.Sprint(l.Index)
				if selection.Get() == key {
					bg = d.tint
					fg = d.blue
				}
				number := func(n int) string {
					if n == 0 {
						return "    "
					}
					return fmt.Sprintf("%4d", n)
				}
				gutter := number(l.Old) + " " + number(l.New)
				height := pts(25)
				if d.small {
					gutter = number(max(l.Old, l.New))
					if l.New > 0 {
						gutter = number(l.New)
					}
					height = 44
				}
				choose := func() {
					if selection.GetUntracked() == key {
						selection.Set("")
					} else {
						selection.Set(key)
					}
				}
				return press("row-"+key, l.Location(), choose, css{Direction: c.Row, AlignItems: c.AlignCenter, Padding: c.Symmetric(3, 8), Gap: 9, MinHeight: c.Pt(height), Background: bg, Hover: &css{Background: d.tint}}, mono(gutter, 11, d.soft), mono(l.Sign, 12, marker), flexBox(mono(l.Body, 13, fg)))
			})
		}}
	current := func(key string) protocol.Row {
		for _, r := range rows {
			if fmt.Sprint(r.Index) == key {
				return r
			}
		}
		return protocol.Row{}
	}
	location := dynamic(func() node {
		row := current(selection.Get())
		s := get(d.snap.Get(), d.r.sel)
		title := "未选会话"
		if s != nil {
			title = "关联 · " + s.Title
		}
		return line(6, icon(i.MessageSquareCode, 15, d.mid), text(row.Location(), 13, d.mid, true), gap(), short(title, 12, d.soft, false))
	})
	field := d.draft("note:" + f.Revision)
	save := func(carry bool) func() {
		return func() {
			row := current(selection.GetUntracked())
			value := strings.TrimSpace(field.GetUntracked())
			if value == "" {
				d.notice.Set("先填写审查意见")
				return
			}
			if carry && d.r.sel == "" {
				d.notice.Set("请先选择或恢复一个会话")
				return
			}
			n := protocol.Note{Path: f.Path, Line: row.Index, Location: row.Location(), Quote: row.Body, Text: value}
			d.command(protocol.Command{Epoch: d.r.epoch, Op: "note", Session: d.r.sel, Path: f.Path, Revision: f.Revision, Line: row.Index, Text: value}, func(_ protocol.Result) {
				if value == strings.TrimSpace(field.GetUntracked()) {
					field.Set("")
				}
				if carry {
					d.carry(d.r.sel, n.Draft())
				} else {
					d.jump("project")()
				}
			})
		}
	}
	actions := line(9, d.button("save", "保存到项目", nil, false, save(false)), gap(), d.button("attach", "带回对话", i.ArrowUpRight, true, save(true)))
	return colGrow(top, code, box(css{Padding: c.Symmetric(14, pad), Gap: 10, Borders: c.Edges{Top: .6}, BorderColor: d.line}, location, d.input("comment", "输入意见，带回后由你确认发送…", field, 48, true), actions))
}
