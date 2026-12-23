package projectfiles

import (
	"path/filepath"
	"strings"
)

const (
	plainTextMediaType  = "text/plain; charset=utf-8"
	downloadMediaType   = "application/octet-stream"
	javaScriptMediaType = "text/javascript; charset=utf-8"
)

// inlineMediaTypes is the closed set of extensions a browser may render from raw project bytes.
// Markup and script (html, js, xml) are deliberately absent so they only ever download.
const oggAudioMediaType = "audio/ogg"

var inlineMediaTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".svg": "image/svg+xml",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
	".ogv": "video/ogg",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": oggAudioMediaType, ".oga": oggAudioMediaType,
	".m4a": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac", ".opus": oggAudioMediaType,
	".pdf":  "application/pdf",
	".css":  "text/css; charset=utf-8",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".md": plainTextMediaType, ".markdown": plainTextMediaType, ".mdx": plainTextMediaType,
	".csv": plainTextMediaType, ".tsv": plainTextMediaType, ".json": plainTextMediaType,
	".ipynb": plainTextMediaType, ".mmd": plainTextMediaType, ".txt": plainTextMediaType,
}

// InlineMediaType names the response type for raw file bytes by extension alone, never by
// sniffing. inline is false for every type outside the allowlist, which downloads as octets.
func InlineMediaType(path string) (mime string, inline bool) {
	if mime, ok := inlineMediaTypes[strings.ToLower(filepath.Ext(path))]; ok {
		return mime, true
	}
	return downloadMediaType, false
}

// PreviewKind groups the types that an HTML preview may load by the use a browser makes of them.
type PreviewKind string

const (
	PreviewKindDocument PreviewKind = "document"
	PreviewKindScript   PreviewKind = "script"
	PreviewKindStyle    PreviewKind = "style"
	PreviewKindFont     PreviewKind = "font"
	PreviewKindImage    PreviewKind = "image"
	PreviewKindMedia    PreviewKind = "media"
	PreviewKindTrack    PreviewKind = "track"
	PreviewKindPDF      PreviewKind = "pdf"
	PreviewKindData     PreviewKind = "data"
)

type previewMedia struct {
	mime string
	kind PreviewKind
}

// previewMediaTypes holds the types that only an isolated preview serves with their own MIME type.
var previewMediaTypes = map[string]previewMedia{
	".html": {"text/html", PreviewKindDocument}, ".htm": {"text/html", PreviewKindDocument},
	".js": {javaScriptMediaType, PreviewKindScript}, ".mjs": {javaScriptMediaType, PreviewKindScript},
	".vtt":  {"text/vtt; charset=utf-8", PreviewKindTrack},
	".json": {"application/json", PreviewKindData},
	".csv":  {"text/csv; charset=utf-8", PreviewKindData},
	".tsv":  {"text/tab-separated-values; charset=utf-8", PreviewKindData},
	".txt":  {plainTextMediaType, PreviewKindData},
	".xml":  {"application/xml", PreviewKindData},
	".wasm": {"application/wasm", PreviewKindData},
	".glb":  {"model/gltf-binary", PreviewKindData},
	".gltf": {"model/gltf+json", PreviewKindData},
}

// PreviewMediaType names the response type of a file inside an HTML preview by extension alone.
// ok is false for source code, Markdown and every unknown type, which a preview never serves.
func PreviewMediaType(path string) (mime string, kind PreviewKind, ok bool) {
	ext := strings.ToLower(filepath.Ext(path))
	if media, found := previewMediaTypes[ext]; found {
		return media.mime, media.kind, true
	}
	mime, found := inlineMediaTypes[ext]
	if !found {
		return "", "", false
	}
	family, _, _ := strings.Cut(mime, "/")
	switch {
	case family == "image":
		return mime, PreviewKindImage, true
	case family == "audio", family == "video":
		return mime, PreviewKindMedia, true
	case family == "font":
		return mime, PreviewKindFont, true
	case ext == ".css":
		return mime, PreviewKindStyle, true
	case ext == ".pdf":
		return mime, PreviewKindPDF, true
	default:
		return "", "", false
	}
}
