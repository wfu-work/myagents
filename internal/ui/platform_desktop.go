//go:build !ios && !android

package ui

import (
	"context"
	"myagents/internal/daemon"
	"myagents/internal/remote"
	"os"
)

const desktop = true

func openLocal(ctx context.Context, path string) (controller, string, error) {
	dir, e := daemon.DefaultDir()
	if e != nil {
		return nil, "", e
	}
	b := daemon.Dial(dir)
	var id string
	if path != "" {
		id, e = b.Add(ctx, path)
		if e != nil {
			b.Close()
			return nil, "", e
		}
	}
	return b, id, nil
}
func addresses() []string { return remote.Addresses() }
func envStart(a *app) {
	if path := os.Getenv("MYAGENTS_PROJECT"); path != "" {
		a.path.Set(path)
	}
}
