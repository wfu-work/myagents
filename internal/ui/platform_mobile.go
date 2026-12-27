//go:build ios || android

package ui

import "errors"

const desktop = false

func openLocal() (controller, error) {
	return nil, errors.New("请在电脑上打开项目")
}
func addresses() []string { return nil }
func envStart(a *app)     {}
