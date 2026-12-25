package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/browser/cdp"
)

const (
	DesktopAuthEnded   = "Desktop.authEnded"
	cdpFrameDetached   = "Page.frameDetached"
	cdpDocumentUpdated = "DOM.documentUpdated"
	cdpChildRemoved    = "DOM.childNodeRemoved"
)

type MediaConfig struct {
	Attachments     SessionAttachmentWriter
	UploadRoots     func(context.Context, Actor) ([]string, error)
	DefaultViewport string
}

type tabMedia struct {
	windowOpen       *windowOpen
	manager          *Manager
	cfg              MediaConfig
	life             context.Context
	mainFrameID      string
	capturedLoaderID string
	viewport         ViewportState
	pdf              PDFCache
	annotation       mediaAnnotation
	// t.mu protects pending input and notices for the current document.
	blockedPopups              []string
	chooser                    *mediaChooser
	dialogSession, authRequest string
	inputSession               string
	inputCancel                context.CancelCauseFunc
	commands                   map[<-chan struct{}]context.CancelCauseFunc
	displayCancel              context.CancelCauseFunc
	dialogReleases             []dialogRelease
	download                   *VolatileDownload
	downloadID, downloadName   string
	latest                     mediaNotice
	replayMu                   sync.Mutex
	document                   uint64
	answering                  *Dialog
	closeRequest               *pageClose
	transfers                  chan mediaTransfer
	active                     []transferNotice
	streamEpoch                uint64
	journal                    interactionJournal
	navigations                int
}

type mediaChooser struct {
	files UploadChooser
	info  FileChooser
	node  NodeRef
}

func (t *liveTab) initMedia(life context.Context, cfg *ServiceConfig) {
	t.media.cfg = cfg.Media
	t.control.bindPage(t)
	t.media.life = life
	t.media.document = 1
	if cfg.Journal != nil && !t.profile.Ephemeral {
		t.media.journal.queue = make(chan journalEvent, 8)
		t.workers.Go(func() { t.writeInteractions(life) })
	}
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
	t.media.blockedPopups = nil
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
		slog.Warn("Cannot encode the browser event", fieldTabID, t.id, "cause", diagnostics.FailureReason(err))
		return
	}
	for _, viewer := range t.hub.Viewers() {
		if err := viewer.window.Control(data); err != nil {
			slog.Debug("Cannot send the browser event", fieldTabID, t.id)
		}
	}
}

func (t *liveTab) waitingForInputLocked() bool {
	return t.info.PendingDialog != nil || len(t.info.PendingFileChoosers) != 0
}

// The catalog also serves hidden tabs. Its manager lock must follow the tab unlock.
func (t *liveTab) unlockAndNotifyInputWait(wasWaiting bool) {
	changed := t.waitingForInputLocked() != wasWaiting
	t.mu.Unlock()
	if changed {
		t.publishActivity(true)
	}
}

func (t *liveTab) clearChooserLocked() {
	if c := t.media.chooser; c != nil {
		c.files.Set(FileChooser{})
		t.media.chooser = nil
	}
	t.info.PendingFileChoosers = []FileChooser{}
}

// The chooser ends with its document, its frame or the session of its frame.
func (t *liveTab) chooserEndedLocked(method string, p pageEvent, main bool) bool {
	c := t.media.chooser
	if c == nil {
		return false
	}
	frameChanged := c.node.FrameID != "" && (c.node.FrameID == p.FrameID || c.node.FrameID == p.Frame.ID) &&
		(method == cdpPageFrameNavigated || method == cdpFrameDetached)
	sessionClosed := c.node.CDPSessionID != "" && c.node.CDPSessionID == p.SessionID
	return main || frameChanged || sessionClosed
}

func (t *liveTab) openChooser(ctx context.Context, sid string, p pageEvent) {
	if p.BackendNodeID <= 0 {
		return
	}
	t.mu.Lock()
	doc := t.media.document
	t.mu.Unlock()
	info := FileChooser{
		DocumentGen: doc,
		ChooserID:   "fc_" + rand.Text(),
		Accept:      []string{},
		Multiple:    p.Mode == "selectMultiple",
	}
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
	wasWaiting := t.waitingForInputLocked()
	t.clearChooserLocked()
	t.media.chooser = c
	t.info.PendingFileChoosers = []FileChooser{info}
	t.unlockAndNotifyInputWait(wasWaiting)
	t.broadcastMedia(struct {
		Type string `json:"type"`
		FileChooser
	}{"file_chooser", info})
}

