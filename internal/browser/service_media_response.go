package browser

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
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
	pdf, attachment, name := t.mediaHeaders(e, r)
	if (!pdf && !attachment) || r.ResponseStatusCode < 200 || r.ResponseStatusCode >= 300 {
		work, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		return true, t.driver.Call(
			work,
			e.SessionID,
			0,
			"Fetch.continueRequest",
			map[string]string{fieldRequestID: r.RequestID},
			nil,
		)
	}
	name = t.downloadName(name, r.Request.URL)
	job := mediaTransfer{
		session: e.SessionID, request: r.RequestID, frame: r.FrameID, loader: r.NetworkID,
		name: name, pdf: pdf, generation: t.driver.DriverGeneration(),
		document: t.frameGeneration(r.FrameID),
	}
	if !pdf && !t.profile.Ephemeral {
		job.cause = t.control.effect(effectDownload, nil)
	}
	if !t.queueTransfer(job) {
		return true, t.abortTransfer(ctx, job)
	}
	return true, nil
}

func (t *liveTab) downloadName(name, address string) string {
	if name == "" {
		if parsed, err := url.Parse(address); err == nil {
			name = path.Base(parsed.Path)
		}
	}
	name = capChars(t.values.Scrub(path.Base(strings.ReplaceAll(name, "\\", "/"))), 255)
	if name == "" || name == "." || name == ".." || name == "/" || strings.ContainsAny(name, "\r\n\x00") {
		return mediaDownload
	}
	return name
}

// Chromium retains the bodies for both paused requests and cached images.
type mediaTransfer struct {
	imageURL                              string
	cause                                 *pageCause
	session, request, frame, loader, name string
	generation, document                  uint64
	pdf                                   bool
}

func (t *liveTab) frameGeneration(frame string) uint64 {
	t.loginDocs.mu.Lock()
	defer t.loginDocs.mu.Unlock()
	return t.loginDocs.frames[frame].generation
}

func (job mediaTransfer) valid(t *liveTab) bool {
	t.mu.Lock()
	tainted := t.info.VaultTainted
	t.mu.Unlock()
	return !tainted && t.driver.DriverGeneration() == job.generation && t.frameGeneration(job.frame) == job.document
}

// One reader per tab preserves the order of downloads and limits memory use.
func (t *liveTab) queueTransfer(job mediaTransfer) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.VaultTainted || t.media.life.Err() != nil {
		return false
	}
	if queue := t.media.transfers; queue != nil {
		select {
		case queue <- job:
			return true
		default:
			return false
		}
	}
	queue := make(chan mediaTransfer, 4)
	t.media.transfers = queue
	t.workers.Go(func() {
		for {
			if err := t.transfer(job); err != nil {
				slog.WarnContext(t.media.life, "Cannot resolve a browser download", fieldTabID, t.id)
			}
			t.mu.Lock()
			select {
			case job = <-queue:
				t.mu.Unlock()
			default:
				t.media.transfers = nil
				t.mu.Unlock()
				return
			}
		}
	})
	return true
}

func (t *liveTab) abortTransfer(ctx context.Context, job mediaTransfer) error {
	clean, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	t.broadcastMedia(map[string]string{fieldType: eventError, "code": "browser_media_failed"})
	return t.driver.Call(clean, job.session, 0, "Fetch.failRequest",
		map[string]string{fieldRequestID: job.request, "errorReason": "Aborted"}, nil)
}

func (t *liveTab) transfer(job mediaTransfer) error {
	ctx, cancel := context.WithTimeout(t.media.life, 5*time.Minute)
	defer cancel()
	if job.imageURL != "" {
		return t.transferMenuImage(ctx, job)
	}
	if ctx.Err() != nil || !job.valid(t) {
		return t.abortTransfer(ctx, job)
	}
	event, err := t.consumeResponse(ctx, job)
	if err != nil || ctx.Err() != nil || !job.valid(t) {
		return errors.Join(t.discardTransfer(ctx, event), t.abortTransfer(ctx, job))
	}
	// A 204 keeps the current document and prevents Chromium from writing a second copy.
	t.mu.Lock()
	if event.DownloadID != "" && t.profile.Ephemeral {
		t.media.latest = event
	}
	if event.DocumentID != "" {
		event.DocumentGen = t.media.document
	}
	if job.session == "" && job.frame != "" && job.frame == t.media.mainFrameID {
		t.media.capturedLoaderID = job.loader
	}
	t.mu.Unlock()
	t.sendDownload(event, job.cause)
	clean, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	return t.driver.Call(clean, job.session, 0, "Fetch.fulfillRequest",
		map[string]any{fieldRequestID: job.request, "responseCode": 204, "body": ""}, nil)
}

