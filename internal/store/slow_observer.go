package store

import (
	"sync/atomic"
	"time"
)

var (
	slowStatementThreshold atomic.Int64
	slowObserver           atomic.Pointer[func(string, time.Duration)]
)

// SetSlowStatementThreshold sets the statement and write threshold. Zero restores the one-second default.
func SetSlowStatementThreshold(threshold time.Duration) {
	slowStatementThreshold.Store(int64(threshold))
}

// SetSlowObserver installs a nonblocking callback for "statement" and "write". Pass nil to remove it.
func SetSlowObserver(observer func(kind string, duration time.Duration)) {
	if observer == nil {
		slowObserver.Store(nil)
		return
	}
	slowObserver.Store(&observer)
}

func observeSlowOperation(kind string, duration time.Duration) bool {
	threshold := time.Duration(slowStatementThreshold.Load())
	if threshold <= 0 {
		threshold = time.Second
	}
	if duration < threshold {
		return false
	}
	if observer := slowObserver.Load(); observer != nil {
		(*observer)(kind, duration)
	}
	return true
}
