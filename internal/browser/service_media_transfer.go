package browser

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

const (
	// Chromium holds the response of each waiting file, so a page cannot queue an unlimited number.
	maxWaitingTransfers = 32
	// A slow server can send one byte per minute. Bound its time at the head of the queue.
	transferTotalLimit     = 30 * time.Minute
	transferStallLimit     = time.Minute
	transferReportInterval = 500 * time.Millisecond

	downloadStarted  = "started"
	downloadProgress = "progress"
	downloadReady    = "ready"
	downloadFailed   = "failed"

	transferQueueFull   = "queue_full"
	transferStalled     = "stalled"
	transferExpired     = "expired"
	transferTooLarge    = "too_large"
	transferStorageFull = "storage_full"
	transferPageChanged = "page_changed"
)

var (
	errTransferQueue       = errors.New("too many browser downloads wait")
	errDownloadStorageFull = errors.New("the browser download would exceed the storage limit")
	errTransferStalled     = errors.New("the server sent no data")
)

// Chromium retains the bodies for both paused requests and cached images.
type mediaTransfer struct {
	// A PDF that opens in the page has no transfer ID and no notices.
	id                                    string
	imageURL                              string
	cause                                 *pageCause
	session, request, frame, loader, name string
	generation, document                  uint64
	total                                 int64
	pdf                                   bool
}

