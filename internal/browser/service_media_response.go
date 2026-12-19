package browser

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

type mediaResponse struct {
	NetworkID, RequestID, FrameID, ResourceType, ResponseErrorReason string
	Request                                                          struct{ URL string }
	ResponseStatusCode                                               int
	ResponseHeaders                                                  []struct{ Name, Value string }
}

func (r mediaResponse) mainDocument(sessionID, frameID string) bool {
	return sessionID == "" && r.ResourceType == resourceDocument && r.FrameID != "" && r.FrameID == frameID
}

func (t *liveTab) mediaResponse(ctx context.Context, e CDPEvent) (bool, error) {
	var r mediaResponse
	if err := json.Unmarshal(e.Params, &r); err != nil {
		return true, err
	}
	if r.ResponseStatusCode == 0 && r.ResponseErrorReason == "" {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	pdf, attachment, name := t.mediaHeaders(e, r)
	if (!pdf && !attachment) || r.ResponseStatusCode < 200 || r.ResponseStatusCode >= 300 {
		return true, t.driver.Call(
			ctx,
			e.SessionID,
			0,
			"Fetch.continueRequest",
			map[string]string{fieldRequestID: r.RequestID},
			nil,
		)
	}
	if name == "" {
		if parsed, err := url.Parse(r.Request.URL); err == nil {
			name = path.Base(parsed.Path)
		}
	}
	name = capChars(t.values.Scrub(path.Base(strings.ReplaceAll(name, "\\", "/"))), 255)
	if name == "" || name == "." || name == ".." || name == "/" || strings.ContainsAny(name, "\r\n\x00") {
		name = mediaDownload
	}
	event, err := t.consumeResponse(ctx, e.SessionID, r.RequestID, name, pdf)
	clean, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	if err != nil {
		t.broadcastMedia(map[string]string{fieldType: eventError, "code": "browser_media_failed"})
		return true, t.driver.Call(
			clean,
			e.SessionID,
			0,
			"Fetch.failRequest",
			map[string]string{fieldRequestID: r.RequestID, "errorReason": "Aborted"},
			nil,
		)
	}
	// A 204 keeps the current document and prevents Chromium from writing a second copy.
	t.mu.Lock()
	if event.DownloadID != "" {
		t.media.latest = event
	}
	if r.mainDocument(e.SessionID, t.media.mainFrameID) {
		t.media.capturedLoaderID = r.NetworkID
	}
	t.mu.Unlock()
	t.broadcastMedia(event)
	return true, t.driver.Call(
		clean,
		e.SessionID,
		0,
		"Fetch.fulfillRequest",
		map[string]any{fieldRequestID: r.RequestID, "responseCode": 204, "body": ""},
		nil,
	)
}

type mediaNotice struct {
	Type       string `json:"type"`
	Name       string `json:"filename"`
	DownloadID string `json:"download_id,omitempty"`
	DocumentID string `json:"doc_id,omitempty"`
}

func (t *liveTab) consumeResponse(
	ctx context.Context,
	sid, request, name string,
	pdf bool,
) (event mediaNotice, err error) {
	if t.snapshot().VaultTainted {
		return event, denied()
	}
	var remote struct{ Stream string }
	if err := t.driver.Call(
		ctx,
		sid,
		0,
		"Fetch.takeResponseBodyAsStream",
		map[string]string{fieldRequestID: request},
		&remote,
	); err != nil {
		return event, err
	}
	if remote.Stream == "" {
		return event, denied()
	}
	defer func() {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		err = errors.Join(
			err,
			t.driver.Call(clean, sid, 0, "IO.close", map[string]string{"handle": remote.Stream}, nil),
		)
	}()
	source := &mediaReader{ctx: ctx, driver: t.driver, sid: sid, handle: remote.Stream}
	event = mediaNotice{Type: mediaDownload, Name: name}
	switch {
	case pdf:
		event.DocumentID, err = t.media.pdf.Store(t.id, mimePDF, name, true, source)
	case t.profile.Ephemeral:
		buf := new(VolatileDownload)
		if _, err = io.Copy(buf, source); err != nil {
			return event, errors.Join(err, buf.Close())
		}
		event.DownloadID = "volatile_" + rand.Text()
		t.mu.Lock()
		prior := t.media.download
		t.media.download, t.media.downloadID, t.media.downloadName = buf, event.DownloadID, name
		t.mu.Unlock()
		if prior != nil {
			err = prior.Close()
		}
	default:
		var out SaveScreenshotResult
		out, err = t.media.manager.storeMedia(
			ctx,
			t.owner,
			t.id,
			mediaDownload,
			name,
			mimeOctetStream,
			source,
		)
		event.DownloadID = out.ArtifactID
	}
	return event, err
}

type mediaReader struct {
	ctx         context.Context
	driver      PageDriver
	sid, handle string
	buf         []byte
	eof         bool
}

func (s *mediaReader) Read(p []byte) (int, error) {
	if len(s.buf) == 0 {
		if s.eof {
			return 0, io.EOF
		}
		var result struct {
			Base64Encoded, EOF bool
			Data               string
		}
		if err := s.driver.Call(
			s.ctx,
			s.sid,
			0,
			"IO.read",
			map[string]any{"handle": s.handle, "size": 256 << 10},
			&result,
		); err != nil {
			return 0, err
		}
		s.eof = result.EOF
		if result.Base64Encoded {
			decoded, err := base64.StdEncoding.DecodeString(result.Data)
			if err != nil {
				return 0, err
			}
			s.buf = decoded
		} else {
			s.buf = []byte(result.Data)
		}
		if len(s.buf) == 0 {
			if s.eof {
				return 0, io.EOF
			}
			return 0, io.ErrNoProgress
		}
	}
	n := copy(p, s.buf)
	s.buf = s.buf[n:]
	return n, nil
}

func (m *Manager) PDF(ctx context.Context, a Actor, tab, id string) (PDFDocument, error) {
	t, err := m.lookup(ctx, a, tab)
	if err != nil {
		return PDFDocument{}, err
	}
	return t.media.pdf.Get(tab, id)
}

func (m *Manager) Download(ctx context.Context, a Actor, tab, id string) (ArtifactHandle, error) {
	t, err := m.lookup(ctx, a, tab)
	if err != nil {
		return ArtifactHandle{}, err
	}
	if t.profile.Ephemeral {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.media.download == nil || t.media.downloadID != id {
			return ArtifactHandle{}, missingTab()
		}
		v := t.media.download
		v.mu.Lock()
		defer v.mu.Unlock()
		return ArtifactHandle{
			Filename: t.media.downloadName,
			MIMEType: mimeOctetStream,
			Body:     io.NopCloser(&volatileReader{source: v}),
			Bytes:    int64(len(v.data)),
		}, nil
	}
	q, _, err := m.storage(ctx, a)
	if err != nil {
		return ArtifactHandle{}, err
	}
	row, err := q.GetBrowserArtifact(ctx, a.ProfileID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ArtifactHandle{}, missingTab()
	}
	if err != nil {
		return ArtifactHandle{}, err
	}
	if row.Kind != mediaDownload || row.TabID != tab {
		return ArtifactHandle{}, missingTab()
	}
	return m.GetArtifact(ctx, a, id)
}

// A viewer can attach after the original navigation completed.
func (t *liveTab) replayMedia(viewer *Viewer) error {
	t.mu.Lock()
	download := t.media.latest
	t.mu.Unlock()
	t.media.pdf.mu.Lock()
	doc, name := t.media.pdf.id, t.media.pdf.name
	t.media.pdf.mu.Unlock()
	for _, event := range []mediaNotice{download, {Type: mediaDownload, DocumentID: doc, Name: name}} {
		if event.DownloadID == "" && event.DocumentID == "" {
			continue
		}
		raw, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if err := viewer.window.Control(raw); err != nil {
			return err
		}
	}
	return nil
}

// A closed private tab revokes outstanding readers without copying the download.
type volatileReader struct {
	source *VolatileDownload
	offset int
}

func (r *volatileReader) Read(p []byte) (int, error) {
	v := r.source
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return 0, io.ErrClosedPipe
	}
	if r.offset >= len(v.data) {
		return 0, io.EOF
	}
	n := copy(p, v.data[r.offset:])
	r.offset += n
	return n, nil
}

func parseMediaHeader(value string) (string, map[string]string) {
	kind, params, err := mime.ParseMediaType(value)
	if err != nil {
		// A malformed parameter can leave a valid media type or disposition.
		return kind, nil
	}
	return kind, params
}

func (t *liveTab) mediaHeaders(e CDPEvent, r mediaResponse) (bool, bool, string) {
	// A disposition header does not turn an image or another subresource into a navigation.
	if r.ResourceType != resourceDocument {
		return false, false, ""
	}
	headers := http.Header{}
	for _, h := range r.ResponseHeaders {
		headers.Add(h.Name, h.Value)
	}
	disposition, params := parseMediaHeader(headers.Get("Content-Disposition"))
	mediaType, _ := parseMediaHeader(headers.Get("Content-Type"))
	attachment := disposition == "attachment" || mediaType == mimeOctetStream
	pdf := !attachment && mediaType == mimePDF
	if pdf {
		t.mu.Lock()
		pdf = r.mainDocument(e.SessionID, t.media.mainFrameID)
		t.mu.Unlock()
	}
	return pdf, attachment, params["filename"]
}
