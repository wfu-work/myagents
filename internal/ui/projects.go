package ui

import (
	"fmt"
	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
	"myagents/internal/protocol"
	"strings"
)

func toolName(key string) string {
	switch key {
	case "codex":
		return "Codex"
	case "claude":
		return "Claude Code"
	case "antigravity":
		return "Antigravity"
	}
	return key
}

func (d desk) switcher() node {
	p := d.snap.GetUntracked()
	return press("switchProject", "切换项目", d.jump("projects"), css{Padding: c.Symmetric(8, 10), Background: d.tint, CornerRadius: 8}, line(7, icon(i.FolderGit2, 15, d.blue), flexBox(short(p.Project, 13, d.fg, true)), icon(i.ChevronDown, 15, d.blue)))
}
func (d desk) manageProject(remove string) {
	if d.busy.GetUntracked() || d.local == nil {
		return
	}
	path := strings.TrimSpace(d.path.GetUntracked())
	if path == "" && remove == "" {
		d.notice.Set("请先选择项目目录")
		return
	}
	ctx, b := d.ctx, d.local
	d.busy.Set(true)
	go func() {
		var id string
		var err error
		if remove == "" {
			id, err = b.Add(ctx, path)
		} else {
			err = b.Remove(ctx, remove)
		}
		d.cx.Post(func() {
			if d.ctx != ctx {
				return
			}
			d.busy.Set(false)
			if err != nil {
				d.notice.Set(err.Error())
				return
			}
			if remove != "" {
				r := d.nav.GetUntracked()
				r.remove = ""
				d.nav.Set(r)
				return
			}
			d.path.Set("")
			if projectBy(d.all.GetUntracked(), id) == nil {
				d.switching = id
			} else {
				d.selectProject(id, "work", "")
			}
		})
	}()
}
func (d desk) projects() node {
	var back node = d.button("projectBack", "返回", i.ArrowLeft, false, d.jump("work"))
	if d.r.epoch == "" {
		back = d.button("devicesEmpty", "设备", i.Monitor, false, d.jump("devices"))
	}
	body := []node{}
	if d.local != nil {
		pick := func() {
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
		intro := line(9, icon(i.FolderOpen, 17, d.blue), text("添加 Git 工作树", 16, d.fg, true), gap(), d.actionLink("pickMore", "选择目录", pick))
		body = append(body, d.frame(intro, line(10, flexBox(d.input("extraPath", "仓库的绝对路径", d.path, 44, false)), d.button("addProject", "添加项目", i.Plus, true, func() { d.manageProject("") })), text("每个工作树可以同时运行一个任务。已配对的手机将能操作新项目。", 13, d.mid, false)))
	}
	body = append(body, dynamic(func() node {
		ps := d.all.Get().Projects
		running, pending := 0, 0
		for _, p := range ps {
			for _, s := range p.Sessions {
				if active(s.Status) {
					running++
				}
				pending += len(s.Pending)
			}
		}
		items := []node{line(7, dot(d.good), text(fmt.Sprintf("%d 个项目", len(ps)), 15, d.fg, true), gap(), text(fmt.Sprintf("%d 运行中    %d 待批准", running, pending), 13, d.mid, true))}
		if len(ps) == 0 {
			items = append(items, text("暂无项目，在电脑上添加 Git 工作树后将自动同步。", 14, d.soft, false))
		}
		for n, p := range ps {
			fg := d.mid
			summary := "待命"
			var latest *protocol.Session
			for j, s := range p.Sessions {
				if active(s.Status) {
					latest = &p.Sessions[j]
					fg = d.good
					summary = toolName(s.Tool) + " · 运行中"
					if len(s.Pending) > 0 {
						summary = "待批准"
						fg = d.warn
					}
					break
				}
			}
			if latest == nil && len(p.Sessions) > 0 {
				latest = &p.Sessions[0]
			}
			if p.Epoch == d.r.epoch {
				summary = "当前  ·  " + summary
			}
			title := line(9, icon(i.FolderGit2, 20, d.blue), flexBox(short(p.Project, 17, d.fg, true)), text(summary, 12, fg, true))
			meta := line(6, icon(i.GitBranch, 14, d.soft), flexBox(short(p.Branch, 13, d.mid, false)), text(fmt.Sprintf("%d 会话   %d 变更", len(p.Sessions), len(p.Files)), 13, d.mid, false))
			parts := []node{title, meta}
			if latest != nil {
				msg := latest.Title
				if l := len(latest.Messages); l != 0 {
					msg = latest.Messages[l-1].Text
				}
				parts = append(parts, short(msg, 13, d.mid, false))
			}
			var actions []node
			if d.local != nil {
				actions = append(actions, d.symbol(fmt.Sprint("remove", n), "关闭项目", i.X, func() { r := d.r; r.remove = p.Epoch; d.nav.Set(r) }))
			}
			actions = append(actions, gap(), d.actionLink(fmt.Sprint("detail", n), "项目详情", func() { d.selectProject(p.Epoch, "project", "") }), d.button(fmt.Sprint("enter", n), "打开任务", i.ArrowUpRight, false, func() { d.selectProject(p.Epoch, "work", "") }))
			parts = append(parts, line(13, actions...))
			if d.r.remove == p.Epoch && d.local != nil {
				parts = append(parts, d.rule(), text("关闭后会从后台和手机移除此项目。磁盘文件、审查记录和工具历史将保留。", 13, d.warn, false), line(9, gap(), d.button("keep", "取消", nil, false, func() { r := d.r; r.remove = ""; d.nav.Set(r) }), d.button("closeProject", "确认关闭", nil, true, func() { d.manageProject(p.Epoch) })))
			}
			items = append(items, d.frame(parts...))
		}
		return col(15, items...)
	}))
	return colGrow(d.bar("全部项目", back), d.content(body...))
}
