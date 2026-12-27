package ui

import (
	"os"

	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
)

// The open folder uses the same three colors as the brand mark.
var projectFolder = c.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 260 170">
<path fill="#267DF5" fill-opacity=".09" d="M24 94C24 43 84 5 138 8c67 4 106 34 104 86-2 45-50 67-110 67S24 142 24 94Z"/>
<g transform="rotate(-6 128 89)">
<path fill="#2338AC" d="M50 48Q50 38 60 38H102L115 51H193Q203 51 203 61V129Q203 140 192 140H61Q50 140 50 129Z"/>
<rect x="70" y="48" width="117" height="76" rx="7" fill="#9CCBFF" transform="rotate(9 128 82)"/>
<rect x="69" y="39" width="112" height="80" rx="7" fill="#fff" transform="rotate(2 128 82)"/>
<path d="M85 53H114M85 61H135" stroke="#98C2FA" stroke-width="4" stroke-linecap="round"/>
<path fill="#007AFF" d="M50 130 61 78Q63 69 73 69H208Q219 69 217 80L204 132Q202 141 191 141H61Q49 141 50 130Z"/>
<path fill="none" stroke="white" stroke-width="5" stroke-linejoin="round" stroke-linecap="round" d="M114 95 101 105 112 115M149 95 161 105 147 115M138 90 125 120"/>
</g>
<circle cx="202" cy="119" r="23" fill="#00BFA7"/>
<path stroke="#fff" stroke-width="4" stroke-linecap="round" d="M202 110V128M193 119H211"/>
<path stroke="#00BFA7" stroke-width="3" stroke-linecap="round" d="M36 53V65M30 59H42"/>
<circle cx="217" cy="29" r="4" fill="#77ACFF"/><circle cx="25" cy="120" r="3" fill="#77ACFF"/>
</svg>`))

func (d desk) centerContent(kids ...node) node {
	pad := d.inset()
	return scroll(box(css{Padding: c.Symmetric(pad*1.4, pad), Gap: 28, Width: c.Pct(100), MaxWidth: c.Pt(864), AlignSelf: c.AlignCenter}, kids...))
}

func (d desk) localMode() bool { return d.onDesktop && (d.local != nil || d.backend == nil) }

func (d desk) machineName() string {
	if name := d.snap.GetUntracked().Machine; name != "" {
		return name
	}
	if d.localMode() {
		if host, _ := os.Hostname(); host != "" {
			return host
		}
		return "这台电脑"
	}
	return "远程电脑"
}

func (d desk) hostStatus() node {
	return dynamic(func() node {
		label, fg := "后台运行中", d.good
		switch {
		case d.backend == nil:
			label, fg = "后台未连接", d.warn
			if d.busy.Get() {
				label, fg = "正在连接", d.blue
			}
		case d.connection.Get() != "" && !d.waitingReconnect.Get():
			label, fg = "正在重连", d.warn
		case d.local == nil:
			label = "远程已连接"
		}
		return line(7, dot(fg), text(label, 13, fg, true))
	})
}

func (d desk) toolList() node {
	tools := d.snap.GetUntracked().Tools
	if len(tools) == 0 {
		return text("打开项目后可以查看可用的编程工具。", 14, d.mid, false)
	}
	var rows []node
	for _, tool := range tools {
		mark := i.SquareTerminal
		switch tool.ID {
		case "claude":
			mark = i.Command
		case "antigravity":
			mark = i.Orbit
		}
		status, fg := "未检测到", d.soft
		if tool.Available {
			status, fg = "已检测到", d.good
		}
		if d.r.epoch != "" {
			status = "未连接"
			if tool.Available {
				status = "可用"
			}
		}
		name := toolName(tool.ID)
		if d.small {
			rows = append(rows, line(10, icon(mark, 18, d.mid), flexBox(text(name, 14, d.fg, true)), dot(fg), text(status, 13, fg, false)))
		} else {
			rows = append(rows, flexBox(line(12, icon(mark, 22, d.mid), col(4, text(name, 15, d.fg, true), line(6, dot(fg), text(status, 12, fg, false))))))
		}
	}
	if d.small {
		return col(20, rows...)
	}
	return line(14, rows...)
}

func (d desk) connectionRow(id, title, desc string, draw svg, page string) node {
	return press(id, title, d.jump(page), css{Padding: c.Symmetric(15, 10), CornerRadius: 9, Hover: &css{Background: d.card}},
		line(16, icon(draw, 22, d.blue), flexBox(col(5, text(title, 15, d.fg, true), text(desc, 13, d.mid, false))), icon(i.ChevronRight, 17, d.soft)))
}

func (d desk) computerPanel() node {
	name := line(8, icon(i.Laptop, 19, d.mid), text("我的电脑", 16, d.fg, true), gap(), short(d.machineName(), 14, d.mid, false))
	if d.small {
		name = col(6, text("我的电脑", 16, d.fg, true), short(d.machineName(), 14, d.mid, false))
	}
	return col(22, name, box(css{Padding: c.All(20), CornerRadius: 12, Background: d.card}, d.toolList()))
}

func (d desk) localHome() node {
	header := d.bar("工作台", d.hostStatus())
	if d.r.page == "computer" {
		header = d.bar("我的电脑", d.hostStatus())
	}
	if d.backend == nil {
		return colGrow(header, d.centerContent(dynamic(func() node {
			if d.busy.Get() {
				return line(10, brand(30), text("正在连接本机后台…", 17, d.mid, true))
			}
			return col(16, line(12, brand(32), text(d.machineName(), 19, d.fg, true)), text("暂时无法连接本机后台", 24, d.fg, true),
				text("请运行安装包中的 scripts/install-macos.command，启动服务后重试。", 14, d.mid, false),
				line(12, d.button("retryLocal", "重新连接", i.RotateCw, true, d.startLocal), d.actionLink("offlineRemote", "连接其他电脑", d.jump("connect"))))
		})))
	}
	body := []node{}
	if d.r.epoch == "" {
		size := pts(30)
		if d.small {
			size = 23
		}
		add := press("pickProject", "添加项目", d.pickProject, css{Height: c.Pt(42), Padding: c.Symmetric(0, 19), Direction: c.Row, AlignItems: c.AlignCenter, Gap: 9, CornerRadius: 9, Background: d.primary(), Hover: &css{Background: c.RGB(0x145fc9)}}, icon(i.FolderPlus, 18, ink), text("添加项目", 15, ink, true))
		hero := col(12, text("从本机项目开始", size, d.fg, true),
			text("选择一个受信任的 Git 仓库，开始编程任务、查看输出和审查代码。", 15, d.mid, false),
			box(css{Padding: c.Edges{Top: 12}}, line(18, add, d.actionLink("manual", "输入路径", d.jump("add")))))
		if d.small {
			body = append(body, hero)
		} else {
			body = append(body, line(18, flexBox(hero), c.Icon{SVG: projectFolder, Style: css{FontSize: 154}}))
		}
		body = append(body, d.rule())
	}
	body = append(body, d.computerPanel(), col(4, text("跨设备连接", 16, d.fg, true),
		d.connectionRow("pairPhone", "手机配对", "在这里生成配对码，用手机操作这台电脑。", i.Smartphone, "devices"), d.rule(),
		d.connectionRow("linkComputer", "连接其他电脑", "使用另一台电脑生成的配对码，访问它的工作区。", i.MonitorUp, "connect")))
	if d.r.epoch == "" {
		body = append(body, d.recentProjects())
	}
	return colGrow(header, d.centerContent(body...))
}

func (d desk) remoteEmpty() node {
	return colGrow(d.bar("工作台", d.hostStatus()), d.centerContent(
		line(10, icon(i.MonitorCheck, 22, d.good), text(d.machineName(), 19, d.fg, true)),
		text("这台电脑还没有项目", 20, d.fg, true),
		text("在这台电脑的 MyAgents 工作台点击「添加项目」。添加成功后，这里会自动显示它的任务。", 15, d.mid, false),
		line(8, d.button("remoteDevices", "管理连接", i.MonitorSmartphone, false, d.jump("devices")), gap())))
}
