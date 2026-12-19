package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"
)

type MediaConfig struct {
	Attachments     SessionAttachmentWriter
	UploadRoots     func(context.Context, Actor) ([]string, error)
	DefaultViewport string
}

type tabMedia struct {
	manager          *Manager
	cfg              MediaConfig
	life             context.Context
	mainFrameID      string
	capturedLoaderID string
	viewport         ViewportState
	pdf              PDFCache
	annotation       mediaAnnotation
	// t.mu protects pending input and volatile download state.
	chooser                    *mediaChooser
	dialogSession, authRequest string
	inputSession               string
	inputCancel                context.CancelCauseFunc
	dialogReleases             []dialogRelease
	download                   *VolatileDownload
	downloadID, downloadName   string
	latest                     mediaNotice
	transfers                  chan mediaTransfer
	streamEpoch                uint64
	lastInput                  time.Time
	lastInputEpoch             uint64
	navigations                int
	popups                     uint64
}

type mediaChooser struct {
	files UploadChooser
	info  FileChooser
	node  NodeRef
}

func (t *liveTab) initMedia(life context.Context, cfg ServiceConfig) {
	t.media.cfg = cfg.Media
	t.media.life = life
	s := &t.media.annotation
	s.mu.Lock()
	s.doc++
	s.mu.Unlock()
}

func (t *liveTab) closeMedia() error {
	err := t.invalidateAnnotation()
	t.media.pdf.Invalidate()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.clearChooserLocked()
	if t.media.download != nil {
		err = errors.Join(err, t.media.download.Close())
		t.media.download = nil
		t.media.latest = mediaNotice{}
	}
	return err
}

func (t *liveTab) broadcastMedia(msg any) {
	data, err := json.Marshal(msg)
	if err != nil {
		slog.Warn("Cannot encode the browser event", fieldTabID, t.id)
		return
	}
	for _, viewer := range t.hub.Viewers() {
		if err := viewer.window.Control(data); err != nil {
			slog.Debug("Cannot send the browser event", fieldTabID, t.id)
		}
	}
}

func (t *liveTab) clearChooserLocked() {
	if c := t.media.chooser; c != nil {
		c.files.Set(FileChooser{})
		t.media.chooser = nil
	}
	t.info.PendingFileChoosers = []FileChooser{}
}

func (t *liveTab) openChooser(ctx context.Context, sid string, p pageEvent) {
	if p.BackendNodeID <= 0 {
		return
	}
	info := FileChooser{ChooserID: "fc_" + rand.Text(), Accept: []string{}, Multiple: p.Mode == "selectMultiple"}
	var desc struct{ Node struct{ Attributes []string } }
	if err := t.driver.Call(
		ctx,
		sid,
		0,
		cdpDescribeNode,
		map[string]int64{fieldBackendNodeID: p.BackendNodeID},
		&desc,
	); err == nil {
		attrs := desc.Node.Attributes
		for i := 0; i+1 < len(attrs); i += 2 {
			if attrs[i] == "accept" {
				for value := range strings.SplitSeq(capChars(t.values.Scrub(attrs[i+1]), 1024), ",") {
					if v := strings.TrimSpace(value); v != "" {
						info.Accept = append(info.Accept, v)
					}
				}
			}
		}
	}
	c := &mediaChooser{info: info, node: NodeRef{CDPSessionID: sid, FrameID: p.FrameID, BackendNodeID: p.BackendNodeID}}
	c.files.Set(info)
	t.mu.Lock()
	t.clearChooserLocked()
	t.media.chooser = c
	t.info.PendingFileChoosers = []FileChooser{info}
	t.mu.Unlock()
	t.broadcastMedia(struct {
		Type string `json:"type"`
		FileChooser
	}{"file_chooser", info})
}

var errInputOpenedDialog = errors.New("browser input opened a dialog")

// Chromium can defer an Input reply until the page dialog closes. Release the
// session's mutation queue so the next operation can answer that dialog.
// The driver retains the original command in its epoch fence until its reply.
func (t *liveTab) dispatchInput(ctx context.Context, session string, epoch uint64, method string, params any) error {
	if method != cdpDispatchMouseEvent && method != cdpDispatchKeyEvent && method != cdpInsertText {
		return t.driver.Call(ctx, session, epoch, method, params, nil)
	}
	input, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	t.mu.Lock()
	stream := epoch != 0 && t.media.streamEpoch == epoch
	t.media.streamEpoch = 0
	t.media.inputSession, t.media.inputCancel = session, cancel
	t.mu.Unlock()
	err := t.driver.Call(input, session, epoch, method, params, nil)
	t.mu.Lock()
	t.media.inputCancel = nil
	record := stream && (err == nil || errors.Is(context.Cause(input), errInputOpenedDialog)) &&
		(t.media.lastInputEpoch != epoch || time.Since(t.media.lastInput) >= time.Second)
	if record {
		t.media.lastInputEpoch = epoch
		t.media.lastInput = time.Now()
	}
	t.mu.Unlock()
	if record {
		t.recordInteraction(ctx, opAct, "")
	}
	if errors.Is(err, context.Canceled) && errors.Is(context.Cause(input), errInputOpenedDialog) {
		return errInputOpenedDialog
	}
	return err
}

