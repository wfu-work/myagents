package main

import (
	"myagents/internal/ui"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const titleBarHeight = 42

func main() {
	ui.RegisterBackgroundPush()
	ui.ApplyDockIcon()
	nsgo.Run(ui.Root, nsgo.WindowSize(1340, 840),
		nsgo.WindowTitleBar(core.TitleBarHidden, titleBarHeight))
}