// transferNotice reports a file that is not ready. It has no download ID, so an older client ignores it.
type transferNotice struct {
	Type       string `json:"type"`
	TransferID string `json:"transfer_id"`
	State      string `json:"state"`
	Name       string `json:"filename"`
	Size       int64  `json:"size,omitempty"`
	Received   int64  `json:"received,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

func newTransferID() string { return "transfer_" + rand.Text() }

func (job mediaTransfer) notice(state string) transferNotice {
	return transferNotice{Type: mediaDownload, TransferID: job.id, State: state, Name: job.name, Size: job.total}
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
	return !tainted && !job.pageChanged(t)
}

func (job mediaTransfer) pageChanged(t *liveTab) bool {
	return t.driver.DriverGeneration() != job.generation || t.frameGeneration(job.frame) != job.document
}

// startTransfer shows the file before the reader can report its progress or its end.
func (t *liveTab) startTransfer(ctx context.Context, job mediaTransfer) {
	switch {
	case !job.valid(t):
		// A page that hides its content also hides the name of the file.
		job.id = ""
	case job.id != "":
		t.reportTransfer(job.notice(downloadStarted))
	}
	if err := t.queueTransfer(job); err != nil {
		t.failTransfer(ctx, job, err)
	}
}

// One reader per tab preserves the order of downloads and limits memory use.
func (t *liveTab) queueTransfer(job mediaTransfer) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.VaultTainted {
		return denied()
	}
	if err := t.media.life.Err(); err != nil {
		return err
	}
	if queue := t.media.transfers; queue != nil {
		select {
		case queue <- job:
			return nil
		default:
			return errTransferQueue
		}
	}
	queue := make(chan mediaTransfer, maxWaitingTransfers)
	t.media.transfers = queue
	t.workers.Go(func() {
		for {
			t.transfer(job)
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
	return nil
}

func (t *liveTab) transfer(job mediaTransfer) {
	ctx, cancel := context.WithTimeout(t.media.life, transferTotalLimit)
	defer cancel()
	receive := t.receiveFile
	if job.imageURL != "" {
		receive = t.transferMenuImage
	}
	if err := receive(ctx, job); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = errors.Join(err, context.DeadlineExceeded)
		}
		t.failTransfer(ctx, job, err)
	}
}

func (t *liveTab) receiveFile(ctx context.Context, job mediaTransfer) error {
	if ctx.Err() != nil || !job.valid(t) {
		return denied()
	}
	event, err := t.consumeResponse(ctx, job)
	if err == nil && (ctx.Err() != nil || !job.valid(t)) {
		err = denied()
	}
	if err != nil {
		return errors.Join(err, t.discardTransfer(ctx, event))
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
	event.TransferID = job.id
	t.sendDownload(event, job.cause)
	clean, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	if err := t.driver.Call(clean, job.session, 0, "Fetch.fulfillRequest",
		map[string]any{fieldRequestID: job.request, "responseCode": 204, "body": ""}, nil); err != nil {
		// The file is complete. Only the page still waits for its navigation.
		slog.WarnContext(ctx, "Cannot end the request of a browser download.", fieldTabID, t.id,
			"error", pageFailure(err))
	}
	return nil
}

// failTransfer reports the end of a file to the viewers and the log, and releases its request.
func (t *liveTab) failTransfer(ctx context.Context, job mediaTransfer, err error) {
	notice := job.notice(downloadFailed)
	notice.Reason = t.transferFailure(job, err)
	if job.id != "" {
		t.reportTransfer(notice)
	}
	if t.media.life.Err() == nil {
		slog.WarnContext(ctx, "Cannot complete a browser download.", fieldTabID, t.id,
			"reason", notice.Reason, "error", transferCause(err))
	}
	if job.imageURL != "" {
		return
	}
	if err := t.abortTransfer(ctx, job); err != nil && !cdp.IsCanceledFetchReply(err) {
		slog.WarnContext(ctx, "Cannot end the request of a browser download.", fieldTabID, t.id,
			"error", pageFailure(err))
	}
}

func (t *liveTab) abortTransfer(ctx context.Context, job mediaTransfer) error {
	clean, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	t.broadcastMedia(map[string]string{fieldType: eventError, "code": "browser_media_failed"})
	return t.driver.Call(clean, job.session, 0, cdpFailRequest,
		map[string]string{fieldRequestID: job.request, "errorReason": "Aborted"}, nil)
}

func (t *liveTab) transferFailure(job mediaTransfer, err error) string {
	if errors.Is(err, errTransferQueue) {
		return transferQueueFull
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return transferExpired
	}
	if errors.Is(err, errDownloadStorageFull) {
		return transferStorageFull
	}
	if errors.Is(err, errTransferStalled) {
		return transferStalled
	}
	if e, ok := errors.AsType[*Error](err); ok && e.Code == ErrorCodeResultTooLarge {
		return transferTooLarge
	}
	if job.pageChanged(t) {
		return transferPageChanged
	}
	return downloadFailed
}

// transferCause keeps the path of the file out of the log.
func transferCause(err error) string {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return e.Op + ": " + e.Err.Error()
	}
	for _, known := range []error{errTransferQueue, errTransferStalled, errDownloadStorageFull} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return pageFailure(err)
}

// reportTransfer sends the state of a file to the viewers and keeps it for a viewer that attaches later.
func (t *liveTab) reportTransfer(notice transferNotice) {
	if notice.State == downloadFailed {
		t.endTransfer(notice.TransferID)
	} else {
		t.mu.Lock()
		if i := t.transferIndexLocked(notice.TransferID); i >= 0 {
			t.media.active[i] = notice
		} else {
			t.media.active = append(t.media.active, notice)
		}
		t.mu.Unlock()
	}
	t.broadcastMedia(notice)
}

func (t *liveTab) endTransfer(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if i := t.transferIndexLocked(id); i >= 0 {
		t.media.active = slices.Delete(t.media.active, i, i+1)
	}
}

func (t *liveTab) transferIndexLocked(id string) int {
	return slices.IndexFunc(t.media.active, func(n transferNotice) bool { return n.TransferID == id })
}

// withStallLimit ends a command that gets no answer. Each answer starts the limit again.
func withStallLimit(ctx context.Context, run func(context.Context) error) error {
	work, cancel := context.WithTimeout(ctx, transferStallLimit)
	defer cancel()
	err := run(work)
	if err != nil && work.Err() != nil && ctx.Err() == nil {
		return errTransferStalled
	}
	return err
}
