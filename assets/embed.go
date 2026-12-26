// Package assets embeds application icons shared by the UI and desktop shell.
package assets

import _ "embed"

//go:generate sh ../scripts/icons.sh

//go:embed logo.svg
var LogoSVG []byte
