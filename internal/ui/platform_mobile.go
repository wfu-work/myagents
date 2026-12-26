//go:build ios || android

package ui

import (
	"context"
	"errors"
)

const desktop = false

func openLocal(context.Context, string) (controller, string, error) {
	return nil, "", errors.New("请在电脑上打开项目")
}
func addresses() []string { return nil }
func envStart(a *app)     {}