// Delivery metadata lives only on the original socket. Replays read mediaNotice alone.
func (t *liveTab) sendDownload(event mediaNotice, cause *pageCause) {
	if cause == nil || cause.actor.Kind != ActorHuman || t.profile.Ephemeral || event.DownloadID == "" {
		t.broadcastMedia(event)
		return
	}
	for _, v := range t.hub.Viewers() {
		var msg any = event
		if v == cause.viewer {
			msg = struct {
				mediaNotice
				Client   string `json:"client_id"`
				Gesture  string `json:"gesture_id"`
				AutoSave bool   `json:"auto_save"`
			}{event, cause.client, cause.id, true}
		}
		data, err := json.Marshal(msg)
		if err == nil {
			err = v.window.Control(data)
		}
		if err != nil {
			slog.Debug("Cannot send the download.", fieldTabID, t.id)
		}
	}
}

type mediaNotice struct {
	Size        int64  `json:"size"`
	State       string `json:"state"`
	DocumentGen uint64 `json:"document_gen,omitempty"`
	Type        string `json:"type"`
	Name        string `json:"filename"`
	DownloadID  string `json:"download_id,omitempty"`
	DocumentID  string `json:"doc_id,omitempty"`
}

func (t *liveTab) consumeResponse(
	ctx context.Context,
	job mediaTransfer,
) (event mediaNotice, err error) {
	sid, request, name := job.session, job.request, job.name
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
	source := &mediaReader{ctx: ctx, driver: t.driver, sid: sid, handle: remote.Stream, tab: t, job: job}
	defer func() { err = errors.Join(err, source.close()) }()
	if job.pdf {
		event = mediaNotice{Type: mediaDownload, Name: name, State: downloadReady}
		event.DocumentID, err = t.media.pdf.Store(t.id, mimePDF, name, true, source)
	} else {
		event, err = t.storeDownload(ctx, name, source)
	}
	event.Size = source.size
	return event, err
}

func (t *liveTab) storeDownload(ctx context.Context, name string, source io.Reader) (event mediaNotice, err error) {
	event = mediaNotice{Type: mediaDownload, Name: name, State: downloadReady}
	if t.profile.Ephemeral {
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
	} else {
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
	size        int64
	ctx         context.Context
	driver      PageDriver
	sid, handle string
	buf         []byte
	eof         bool
	tab         *liveTab
	job         mediaTransfer
}

func (s *mediaReader) close() error {
	if s.handle == "" {
		return nil
	}
	clean, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), time.Second)
	defer cancel()
	handle := s.handle
	s.handle = ""
	return s.driver.Call(clean, s.sid, 0, "IO.close", map[string]string{"handle": handle}, nil)
}

// Recheck access after the final read, before storage publishes any bytes.
func (s *mediaReader) finish() error {
	if err := s.close(); err != nil {
		return err
	}
	if s.ctx.Err() != nil || !s.job.valid(s.tab) {
		return denied()
	}
	return io.EOF
}

func (s *mediaReader) Read(p []byte) (int, error) {
	if len(s.buf) == 0 {
		if s.eof {
			return 0, s.finish()
		}
		if !s.job.valid(s.tab) {
			return 0, denied()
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
				return 0, s.finish()
			}
			return 0, io.ErrNoProgress
		}
	}
	n := copy(p, s.buf)
	s.buf = s.buf[n:]
	s.size += int64(n)
	return n, nil
}

func (m *Manager) PDF(ctx context.Context, a Actor, tab, id string) (PDFDocument, error) {
	return m.PDFForDocument(ctx, a, tab, id, 0)
}

func (m *Manager) PDFForDocument(ctx context.Context, a Actor, tab, id string, generation uint64) (PDFDocument, error) {
	t, err := m.lookup(ctx, a, tab)
	if err != nil {
		return PDFDocument{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if generation != 0 && generation != t.media.document {
		return PDFDocument{}, staleRef()
	}
	doc, err := t.media.pdf.Get(tab, id)
	if err != nil && generation != 0 {
		return PDFDocument{}, staleRef()
	}
	return doc, err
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
	t.media.replayMu.Lock()
	defer t.media.replayMu.Unlock()
	ctx, cancel := context.WithTimeout(t.media.life, 3*time.Second)
	defer cancel()
	events, err := t.downloadNotices(ctx)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.media.pdf.mu.Lock()
	if doc := t.media.pdf.id; doc != "" {
		events = append(events, mediaNotice{Type: mediaDownload, DocumentID: doc, Name: t.media.pdf.name,
			State: downloadReady, Size: int64(len(t.media.pdf.data)), DocumentGen: t.media.document})
	}
	t.media.pdf.mu.Unlock()
	for _, event := range events {
		if t.profile.Ephemeral && event.DownloadID != "" && event.DownloadID != t.media.downloadID {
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
	if t.pageDialogLocked() {
		if err := t.sendDialogLocked(viewer); err != nil {
			return err
		}
	}
	return t.replayPopupsLocked(viewer)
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
