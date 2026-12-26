package main

import (
	"myagents/internal/ui"

	"github.com/nsgo-dev/nsgo"
)

func main() {
	ui.RegisterBackgroundPush()
	ui.ApplyDockIcon()
	nsgo.Run(ui.Root, nsgo.WindowSize(1340, 840))
}