func (t *liveTab) mediaEvent(ctx context.Context, e CDPEvent) (bool, error) {
	switch e.Method {
	case "Target.attachedToTarget":
		var p pageEvent
		if json.Unmarshal(e.Params, &p) == nil && p.TargetInfo.Type == targetPage {
			t.mu.Lock()
			t.media.popups++
			t.mu.Unlock()
		}
		return false, nil
	case cdpFetchRequestPaused:
		return t.mediaResponse(ctx, e)
	case cdpPageFrameNavigated,
		cdpPageNavigatedWithinDocument,
		"Page.frameDetached",
		cdpTargetDetachedFromTarget,
		"DOM.documentUpdated":
		return t.invalidateMedia(e)
	case "Page.fileChooserOpened", "Page.javascriptDialogOpening", "Page.javascriptDialogClosed", "Fetch.authRequired":
	default:
		return false, nil
	}
	var p pageEvent
	if err := json.Unmarshal(e.Params, &p); err != nil {
		return true, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if e.Method == "Page.fileChooserOpened" {
		t.openChooser(ctx, e.SessionID, p)
		return true, nil
	}
	var dialog *Dialog
	auth := ""
	switch e.Method {
	case "Page.javascriptDialogOpening":
		dialog = &Dialog{
			Type:          p.Type,
			Message:       t.values.Scrub(p.Message),
			DefaultPrompt: t.values.Scrub(p.DefaultPrompt),
		}
	case "Fetch.authRequired":
		auth = p.RequestID
		dialog = &Dialog{Type: "http_auth", Message: t.values.Scrub(p.Request.URL)}
	}
	t.mu.Lock()
	if t.info.PendingDialog != nil && auth != "" {
		t.mu.Unlock()
		return true, t.driver.Call(
			ctx,
			e.SessionID,
			0,
			"Fetch.continueWithAuth",
			map[string]any{
				fieldRequestID:          auth,
				"authChallengeResponse": map[string]string{fieldResponse: "CancelAuth"},
			},
			nil,
		)
	}
	t.info.PendingDialog = dialog
	t.media.dialogReleases = nil
	t.media.dialogSession = e.SessionID
	t.media.authRequest = auth
	if dialog != nil && auth == "" && t.media.inputCancel != nil && e.SessionID == t.media.inputSession {
		t.media.inputCancel(errInputOpenedDialog)
	}
	t.mu.Unlock()
	t.broadcastMedia(map[string]any{fieldType: actionDialog, actionDialog: dialog})
	return true, nil
}

func (t *liveTab) answerDialog(ctx context.Context, a Actor, epoch uint64, answer DialogAnswer) error {
	t.mu.Lock()
	dialog, sid, auth := t.info.PendingDialog, t.media.dialogSession, t.media.authRequest
	releases := t.media.dialogReleases
	t.mu.Unlock()
	if dialog == nil {
		return invalidAction()
	}
	if err := HandleDialog(a, *dialog, answer); err != nil {
		return err
	}
	if auth == "" {
		return t.answerPageDialog(ctx, sid, epoch, answer, releases)
	}
	response := map[string]string{fieldResponse: "CancelAuth"}
	if answer.Accept {
		response = map[string]string{
			fieldResponse: "ProvideCredentials",
			"username":    answer.Username,
			"password":    answer.Password,
		}
		t.values.Register(answer.Password)
	}
	if err := t.driver.Call(
		ctx,
		sid,
		epoch,
		"Fetch.continueWithAuth",
		map[string]any{fieldRequestID: auth, "authChallengeResponse": response},
		nil,
	); err != nil {
		return err
	}
	t.mu.Lock()
	if t.info.PendingDialog == dialog {
		t.info.PendingDialog = nil
		t.media.authRequest = ""
	}
	t.mu.Unlock()
	return nil
}

func (t *liveTab) invalidateMedia(e CDPEvent) (bool, error) {
	if err := t.invalidateAnnotation(); err != nil {
		slog.Warn("Cannot restore browser styles after navigation", fieldTabID, t.id)
	}
	var p pageEvent
	if err := json.Unmarshal(e.Params, &p); err != nil {
		return true, err
	}
	t.mu.Lock()
	main := e.SessionID == "" && e.Method == cdpPageFrameNavigated && p.Frame.ParentID == ""
	if main || e.Method == cdpPageNavigatedWithinDocument && e.SessionID == "" {
		t.media.pdf.Invalidate()
	}
	if c := t.media.chooser; c != nil &&
		(main || c.node.FrameID == p.FrameID || c.node.FrameID == p.Frame.ID ||
			c.node.CDPSessionID != "" && c.node.CDPSessionID == p.SessionID) {
		t.clearChooserLocked()
	}
	if main {
		t.media.authRequest = ""
	}
	t.mu.Unlock()
	return false, nil
}
