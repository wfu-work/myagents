package ui

import (
	"bytes"
	"myagents/assets"
	"runtime"
	"strings"
	"testing"
)

func TestBrandLogoAndDockIcon(t *testing.T) {
	svg := string(assets.LogoSVG)
	for _, want := range []string{`fill="#FFFFFF"`, `fill="#007AFF"`, `fill="#2338AC"`, `fill="#00BFA7"`} {
		if !strings.Contains(svg, want) {
			t.Fatalf("LogoSVG missing %s", want)
		}
	}
	for _, forbidden := range []string{"<text", "stroke=", "<filter", "feDropShadow", "feGaussianBlur"} {
		if strings.Contains(svg, forbidden) {
			t.Fatalf("LogoSVG contains forbidden element/attribute %s", forbidden)
		}
	}
	if runtime.GOOS == "darwin" {
		if len(assets.DockICNS) < 1024 || !bytes.HasPrefix(assets.DockICNS, []byte("icns")) {
			t.Fatalf("DockICNS is not a valid Apple icns resource (len=%d)", len(assets.DockICNS))
		}
	}
}
