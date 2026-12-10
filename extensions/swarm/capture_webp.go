package swarm

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"io"

	"golang.org/x/image/riff"
	"golang.org/x/image/webp"
)

const webpAnimationFlag = 1 << 1

var errInvalidWebPFrame = errors.New("invalid animated WebP frame")

func decodeCaptureImage(data []byte, cfg image.Config, format string) (image.Image, error) {
	if format == "webp" && len(data) >= 30 && string(data[12:16]) == "VP8X" && data[20]&webpAnimationFlag != 0 {
		return firstWebPFrame(data, image.Rect(0, 0, cfg.Width, cfg.Height))
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

func firstWebPFrame(data []byte, bounds image.Rectangle) (image.Image, error) {
	_, chunks, err := riff.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	for {
		id, size, chunk, err := chunks.Next()
		if err != nil {
			return nil, err
		}
		if id == (riff.FourCC{'A', 'N', 'M', 'F'}) {
			return decodeWebPFrame(chunk, size, bounds)
		}
	}
}

func decodeWebPFrame(chunk io.Reader, size uint32, canvas image.Rectangle) (image.Image, error) {
	var frame [16]byte
	if _, err := io.ReadFull(chunk, frame[:]); err != nil {
		return nil, err
	}
	x, y := 2*webpUint24(frame[0:3]), 2*webpUint24(frame[3:6])
	w, h := 1+webpUint24(frame[6:9]), 1+webpUint24(frame[9:12])
	rect := image.Rect(x, y, x+w, y+h)
	if !rect.In(canvas) || size < 24 {
		return nil, errInvalidWebPFrame
	}
	var tag [4]byte
	if _, err := io.ReadFull(chunk, tag[:]); err != nil {
		return nil, err
	}
	// Treat the frame's image chunks as a still WebP with the frame dimensions.
	header := binary.LittleEndian.AppendUint32([]byte("RIFF"), size-16+22)
	header = append(header, "WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00"...)
	if string(tag[:]) == "ALPH" {
		header[20] = 1 << 4
	}
	header = append(header, frame[6:12]...)
	header = append(header, tag[:]...)
	img, err := webp.Decode(io.MultiReader(bytes.NewReader(header), chunk))
	if err != nil {
		return nil, err
	}
	if rect == canvas {
		return img, nil
	}
	composed := image.NewNRGBA(canvas)
	draw.Draw(composed, rect, img, img.Bounds().Min, draw.Src)
	return composed, nil
}

func webpUint24(data []byte) int {
	return int(data[0]) | int(data[1])<<8 | int(data[2])<<16
}