var errInputOpenedDialog = cdp.ErrInputInterrupted

// Chromium can defer an Input reply until the page dialog closes. Release the
// session's mutation queue so the next operation can answer that dialog.
// Only this dialog can interrupt the driver's wait for the original reply.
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
	if stream && (err == nil || errors.Is(context.Cause(input), errInputOpenedDialog)) {
		t.journalInputLocked(epoch)
	}
	t.mu.Unlock()
	if errors.Is(err, cdp.ErrDialogPending) ||
		errors.Is(err, context.Canceled) && errors.Is(context.Cause(input), errInputOpenedDialog) {
		return errInputOpenedDialog
	}
	return err
}

func (t *liveTab) mediaEvent(ctx context.Context, e CDPEvent) (bool, error) {
	switch e.Method {
	case cdpFetchRequestPaused:
		return t.mediaResponse(ctx, e)
	case cdpPageFrameNavigated,
		cdpPageNavigatedWithinDocument,
		cdpFrameDetached,
		cdpTargetDetachedFromTarget,
		"Page.frameAttached", cdpChildRemoved, cdpDocumentUpdated:
		return t.invalidateMedia(ctx, e)
	case DesktopAuthEnded:
		return true, t.endDesktopAuth(e)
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
	return true, t.dialogEvent(ctx, e, &p)
}

func (t *liveTab) dialogEvent(ctx context.Context, e CDPEvent, p *pageEvent) error {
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
		dialog = &Dialog{Type: dialogHTTPAuth, Message: t.values.Scrub(p.Request.URL)}
	}
	t.mu.Lock()
	if t.info.PendingDialog != nil && auth != "" && t.media.answering != t.info.PendingDialog {
		t.mu.Unlock()
		err := t.driver.Call(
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
		if errors.Is(err, staleRef()) {
			// The app already canceled this challenge.
			return nil
		}
		return err
	}
	if dialog != nil {
		dialog.DialogID = "dlg_" + rand.Text()
		dialog.DocumentGen = t.media.document
	}
	t.closeDialogLocked(dialog)
	t.media.answering = nil
	resume := t.pageDialogLocked() && dialog == nil
	wasWaiting := t.waitingForInputLocked()
	t.info.PendingDialog = dialog
	t.media.dialogReleases = nil
	t.media.dialogSession = e.SessionID
	t.media.authRequest = auth
	if auth != "" && t.nav.openWait != nil {
		t.nav.openWait.cancel(errOpeningSignIn)
	}
	if t.pageDialogLocked() {
		t.interruptCommandsLocked(dialog)
	}
	if resume {
		t.scheduleDisplayReplay(false, false)
	}
	t.unlockAndNotifyInputWait(wasWaiting)
	t.broadcastDialog(dialog != nil && auth == "")
	return nil
}

func (t *liveTab) endDesktopAuth(e CDPEvent) error {
	var p pageEvent
	if err := json.Unmarshal(e.Params, &p); err != nil {
		return err
	}
	t.mu.Lock()
	dialog := t.info.PendingDialog
	match := dialog != nil && p.RequestID != "" && t.media.authRequest == p.RequestID
	t.mu.Unlock()
	if match {
		t.finishDialogAnswer(dialog)
	}
	return nil
}

func (t *liveTab) sendDialogLocked(viewer *Viewer) error {
	data, err := json.Marshal(map[string]any{fieldType: actionDialog, actionDialog: t.info.PendingDialog})
	if err != nil {
		return err
	}
	return viewer.window.Control(data)
}

func (t *liveTab) broadcastDialog(opening bool) {
	viewers := t.hub.Viewers()
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, viewer := range viewers {
		// Drop pending stills and invalidate any capture in progress. The
		// close notice wakes even a viewer of an otherwise static page.
		if opening {
			viewer.window.DiscardFrames()
		}
		if err := t.sendDialogLocked(viewer); err != nil {
			slog.Debug("Cannot send the browser dialog.", fieldTabID, t.id)
		}
	}
}

func (t *liveTab) answerDialog(ctx context.Context, a Actor, epoch uint64, answer DialogAnswer) error {
	return t.submitDialog(ctx, a, epoch, answer, &dialogResult{})
}

func (t *liveTab) submitDialog(
	ctx context.Context,
	a Actor,
	epoch uint64,
	answer DialogAnswer,
	result *dialogResult,
) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.mu.Lock()
	dialog, sid, auth := t.info.PendingDialog, t.media.dialogSession, t.media.authRequest
	releases := slices.Clone(t.media.dialogReleases)
	identified := answer.DialogID != "" || answer.DocumentGen != 0
	if dialog == nil || t.media.answering == dialog || auth != "" && !identified ||
		identified && (answer.DialogID != dialog.DialogID || answer.DocumentGen != dialog.DocumentGen) {
		t.mu.Unlock()
		return staleRef()
	}
	if auth != "" && (a.Kind != ActorHuman || !a.IsOperator) {
		t.mu.Unlock()
		return failure(ErrorCodeOperatorOnly, "Only the operator can answer an HTTP sign-in request.")
	}
	if err := HandleDialog(a, *dialog, answer); err != nil {
		t.mu.Unlock()
		return err
	}
	intent := t.beginCloseAnswerLocked(dialog, answer.Accept)
	t.media.answering = dialog
	t.mu.Unlock()
	defer func() {
		if err != nil {
			t.failDialogAnswer(dialog, intent)
		}
	}()
	if auth == "" {
		if err := t.answerPageDialog(ctx, sid, epoch, answer, releases, result); err != nil {
			return err
		}
		result.Leave = t.leaveResult(dialog, answer, result.Leave)
		t.finishDialogAnswer(dialog)
		if intent != nil {
			return t.finishPageClose(ctx, intent, answer.Accept, result)
		}
		return nil
	}
	if err := t.answerAuth(ctx, sid, epoch, auth, answer); err != nil {
		return err
	}
	t.finishDialogAnswer(dialog)
	return nil
}

