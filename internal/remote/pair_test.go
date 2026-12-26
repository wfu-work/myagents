//go:build !android && !ios

package remote

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

func TestPairImage(t *testing.T) {
	s, e := Listen("127.0.0.1", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	invite, _ := s.Info()
	data := s.Image()
	img, e := png.Decode(bytes.NewReader(data))
	if e != nil {
		t.Fatal(e)
	}
	bitmap, e := gozxing.NewBinaryBitmapFromImage(img)
	if e != nil {
		t.Fatal(e)
	}
	result, e := qrcode.NewQRCodeReader().Decode(bitmap, nil)
	if e != nil || result.GetText() != invite {
		t.Fatalf("QR round trip failed %v", e)
	}
}

func TestInviteTagRenamed(t *testing.T) {
	s, e := Listen("127.0.0.1", isolated{})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	invite, _ := s.Info()
	if !strings.HasPrefix(invite, "myagents1|") {
		t.Fatalf("invite tag not renamed: %q", invite)
	}
	if _, e := Connect(t.Context(), "agentdesk1|"+strings.TrimPrefix(invite, "myagents1|")); e == nil {
		t.Fatal("accepted a pre-rename pairing code")
	}
	r, e := Connect(t.Context(), invite)
	if e != nil {
		t.Fatal(e)
	}
	r.Close()
}
