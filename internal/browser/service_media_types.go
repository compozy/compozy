package browser

import (
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Chromium shows a document of these types. The streamed browser refuses the downloads of Chromium,
// so a document of each other type reaches the operator only as a file.
var renderedTypes = strings.Fields(`
	application/atom+xml application/ecmascript application/javascript application/json application/ogg
	application/pdf application/rss+xml application/signed-exchange application/x-ecmascript
	application/x-javascript application/xhtml+xml application/xml
	image/apng image/avif image/bmp image/gif image/jpeg image/jpg image/pjpeg image/png image/svg+xml
	image/vnd.microsoft.icon image/webp image/x-icon image/x-png image/x-xbitmap
	audio/aac audio/flac audio/mp3 audio/mp4 audio/mpeg audio/ogg audio/wav audio/webm audio/x-m4a
	audio/x-mp3 audio/x-wav video/mp4 video/ogg video/webm video/x-m4v
	message/rfc822 multipart/related multipart/x-mixed-replace
	*/* application/unknown unknown/unknown
`)

// Chromium shows each text type except these.
var textFileTypes = strings.Fields(`
	text/calendar text/comma-separated-values text/csv text/directory text/ldif text/ofx text/qif text/rtf
	text/tab-separated-values text/tsv text/vcard text/vnd.sun.j2me.app-descriptor text/x-calendar
	text/x-csv text/x-ms-iqy text/x-ms-odc text/x-qif text/x-vcalendar text/x-vcard text/x-vcf
`)

func rendersDocument(mediaType string) bool {
	switch {
	case !strings.Contains(mediaType, "/"):
		// Chromium finds a missing type from the first bytes.
		return true
	case strings.HasPrefix(mediaType, "text/"):
		return !slices.Contains(textFileTypes, mediaType)
	case strings.HasPrefix(mediaType, "application/") && strings.HasSuffix(mediaType, "+json"):
		return true
	default:
		return slices.Contains(renderedTypes, mediaType)
	}
}

func (r mediaResponse) headers() http.Header {
	headers := http.Header{}
	for _, h := range r.ResponseHeaders {
		headers.Add(h.Name, h.Value)
	}
	return headers
}

// hasBody excludes the successful answers that keep the page and contain no file.
func (r mediaResponse) hasBody() bool {
	code := r.ResponseStatusCode
	return code >= 200 && code < 300 && code != http.StatusNoContent && code != http.StatusResetContent
}

func (t *liveTab) mediaHeaders(e CDPEvent, r mediaResponse, headers http.Header) (bool, bool, string) {
	// A disposition header does not turn an image or another subresource into a navigation.
	if r.ResourceType != resourceDocument {
		return false, false, ""
	}
	disposition, params := parseMediaHeader(headers.Get("Content-Disposition"))
	mediaType, _ := parseMediaHeader(headers.Get("Content-Type"))
	attachment := disposition == "attachment" || !rendersDocument(mediaType)
	pdf := !attachment && mediaType == mimePDF
	if pdf {
		t.mu.Lock()
		pdf = r.mainDocument(e.SessionID, t.media.mainFrameID)
		t.mu.Unlock()
	}
	return pdf, attachment, params["filename"]
}

func parseMediaHeader(value string) (string, map[string]string) {
	kind, params, err := mime.ParseMediaType(value)
	if err != nil {
		// A malformed parameter can leave a valid media type or disposition.
		return kind, nil
	}
	return kind, params
}

// contentLength returns zero when the size of the file is not known. Chromium decodes a compressed
// response, so its length is not the size of the file.
func contentLength(headers http.Header) int64 {
	if coding := headers.Get("Content-Encoding"); coding != "" && !strings.EqualFold(coding, "identity") {
		return 0
	}
	size, err := strconv.ParseInt(strings.TrimSpace(headers.Get("Content-Length")), 10, 64)
	if err != nil || size < 0 {
		return 0
	}
	return size
}