func (t *liveTab) answerAuth(ctx context.Context, sid string, epoch uint64, auth string, answer DialogAnswer) error {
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
		if errors.Is(err, staleRef()) {
			return staleRef()
		}
		return failure(ErrorCodeInvalidRequest, "The browser could not answer the sign-in request.")
	}
	return nil
}

// The command reply can reach the caller before the close event reaches the
// tab. Permit the next command without clearing a newer dialog.
func (t *liveTab) finishDialogAnswer(dialog *Dialog) {
	t.mu.Lock()
	wasWaiting := t.waitingForInputLocked()
	resume := false
	if t.info.PendingDialog == dialog {
		resume = t.pageDialogLocked()
		t.info.PendingDialog = nil
		t.media.answering = nil
		t.media.authRequest = ""
		t.media.dialogReleases = nil
		if resume {
			t.scheduleDisplayReplay(false, false)
		}
	}
	t.unlockAndNotifyInputWait(wasWaiting)
	if resume || dialog.Type == dialogHTTPAuth {
		t.broadcastDialog(false)
	}
}

func (t *liveTab) invalidateMedia(ctx context.Context, e CDPEvent) (bool, error) {
	var p pageEvent
	if err := json.Unmarshal(e.Params, &p); err != nil {
		return true, err
	}
	main := e.SessionID == "" && e.Method == cdpPageFrameNavigated && p.Frame.ParentID == ""
	if main {
		if !t.control.documentChanged(p.Frame.LoaderID) && t.resetDesktopContext(p.Frame.ID) {
			return true, nil
		}
	} else {
		t.control.invalidateFrameInput(e, p)
	}
	if err := t.annotationEvent(ctx, e, p, main); err != nil {
		slog.WarnContext(
			ctx,
			"Cannot restore browser styles after navigation",
			fieldTabID,
			t.id,
			"cause",
			diagnostics.FailureReason(err),
		)
	}
	t.mu.Lock()
	wasWaiting := t.waitingForInputLocked()
	if main || e.Method == cdpPageNavigatedWithinDocument && e.SessionID == "" {
		t.media.pdf.Invalidate()
	}
	if t.chooserEndedLocked(e.Method, p, main) {
		t.clearChooserLocked()
	}
	resume := false
	if main {
		resume = t.pageDialogLocked()
		t.closeDialogLocked(nil)
		t.media.document++
		t.media.windowOpen = nil
		t.media.blockedPopups = nil
		t.info.PendingDialog = nil
		t.media.answering = nil
		t.media.dialogReleases = nil
		t.media.authRequest = ""
	}
	if resume {
		t.scheduleDisplayReplay(false, false)
	}
	t.unlockAndNotifyInputWait(wasWaiting)
	return false, nil
}
