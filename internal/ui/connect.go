package ui

import (
	"strings"

	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
)

// Phones start here. On a desktop this form is only opened explicitly.
func (d desk) welcome() node {
	pad := d.inset()
	panel := d.border(d.sheet)
	panel.Padding = c.All(pad)
	panel.Gap = 21
	panel.Width = c.Pct(100)
	panel.MaxWidth = c.Pt(550)
	panel.AlignSelf = c.AlignCenter
	return scroll(box(css{Padding: c.Symmetric(pad*1.8, pad)}, box(panel,
		line(11, brand(36), text("MyAgents", 24, d.fg, true)),
		text("连接电脑", 20, d.fg, true),
		text("在电脑的 MyAgents 里打开「手机配对」，选择连接方式，再扫描电脑上的二维码。", 14, d.mid, false),
		d.connectionForm())))
}

func (d desk) connectPage() node {
	back := func() {
		if d.backend == nil {
			d.cancelPendingConnect()
			d.address.Set("")
			d.startLocal()
		} else {
			d.jump("work")()
		}
	}
	header := d.bar("连接其他电脑", d.button("localBack", "返回本机", i.ArrowLeft, false, back))
	return colGrow(header, d.centerContent(
		col(12, line(10, icon(i.MonitorUp, 22, d.blue), text("在另一台电脑上生成配对码", 18, d.fg, true)),
			text("打开那台电脑的 MyAgents，进入「手机配对」，开启共享后点击「复制配对内容」。", 15, d.mid, false),
			text("在下方粘贴完整内容，或用这台电脑的摄像头扫码。连接成功后切换到远程工作区，本机任务会继续运行。", 14, d.mid, false)),
		d.connectionForm()))
}

func (d desk) connectionForm() node {
	return dynamic(func() node {
		if d.waitingReconnect.Get() || d.busy.Get() {
			return col(12, text("正在连接电脑…", 16, d.fg, true), d.button("cancelConnect", "取消连接", i.X, false, d.cancelPendingConnect))
		}
		var items []node
		if d.remembered.Get() {
			items = append(items, d.button("reconnect", "重新连接已配对的电脑", i.Monitor, true, func() { d.begin("__saved__", true) }),
				d.actionLink("forget", "忘记这台电脑", func() {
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
		}
		scan := func() {
			d.cx.ScanCode(c.ScanOptions{}, func(code *c.ScannedCode, e error) {
				if d.nav.GetUntracked().page != d.r.page {
					return
				}
				if e != nil {
					d.notice.Set(e.Error())
					return
				}
				if code != nil {
					d.begin(code.Text, true)
				}
			})
		}
		connect := func() {
			value := strings.TrimSpace(d.address.GetUntracked())
			if value == "" {
				d.notice.Set("请先粘贴另一台电脑的配对内容")
				return
			}
			d.begin(value, true)
		}
		camera := d.cx.Env().CanScanCode()
		if !d.onDesktop && camera {
			items = append(items, d.button("scan", "扫描配对码", i.ScanLine, true, scan))
		}
		items = append(items, d.input("invite", "粘贴一次性配对内容", d.address, 46, false))
		submit := d.button("connect", "连接工作区", i.Link, d.onDesktop || !camera, connect)
		if d.onDesktop && camera {
			items = append(items, line(12, d.button("scan", "扫描配对码", i.ScanLine, false, scan), gap(), submit))
		} else {
			items = append(items, submit)
		}
		return col(14, items...)
	})
}
