//go:build darwin && !ios

package ui

import (
	"myagents/assets"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func ApplyDockIcon() {
	if len(assets.DockICNS) == 0 {
		return
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY); err != nil {
		return
	}
	nsAppClass := objc.GetClass("NSApplication")
	nsDataClass := objc.GetClass("NSData")
	nsImageClass := objc.GetClass("NSImage")
	if nsAppClass == 0 || nsDataClass == 0 || nsImageClass == 0 {
		return
	}
	app := objc.ID(nsAppClass).Send(objc.RegisterName("sharedApplication"))
	data := objc.ID(nsDataClass).Send(objc.RegisterName("dataWithBytes:length:"), uintptr(unsafe.Pointer(&assets.DockICNS[0])), uintptr(len(assets.DockICNS)))
	if app == 0 || data == 0 {
		return
	}
	img := objc.ID(nsImageClass).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("initWithData:"), data)
	if img == 0 {
		return
	}
	app.Send(objc.RegisterName("setApplicationIconImage:"), img)
	img.Send(objc.RegisterName("release"))
}
