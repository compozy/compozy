package ginutil

import (
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

var (
	slowRequestThreshold atomic.Int64
	slowRequestObserver  atomic.Pointer[func(time.Duration)]
)

// SetSlowRequestThreshold sets the process threshold. Zero restores the one-second default.
func SetSlowRequestThreshold(threshold time.Duration) {
	slowRequestThreshold.Store(int64(threshold))
}

// SetSlowRequestObserver installs a nonblocking callback. Pass nil to remove it.
func SetSlowRequestObserver(observer func(time.Duration)) {
	if observer == nil {
		slowRequestObserver.Store(nil)
		return
	}
	slowRequestObserver.Store(&observer)
}

func observeSlowRequest(elapsed time.Duration, notes *requestNotes, header http.Header) bool {
	threshold := time.Duration(slowRequestThreshold.Load())
	if threshold <= 0 {
		threshold = time.Second
	}
	if elapsed < threshold || !notes.streamedAt.IsZero() {
		return false
	}
	mediaType, _, _ := strings.Cut(header.Get("Content-Type"), ";")
	if strings.EqualFold(strings.TrimSpace(mediaType), "text/event-stream") {
		return false
	}
	if observer := slowRequestObserver.Load(); observer != nil {
		(*observer)(elapsed)
	}
	return true
}
