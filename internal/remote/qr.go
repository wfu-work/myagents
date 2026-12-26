//go:build !android && !ios

package remote

import (
	"bytes"
	"errors"
	"image/png"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	qr "github.com/skip2/go-qrcode"
)

// Some high-density patterns confuse camera finder detection even before
// scaling. Change the random one-use grant, never relax certificate checking.
func testedImage(code string) ([]byte, error) {
	symbol, e := qr.New(code, qr.Medium)
	if e != nil {
		return nil, e
	}
	for _, size := range []int{-4, -8} {
		img := symbol.Image(size)
		bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
		if err != nil {
			return nil, err
		}
		decoded, err := qrcode.NewQRCodeReader().Decode(bitmap, nil)
		if err != nil || decoded.GetText() != code {
			return nil, errors.New("二维码校验失败")
		}
		if size == -8 {
			var out bytes.Buffer
			if err = png.Encode(&out, img); err != nil {
				return nil, err
			}
			return out.Bytes(), nil
		}
	}
	return nil, errors.New("没有生成配对码")
}
func (s *Server) Image() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.token == "" {
		return nil
	}
	return s.image
}
