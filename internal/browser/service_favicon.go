package browser

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	_ "image/gif" // Decode GIF favicons with image.Decode.
	"image/png"
	"slices"
	"strings"

	"golang.org/x/image/bmp"
	"golang.org/x/image/draw"
)

const iconPrefix = "data:image/png;base64,"

func safePageIcon(value string) string {
	encoded, ok := strings.CutPrefix(value, iconPrefix)
	if !ok || len(encoded) > 16<<10 {
		return ""
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ""
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 64 || cfg.Height > 64 {
		return ""
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return ""
	}
	return iconPrefix + base64.StdEncoding.EncodeToString(data)
}

func iconPNG(data []byte) string {
	src := decodeIcon(data)
	if src == nil {
		return ""
	}
	dst := image.NewRGBA(image.Rect(0, 0, 32, 32))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return ""
	}
	return iconPrefix + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func decodeIcon(data []byte) image.Image {
	if bytes.HasPrefix(data, []byte("\x00\x00\x01\x00")) {
		return decodeICO(data)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 512 || cfg.Height > 512 {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return src
}

// Prefer the largest valid PNG. Older icons contain only Windows bitmaps.
func decodeICO(data []byte) image.Image {
	const header, entrySize = 6, 16
	if len(data) < header {
		return nil
	}
	end := header + entrySize*int(binary.LittleEndian.Uint16(data[4:]))
	if end > len(data) {
		return nil
	}
	var best image.Image
	var bestPNG bool
	var bestArea uint32
	// Overlapping entries must not multiply the decode budget.
	remaining := len(data) - end
	for entry := range slices.Chunk(data[header:end], entrySize) {
		size := int(binary.LittleEndian.Uint32(entry[8:]))
		off := int(binary.LittleEndian.Uint32(entry[12:]))
		if off < end || size <= 0 || size > remaining || size > len(data)-off {
			continue
		}
		body := data[off : off+size]
		isPNG := bytes.HasPrefix(body, []byte("\x89PNG\r\n\x1a\n"))
		w, h := iconDimension(entry[0]), iconDimension(entry[1])
		if bestPNG && !isPNG || isPNG == bestPNG && w*h <= bestArea {
			continue
		}
		remaining -= size
		var img image.Image
		if isPNG {
			cfg, err := png.DecodeConfig(bytes.NewReader(body))
			if err != nil || cfg.Width != int(w) || cfg.Height != int(h) {
				continue
			}
			img, err = png.Decode(bytes.NewReader(body))
			if err != nil {
				continue
			}
		} else {
			img = decodeIconBitmap(body, w, h)
		}
		if img != nil {
			best, bestPNG, bestArea = img, isPNG, w*h
		}
	}
	return best
}

func iconDimension(n byte) uint32 {
	if n == 0 {
		return 256
	}
	return uint32(n)
}

// An ICO stores a DIB without a BMP file header. Its height includes the AND mask.
func decodeIconBitmap(dib []byte, w, h uint32) image.Image {
	le := binary.LittleEndian
	if len(dib) < 40 || le.Uint32(dib[4:]) != w || le.Uint32(dib[8:]) != 2*h {
		return nil
	}
	header := le.Uint32(dib)
	if header != 40 && header != 108 && header != 124 {
		return nil
	}
	depth := le.Uint16(dib[14:])
	if depth <= 8 {
		colors := le.Uint32(dib[32:])
		if colors == 0 {
			colors = 1 << depth
		}
		if colors > 1<<depth {
			return nil
		}
		header += 4 * colors
	}
	// Each directory dimension is at most 256 pixels. Even a 16-bit depth field fits this calculation.
	stride := (w*uint32(depth) + 31) / 32 * 4
	end := header + h*stride
	if int(end) > len(dib) {
		return nil
	}
	const fileHeader = 14
	buf := make([]byte, fileHeader+end)
	copy(buf, "BM")
	le.PutUint32(buf[2:], fileHeader+end)
	le.PutUint32(buf[10:], fileHeader+header)
	copy(buf[fileHeader:], dib[:end])
	le.PutUint32(buf[fileHeader+8:], h)
	img, err := bmp.Decode(bytes.NewReader(buf))
	if err != nil {
		return nil
	}
	dst := image.NewNRGBA(img.Bounds())
	draw.Draw(dst, dst.Bounds(), img, image.Point{}, draw.Src)
	// The BMP decoder ignores alpha in a 40-byte header. ICO uses it when present.
	if depth == 32 && copyIconAlpha(dst, dib[header:end]) {
		return dst
	}
	mask := dib[end:]
	maskStride := (w + 31) / 32 * 4
	if len(mask) < int(h*maskStride) {
		return nil
	}
	for y := range h {
		row := mask[(h-1-y)*maskStride:]
		for x := range w {
			alpha := byte(255)
			if row[x/8]&(0x80>>(x%8)) != 0 {
				alpha = 0
			}
			dst.Pix[dst.PixOffset(int(x), int(y))+3] = alpha
		}
	}
	return dst
}

func copyIconAlpha(dst *image.NRGBA, pixels []byte) bool {
	hasAlpha := false
	h := dst.Bounds().Dy()
	for y := range h {
		row := pixels[(h-1-y)*dst.Stride:]
		for x := range dst.Bounds().Dx() {
			alpha := row[x*4+3]
			dst.Pix[dst.PixOffset(x, y)+3] = alpha
			hasAlpha = hasAlpha || alpha != 0
		}
	}
	return hasAlpha
}
