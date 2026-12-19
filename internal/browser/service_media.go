package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"strconv"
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
	dialogRelease              *dialogRelease
	download                   *VolatileDownload
	downloadID, downloadName   string
	latest                     mediaNotice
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

func normalizeViewport(v Viewport) (Viewport, error) {
	if v == (Viewport{}) || v.Mode == viewportFill && v.Width == 0 && v.Height == 0 {
		v.Width, v.Height = 1280, 800
	}
	if v.Mode == "" {
		v.Mode = viewportFreeform
	}
	return ValidateViewport(v)
}

func (c MediaConfig) initialViewport(v Viewport) (Viewport, error) {
	if v == (Viewport{}) && c.DefaultViewport != "" {
		if id, ok := strings.CutPrefix(c.DefaultViewport, "preset:"); ok {
			v = Viewport{Mode: viewportPreset, PresetID: id}
		} else if c.DefaultViewport == viewportFill {
			v.Mode = viewportFill
		} else {
			width, height, _ := strings.Cut(c.DefaultViewport, "x")
			w, err := strconv.Atoi(width)
			if err != nil {
				return Viewport{}, invalidAction()
			}
			h, err := strconv.Atoi(height)
			if err != nil {
				return Viewport{}, invalidAction()
			}
			v = Viewport{Mode: viewportFreeform, Width: w, Height: h}
		}
	}
	return normalizeViewport(v)
}

const systemColorScheme = "system"

func (t *liveTab) initializeDisplay(ctx context.Context, v Viewport, scheme string) error {
	if err := t.resize(ctx, 1, v); err != nil {
		return err
	}
	if scheme == systemColorScheme {
		return nil
	}
	return t.setAppearance(ctx, 1, scheme, nil)
}

// The renderer scales the viewport. Only color emulation changes the page.
func (t *liveTab) setAppearance(ctx context.Context, epoch uint64, scheme string, zoom *float64) error {
	if scheme != "" {
		features := []map[string]string{}
		if scheme != systemColorScheme {
			features = append(features, map[string]string{fieldName: "prefers-color-scheme", fieldValue: scheme})
		}
		args := map[string]any{"features": features}
		if err := t.driver.Call(ctx, "", epoch, "Emulation.setEmulatedMedia", args, nil); err != nil {
			return err
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if scheme != "" {
		t.info.ColorScheme = scheme
	}
	if zoom != nil {
		t.info.Zoom = *zoom
	}
	return nil
}

func (t *liveTab) resizeMedia(ctx context.Context, epoch uint64, v Viewport) error {
	v, err := normalizeViewport(v)
	if err != nil {
		return err
	}
	_, err = t.media.viewport.Resize(ctx, v, func(ctx context.Context, v Viewport, rev uint64) error {
		args := map[string]any{
			fieldWidth:          v.Width,
			fieldHeight:         v.Height,
			"mobile":            v.Mode == viewportPreset,
			"deviceScaleFactor": 1,
		}
		if err := t.driver.Call(ctx, "", epoch, "Emulation.setDeviceMetricsOverride", args, nil); err != nil {
			return err
		}
		t.mu.Lock()
		t.info.Viewport = v
		t.mu.Unlock()
		t.broadcastMedia(
			map[string]any{
				fieldType:     fieldViewport,
				fieldViewport: v,
				"revision":    rev,
				fieldWidth:    v.Width,
				fieldHeight:   v.Height,
			},
		)
		return nil
	})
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
	t.media.inputSession, t.media.inputCancel = session, cancel
	t.mu.Unlock()
	err := t.driver.Call(input, session, epoch, method, params, nil)
	t.mu.Lock()
	t.media.inputCancel = nil
	t.mu.Unlock()
	if errors.Is(err, context.Canceled) && errors.Is(context.Cause(input), errInputOpenedDialog) {
		return errInputOpenedDialog
	}
	return err
}

type dialogRelease struct {
	epoch  uint64
	method string
	params map[string]any
}

// A stream sends the release separately. Chromium can acknowledge it while
// the dialog is open without delivering it to the page.
func (t *liveTab) pauseStreamInput(epoch uint64, method string, params map[string]any) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.PendingDialog == nil || t.media.authRequest != "" || t.media.dialogSession != "" {
		return false
	}
	isRelease := method == cdpDispatchKeyEvent && params[fieldType] == cdpKeyUp ||
		method == cdpDispatchMouseEvent && params[fieldType] == cdpMouseReleased
	if isRelease && t.media.dialogRelease == nil {
		t.media.dialogRelease = &dialogRelease{epoch: epoch, method: method, params: params}
	}
	return true
}

// A compound action stops at the dialog. Keep only its matching release.
func (t *liveTab) deferDialogRelease(session string, epoch uint64, method string, input any) {
	params, ok := input.(map[string]any)
	if !ok {
		return
	}
	var release map[string]any
	switch params[fieldType] {
	case cdpKeyDown, cdpRawKeyDown:
		release = maps.Clone(params)
		release[fieldType] = cdpKeyUp
		delete(release, fieldText)
		delete(release, "commands")
	case cdpMousePressed, cdpMouseMoved:
		if params["button"] != mouseButtonLeft {
			return
		}
		release = maps.Clone(params)
		release[fieldType] = cdpMouseReleased
		if params[fieldType] == cdpMouseMoved {
			release["clickCount"] = 1
		}
	default:
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.PendingDialog != nil && t.media.dialogSession == session && t.media.authRequest == "" {
		t.media.dialogRelease = &dialogRelease{epoch: epoch, method: method, params: release}
	}
}

func (t *liveTab) mediaEvent(ctx context.Context, e CDPEvent) (bool, error) {
	switch e.Method {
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
	t.media.dialogRelease = nil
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
	release := t.media.dialogRelease
	t.mu.Unlock()
	if dialog == nil {
		return invalidAction()
	}
	if err := HandleDialog(a, *dialog, answer); err != nil {
		return err
	}
	if auth == "" {
		err := t.driver.Call(
			ctx,
			sid,
			epoch,
			"Page.handleJavaScriptDialog",
			map[string]any{"accept": answer.Accept, "promptText": answer.PromptText},
			nil,
		)
		if err != nil || release == nil || release.epoch != epoch {
			return err
		}
		// A takeover fences the old epoch and releases its inputs in the driver.
		err = t.dispatchInput(ctx, sid, epoch, release.method, release.params)
		if errors.Is(err, errInputOpenedDialog) {
			return nil
		}
		return err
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
