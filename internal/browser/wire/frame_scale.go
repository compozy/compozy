package wire

import (
	"bytes"
	"image"
	"image/jpeg"

	"golang.org/x/image/draw"
)

// MaxFramePixels also covers the largest supported 4096 by 4096 viewport.
const MaxFramePixels = 16 << 20

type FrameMeta struct {
	Type        string  `json:"type"`
	Revision    uint64  `json:"revision"`
	Generation  uint64  `json:"generation"`
	Scale       float64 `json:"scale"`
	MotionWidth int     `json:"-"`
}

// FitJPEG preserves dimensions when the transport byte limit requires a lower quality.
func FitJPEG(data []byte, width, height, quality int, encode bool) ([]byte, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || int64(cfg.Width)*int64(cfg.Height) > MaxFramePixels {
		return nil, ErrInvalidFrame
	}
	if width <= 0 {
		width, height = cfg.Width, cfg.Height
	}
	if height <= 0 || width > MaxFramePixels/height {
		return nil, ErrInvalidFrame
	}
	resize := width != cfg.Width || height != cfg.Height
	if !encode && !resize && len(data) <= spec.Limits.MaxBuffered {
		return data, nil
	}
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalidFrame
	}
	if resize {
		dst := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = dst
	}
	if len(data) > spec.Limits.MaxBuffered {
		quality = min(75, quality)
	}
	var out bytes.Buffer
	half := false
	for {
		out.Reset()
		if err := jpeg.Encode(&out, src, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		if out.Len() <= spec.Limits.MaxBuffered {
			return out.Bytes(), nil
		}
		if half {
			return nil, ErrInvalidFrame
		}
		half = true
		dst := image.NewRGBA(image.Rect(0, 0, max(1, width/2), max(1, height/2)))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = dst
		quality = min(75, quality)
	}
}
