package browser

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

type AnnotationPoint struct{ X, Y float64 }
type AnnotationRect struct{ X, Y, Width, Height float64 }
type QuadraticSegment struct{ Control, End AnnotationPoint }
type AnnotationStroke struct {
	Start    AnnotationPoint
	Segments []QuadraticSegment
}
type AnnotationMarks struct {
	Rectangles []AnnotationRect
	Strokes    []AnnotationStroke
}
type AnnotationCapture struct {
	PNG              []byte `json:"-"`
	ScreenshotFailed bool   `json:"screenshot_failed"`
}

const MaxStrokeSegments = 100

// SplitStroke preserves the last endpoint as the next path's start.
func SplitStroke(stroke AnnotationStroke) []AnnotationStroke {
	var paths []AnnotationStroke
	for len(stroke.Segments) > 0 {
		n := min(len(stroke.Segments), MaxStrokeSegments)
		paths = append(paths, AnnotationStroke{stroke.Start, stroke.Segments[:n:n]})
		stroke.Start = stroke.Segments[n-1].End
		stroke.Segments = stroke.Segments[n:]
	}
	return paths
}

func FlattenBitmapOntoWhite(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, image.White, image.Point{}, draw.Src)
	draw.Draw(dst, b, src, b.Min, draw.Over)
	return dst
}

func validCoordinate(n float64) bool { return math.Abs(n) <= 1<<20 }
func (r AnnotationRect) pixels(dpr float64) (image.Rectangle, error) {
	if !validCoordinate(r.X) || !validCoordinate(r.Y) || !validCoordinate(r.Width) || !validCoordinate(r.Height) ||
		r.Width <= 0 ||
		r.Height <= 0 {
		return image.Rectangle{}, invalidAction()
	}
	return image.Rect(
		int(math.Floor(r.X*dpr)),
		int(math.Floor(r.Y*dpr)),
		int(math.Ceil((r.X+r.Width)*dpr)),
		int(math.Ceil((r.Y+r.Height)*dpr)),
	), nil
}

func CropAnnotationScreenshot(data []byte, region AnnotationRect, dpr float64) (AnnotationCapture, error) {
	return CompositeStreamedAnnotationMarks(data, region, dpr, AnnotationMarks{})
}

// CompositeStreamedAnnotationMarks receives a masked full-resolution PNG and
// CSS pixel coordinates relative to the viewport. It never reads stream JPEGs.
func CompositeStreamedAnnotationMarks(
	data []byte,
	region AnnotationRect,
	dpr float64,
	marks AnnotationMarks,
) (AnnotationCapture, error) {
	if !(dpr > 0 && dpr <= 8) || len(marks.Rectangles) > MaxAnnotationElements || len(marks.Strokes) > 1000 {
		return AnnotationCapture{}, invalidAction()
	}
	crop, err := region.pixels(dpr)
	if err != nil {
		return AnnotationCapture{}, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return AnnotationCapture{}, err
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxCapturePixels {
		return AnnotationCapture{}, tooLargeImage()
	}
	crop = crop.Intersect(image.Rect(0, 0, cfg.Width, cfg.Height))
	if crop.Empty() {
		return AnnotationCapture{ScreenshotFailed: true}, nil
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return AnnotationCapture{}, err
	}
	img := FlattenBitmapOntoWhite(src)
	brush := image.NewUniform(color.RGBA{R: 230, G: 46, B: 72, A: 255})
	width := max(1, int(math.Round(2*dpr)))
	for _, rect := range marks.Rectangles {
		r, err := rect.pixels(dpr)
		if err != nil {
			return AnnotationCapture{}, err
		}
		x, y, w, h := r.Min.X, r.Min.Y, r.Max.X, r.Max.Y
		edges := []image.Rectangle{image.Rect(x, y, w, min(y+width, h)), image.Rect(x, max(y, h-width), w, h),
			image.Rect(x, y, min(x+width, w), h), image.Rect(max(x, w-width), y, w, h)}
		for _, edge := range edges {
			draw.Draw(img, edge, brush, image.Point{}, draw.Src)
		}
	}
	remaining := 2_000_000
	for _, stroke := range marks.Strokes {
		if len(stroke.Segments) > 10000 {
			return AnnotationCapture{}, tooLargeImage()
		}
		for _, part := range SplitStroke(stroke) {
			if err := drawStroke(img, brush, part, dpr, width, &remaining); err != nil {
				return AnnotationCapture{}, err
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img.SubImage(crop)); err != nil {
		return AnnotationCapture{}, err
	}
	return AnnotationCapture{PNG: buf.Bytes()}, nil
}

func tooLargeImage() error {
	return failure(ErrorCodeResultTooLarge, "Reduce the screenshot size or the number of annotation marks.")
}

func drawStroke(
	dst *image.RGBA,
	brush image.Image,
	path AnnotationStroke,
	dpr float64,
	width int,
	remaining *int,
) error {
	start := path.Start
	for _, seg := range path.Segments {
		mid, end := seg.Control, seg.End
		for _, p := range []AnnotationPoint{start, mid, end} {
			if !validCoordinate(p.X) || !validCoordinate(p.Y) {
				return invalidAction()
			}
		}
		length := math.Hypot(mid.X-start.X, mid.Y-start.Y) + math.Hypot(end.X-mid.X, end.Y-mid.Y)
		steps := max(1, int(math.Ceil(length*dpr*2)))
		*remaining -= steps + 1
		if *remaining < 0 {
			return tooLargeImage()
		}
		for i := 0; i <= steps; i++ {
			t := float64(i) / float64(steps)
			u := 1 - t
			x := int(math.Round(dpr*(u*u*start.X+2*u*t*mid.X+t*t*end.X))) - width/2
			y := int(math.Round(dpr*(u*u*start.Y+2*u*t*mid.Y+t*t*end.Y))) - width/2
			draw.Draw(dst, image.Rect(x, y, x+width, y+width), brush, image.Point{}, draw.Src)
		}
		start = end
	}
	return nil
}
