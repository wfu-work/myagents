//go:build !ios && !android

package ui

import (
	"myagents/internal/daemon"
	"myagents/internal/remote"
	"os"
)

const desktop = true

func openLocal() (controller, error) {
	dir, e := daemon.DefaultDir()
	if e != nil {
		return nil, e
	}
	return daemon.Dial(dir), nil
}
func addresses() []string { return remote.Addresses() }
func envStart(a *app) {
	if path := os.Getenv("MYAGENTS_PROJECT"); path != "" {
		a.path.Set(path)
	}
}
