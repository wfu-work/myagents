// Package ui implements the cross-platform NSGo desktop and mobile interface.
package ui

import (
	"myagents/assets"

	c "github.com/nsgo-dev/nsgo/core"
	i "github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

type palette struct{ shell, sheet, card, line, active, tint, blue, fg, mid, soft, good, warn, red c.Color }

func theme(dark bool) palette {
	h := c.RGB
	if dark {
		return palette{h(0x252627), h(0x232325), h(0x2A2A2C), h(0x424245), h(0x3b3c3d), h(0x202A3E), h(0x5289f7), h(0xf2f2f5), h(0xaeaeb2), h(0x99999f), h(0x6ec073), h(0xe0b557), h(0xed6d6e)}
	}
	return palette{h(0xf1f1f4), h(0xffffff), h(0xf7f7f8), h(0xdcdce1), h(0xe4e4e9), h(0xe6f1ff), h(0x007aff), h(0x1d1d1f), h(0x5e5e63), h(0x6e6e73), h(0x21803c), h(0xb45309), h(0xc53532)}
}

type node = c.Node
type css = c.Style
type pts = c.Points
type svg = func() *c.SVG

func box(s css, kids ...node) node { return c.View{Style: s, Children: kids} }

// NSGo leaves buttons, inputs and scroll views inside a drag area interactive.
func dragArea(s css, kids ...node) node {
	return c.View{Style: s, Desktop: c.DesktopViewProps{WindowDrag: c.WindowDragOn}, Children: kids}
}
func gap() node { return box(css{FlexGrow: 1}) }
func line(g pts, kids ...node) node {
	return box(css{Direction: c.Row, AlignItems: c.AlignCenter, Gap: g}, kids...)
}
func col(g pts, kids ...node) node { return box(css{Gap: g}, kids...) }
func text(s string, sz pts, color c.Color, strong bool) c.Text {
	w := c.FontWeightNormal
	if strong {
		w = c.FontWeightSemibold
	}
	return c.Text{Content: s, Style: css{FontSize: sz, LineHeight: sz + 6, Color: color, FontWeight: w}}
}
func short(s string, sz pts, color c.Color, strong bool) node {
	t := text(s, sz, color, strong)
	t.MaxLines = 1
	t.Style.FlexShrink = c.Shrink(1)
	return t
}
func icon(draw svg, n pts, color c.Color) node {
	return c.Icon{SVG: draw(), Style: css{FontSize: n, Color: color}}
}
func dot(color c.Color) node {
	return box(css{Background: color, Width: c.Pt(7), Height: c.Pt(7), CornerRadius: 4})
}
func press(id, name string, fn func(), s css, kids ...node) node {
	return ui.Press{TestID: id, Label: name, OnPress: fn, Style: s, Scale: 0.99, Children: kids}
}
func scroll(body node) node {
	return c.Scroll{Style: css{FlexGrow: 1, FlexBasis: c.Pt(0)}, Children: []node{body}}
}

func (v desk) border(bg c.Color) css {
	return css{Background: bg, BorderColor: v.line, BorderWidth: 0.5, CornerRadius: 10}
}
func (v desk) symbol(id, title string, draw svg, do func()) node {
	size := pts(31)
	if v.small {
		size = 44
	}
	return press(id, title, do, css{Width: c.Pt(size), Height: c.Pt(size), AlignItems: c.AlignCenter, JustifyContent: c.JustifyCenter, CornerRadius: 7, Hover: &css{Background: v.active}}, icon(draw, 17, v.mid))
}
func flexBox(n node) node     { return box(css{FlexBasis: c.Pt(0), FlexGrow: 1}, n) }
func (d desk) railWidth() pts { return min(330, max(266, d.width*.239)) }
func (d desk) inset() pts {
	if d.small {
		return 16
	}
	if d.width < 1060 {
		return 20
	}
	return 32
}
func (d desk) primary() c.Color {
	if d.dark {
		return c.RGB(0x266edc)
	}
	return d.blue
}
func (d desk) bar(title string, extra ...node) node {
	h := pts(68)
	sz := pts(22)
	if d.small {
		h = 60
		sz = 20
	}
	return dragArea(css{Height: c.Pt(h), Direction: c.Row, AlignItems: c.AlignCenter, Gap: 10, Padding: c.Symmetric(0, d.inset()), Borders: c.Edges{Bottom: .6}, BorderColor: d.line}, append([]node{short(title, sz, d.fg, true), gap()}, extra...)...)
}
func (d desk) button(id, name string, draw svg, primary bool, fn func()) node {
	h := pts(33)
	if d.small {
		h = 44
	}
	bg, fg, edge, hover := d.sheet, d.fg, d.line, d.card
	if primary {
		bg = d.primary()
		fg = c.RGB(0xffffff)
		edge = bg
		hover = c.RGB(0x145fc9)
	}
	parts := []node{}
	if draw != nil {
		parts = append(parts, icon(draw, 15, fg))
	}
	parts = append(parts, text(name, 13, fg, true))
	return press(id, name, fn, css{Background: bg, BorderWidth: .8, BorderColor: edge, Height: c.Pt(h), CornerRadius: 8, Direction: c.Row, Gap: 6, AlignItems: c.AlignCenter, JustifyContent: c.JustifyCenter, Padding: c.Symmetric(0, 12), Hover: &css{Background: hover}}, parts...)
}
func (d desk) actionLink(id, name string, fn func()) node {
	h := pts(30)
	if d.small {
		h = 44
	}
	return press(id, name, fn, css{Height: c.Pt(h), JustifyContent: c.JustifyCenter}, line(4, text(name, 13, d.blue, true), icon(i.ChevronRight, 13, d.blue)))
}
func (d desk) smallLabel(name string) node { return text(name, 12, d.soft, true) }
func (d desk) empty(draw svg, title, hint string, action node) node {
	return box(css{Padding: c.Symmetric(42, 18), Gap: 10, AlignItems: c.AlignCenter}, icon(draw, 28, d.soft), text(title, 16, d.fg, true), text(hint, 13, d.mid, false), action)
}
func (d desk) frame(kids ...node) node {
	s := d.border(d.sheet)
	s.CornerRadius = 12
	s.Padding = c.All(d.inset() * .65)
	s.Gap = 12
	return box(s, kids...)
}
func (d desk) content(kids ...node) node {
	return scroll(box(css{Padding: c.All(d.inset()), Gap: 20, Width: c.Pct(100), MaxWidth: c.Pt(1130), AlignSelf: c.AlignCenter}, kids...))
}

var ink = c.RGB(0xffffff)
var mark = c.MustParseSVG(assets.LogoSVG)

func brand(size pts) node {
	return c.Icon{SVG: mark, TestID: "brand", Style: css{FontSize: size}}
}
func colGrow(kids ...node) node      { return box(css{FlexGrow: 1, FlexBasis: c.Pt(0)}, kids...) }
func dynamic(build func() node) node { return c.Dynamic(func(*c.Scope) node { return build() }) }
func mono(s string, size pts, color c.Color) c.Text {
	t := text(s, size, color, false)
	t.Style.FontFamily = c.FontMonospace
	return t
}
func (d desk) rule() node { return box(css{Height: c.Pt(.6), Background: d.line}) }
