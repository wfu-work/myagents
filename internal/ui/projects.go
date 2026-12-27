package ui

import (
	"encoding/json"
	"fmt"
	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
	"myagents/internal/protocol"
	"path/filepath"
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

const (
	lastProjectKey = "myagents.local.last"
	recentKey      = "myagents.local.recent"
)

func loadRecent(storage c.Storage) []string {
	var paths []string
	raw, _ := storage.GetItem(recentKey)
	if json.Unmarshal([]byte(raw), &paths) != nil {
		return nil
	}
	return paths
}

func (a *app) rememberPath(path string, keep bool) {
	paths := make([]string, 0, 8)
	if keep {
		paths = append(paths, path)
	}
	for _, old := range a.recent.GetUntracked() {
		if old != path && len(paths) < 8 {
			paths = append(paths, old)
		}
	}
	raw, _ := json.Marshal(paths)
	_ = a.cx.Storage().SetItem(recentKey, string(raw))
	a.recent.Set(paths)
}

func (d desk) pickProject() {
	if d.local == nil || d.busy.GetUntracked() {
		return
	}
	ctx := d.ctx
	d.cx.PickDirectories(c.PickDirectoriesOptions{Title: "选择受信任的 Git 仓库根目录", Button: "选择项目"}, func(list []c.Directory, err error) {
		if ctx != d.ctx {
			return
		}
		if err != nil {
			d.notice.Set(err.Error())
			return
		}
		if len(list) == 0 {
			return
		}
		d.path.Set(list[0].Path)
		// Confirm the directory before granting an already paired device access.
		if d.r.page == "add" || d.shareInfo.GetUntracked().Enabled {
			d.jump("add")()
			return
		}
		d.manageProject("")
	})
}

func (d desk) recentProjects() node {
	return dynamic(func() node {
		paths := d.recent.Get()
		if len(paths) == 0 {
			return box(css{})
		}
		rows := []node{text("最近打开", 16, d.fg, true)}
		for j, path := range paths {
			open := func() {
				d.path.Set(path)
				d.jump("add")()
			}
			item := press(fmt.Sprint("recent", j), filepath.Base(path), open, css{Padding: c.All(10), CornerRadius: 8, Hover: &css{Background: d.card}},
				line(12, icon(i.FolderGit2, 18, d.blue), flexBox(col(3, short(filepath.Base(path), 14, d.fg, true), short(path, 12, d.soft, false))), icon(i.ChevronRight, 15, d.soft)))
			rows = append(rows, line(5, flexBox(item), d.symbol(fmt.Sprint("forgetPath", j), "从最近记录移除", i.X, func() { d.rememberPath(path, false) })))
		}
		return col(6, rows...)
	})
}

func (d desk) addProject() node {
	submit := func() { d.manageProject("") }
	choose := d.button("pick", "选择目录", i.FolderOpen, false, d.pickProject)
	input := d.input("extraPath", "输入 Git 仓库的完整路径", d.path, 44, false)
	field := line(12, flexBox(input), choose)
	if d.small {
		field = col(10, input, choose)
	}
	form := col(16, text("项目文件夹", 18, d.fg, true),
		text("选择受信任的 Git 仓库或工作树根目录。启动任务后，编程工具可以修改其中的文件。", 14, d.mid, false),
		field, dynamic(func() node {
			if d.shareInfo.Get().Enabled {
				return text("已开启共享，配对设备也能查看和操作这个项目。", 13, d.warn, true)
			}
			return box(css{})
		}), line(8, gap(), d.button("addProject", "打开项目", i.ArrowRight, true, submit)))
	return colGrow(d.bar("添加项目", d.button("back", "返回工作台", i.ArrowLeft, false, d.jump("work"))), d.centerContent(form, d.recentProjects()))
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
	d.notice.Set("")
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
			d.rememberPath(path, true)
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
	actions := []node{d.button("projectBack", "返回", i.ArrowLeft, false, d.jump("work"))}
	if d.local != nil {
		actions = append(actions, d.button("toAdd", "添加项目", i.Plus, true, d.jump("add")))
	}
	body := []node{}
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
			hint := "在主机上添加项目后，这里会自动同步。"
			if d.local != nil {
				hint = "点击右上角「添加项目」，打开本机的 Git 仓库。"
			}
			items = append(items, text(hint, 14, d.soft, false))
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
	if d.local != nil {
		body = append(body, d.recentProjects())
	}
	return colGrow(d.bar("全部项目", actions...), d.content(body...))
}
