//go:build darwin && !ios

package assets

import _ "embed"

//go:embed AppIcon.icns
var DockICNS []byte
