package ui

import (
	"context"
	"fmt"
	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
	"myagents/internal/remote"
	"net"
	"reflect"

	"time"
)

func (a *app) monitorSharing(ctx context.Context) {
	if ctx != a.ctx || ctx.Err() != nil || a.local == nil {
		return
	}
	if !a.tunneling.GetUntracked() {
		a.sharing("info", "")
	}
	a.cx.Run(func() { a.cx.AfterFunc(2500*time.Millisecond, func() { a.monitorSharing(ctx) }) })
}
func (a *app) sharing(action, ip string) {
	ctx, b := a.ctx, a.local
	if b == nil {
		return
	}
	if a.tunneling.GetUntracked() {
		return
	}
	if action != "info" {
		a.tunneling.Set(true)
	}
	a.shareSeq++
	seq := a.shareSeq
	go func() {
		state, e := b.Sharing(ctx, action, ip)
		a.cx.Post(func() {
			if ctx != a.ctx || seq != a.shareSeq {
				return
			}
			a.tunneling.Set(false)
			if e != nil {
				if action != "info" {
					a.notice.Set(e.Error())
				}
				return
			}
			if !reflect.DeepEqual(*a.shareInfo.GetUntracked(), state) {
				a.shareInfo.Set(&state)
			}
		})
	}()
}
func (d desk) devices() node {
	state := d.snap.GetUntracked()
	label := state.Project
	if d.local != nil {
		label = "这台电脑"
	} else if label == "" {
		label = "远程工作区"
	}
	meta := line(11, icon(i.Monitor, 26, d.blue), flexBox(col(3, short(d.machineName(), 18, d.fg, true), short(label, 13, d.mid, false))), d.hostStatus())
	body := dynamic(func() node {
		if d.local == nil {
			return col(10, text("远程工作区", 17, d.fg, true), text("已与电脑建立加密连接。电脑重启或网络波动后将自动重连，无需反复扫码。在电脑上关闭共享可立即撤销此设备的远程权限。", 14, d.mid, false))
		}
		if d.tunneling.Get() {
			return line(9, icon(i.Wifi, 17, d.blue), text("正在更新连接，外网通道最多需要半分钟…", 14, d.mid, true))
		}
		if info := d.shareInfo.Get(); info.Enabled {
			code := info.Invite
			stop := d.button("revoke", "关闭共享并撤销连接", i.Unlink, false, func() { d.sharing("stop", "") })
			if info.Paired {
				if info.Tunnel {
					statusLine := info.Address
					if info.Status != "" {
						statusLine += " · " + info.Status
					}
					return col(14, text("外网设备已配对", 17, d.fg, true), text(statusLine, 13, d.good, true), text("桌面应用退出或电脑重启后，后台服务会自动恢复同一外网通道，配对设备可自动重连。授权有效期最长一年。", 14, d.mid, false), stop)
				}
				return col(16, text("一台设备已配对", 17, d.fg, true), text(info.Address+" · 退出桌面端或重启电脑后共享自动恢复。授权涵盖当前及以后添加的项目，最长一年。", 14, d.mid, false), stop)
			}
			if code == "" {
				return col(10, text(info.Address, 14, d.warn, false), stop)
			}
			var image node = text("二维码无法显示，请复制配对内容。", 14, d.warn, false)
			{
				if png := info.Image; len(png) > 0 {
					size := min(372, d.width-65)
					image = c.Image{Source: c.ImageSource{Data: png}, Style: css{Width: c.Pt(size), Height: c.Pt(size), AlignSelf: c.AlignCenter}}
				}
			}
			copyKey := func() {
				d.cx.SetClipboard(code, c.ClipboardOptions{Sensitive: true, Expire: 90 * time.Second})
				d.notice.Set("已复制，配对内容仅供你自己的设备使用")
			}
			return col(10, text("在另一台设备上扫码或粘贴配对内容", 17, d.fg, true), text("配对码在 3 分钟内有效，仅可使用一次。请勿截图转发。", 13, d.mid, false), image, line(8, d.button("copyInvite", "复制配对内容", i.Copy, false, copyKey), gap(), stop))
		}
		items := []node{text("用手机操作这台电脑", 18, d.fg, true), text("选择下方一种方式生成二维码，再用手机上的 MyAgents 扫码。配对设备可访问当前和以后添加的所有项目、发起任务和审批操作。仅授权自己的设备。", 14, d.mid, false)}
		items = append(items, d.frame(line(8, icon(i.Globe, 18, d.blue), text("外网连接", 16, d.fg, true)), text("适合外出时使用。通过 srv.us 建立加密通道，切换网络或重启电脑后可自动重连。", 13, d.mid, false), d.button("relay", "开启外网连接", i.QrCode, true, func() { d.sharing("relay", "") })))

		items = append(items, d.rule(), text("局域网与私有组网", 16, d.fg, true), text("同一 Wi-Fi 可直接连接。长期跨网访问时，在两端登录同一个 Tailscale 网络，选择下方组网地址。", 13, d.mid, false))
		ips := addresses()
		for n, ip := range ips {
			label := ip
			if remote.MeshIP(net.ParseIP(ip)) {
				label = "组网 · " + ip
			}
			items = append(items, line(10, icon(i.Wifi, 17, d.mid), flexBox(short(label, 14, d.fg, true)), gap(), d.button(fmt.Sprint("share", n), "开启共享", i.QrCode, true, func() { d.sharing("start", ip) })))
		}
		if len(ips) == 0 {
			items = append(items, text("没有可用的私网 IPv4 地址，请先连接局域网。", 13, d.warn, false))
		}
		return col(14, items...)
	})
	notifications := d.actionLink("manageAlerts", "通知与手机推送", d.jump("alerts"))
	if d.local != nil {
		return colGrow(d.bar("手机配对", d.button("pairBack", "返回工作台", i.ArrowLeft, false, d.jump("work"))), d.centerContent(meta, d.rule(), body, d.rule(), notifications))
	}
	exit := "断开工作区"
	if d.onDesktop {
		exit = "返回本机"
	}
	close := d.button("disconnect", exit, i.LogOut, false, func() { r := d.r; r.confirm = true; d.nav.Set(r) })
	if d.r.confirm {
		warning := "断开会清除这台设备上未发送的远程草稿，远程任务会继续运行。"
		close = col(10, text(warning, 14, d.warn, false), line(8, d.button("cancel", "取消", nil, false, d.jump("devices")), d.button("confirm", "确认断开", nil, true, d.disconnect)))
	}
	return colGrow(d.bar("远程电脑"), d.centerContent(meta, d.rule(), body, d.rule(), notifications, close))
}
func (d desk) history() node {
	return colGrow(d.bar("活动记录"), dynamic(func() node {
		var items []node
		for _, s := range d.snap.Get().Sessions {
			items = append(items, line(7, flexBox(short(s.Title, 16, d.fg, true)), d.actionLink("origin-"+s.ID, "回到对话", d.focus(s.ID))))
			for j := len(s.Messages) - 1; j >= 0 && j >= len(s.Messages)-12; j-- {
				m := s.Messages[j]
				label := map[string]string{"user": "你的消息", "assistant": toolName(s.Tool), "command": "命令", "file": "文件", "notice": "状态"}[m.Kind]
				items = append(items, line(11, text(label, 13, d.soft, true), flexBox(short(m.Text, 14, d.fg, false))))
			}
			items = append(items, d.rule())
		}
		if len(items) == 0 {
			return d.empty(i.Activity, "暂无活动", "打开会话后会显示最近的操作。", d.actionLink("workNow", "工作台", d.jump("work")))
		}
		return d.content(items...)
	}))
}
