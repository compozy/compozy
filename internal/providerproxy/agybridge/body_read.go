package agybridge

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

const (
	errCodeDeadlineExceeded = "DEADLINE_EXCEEDED"
	headerConnection        = "Connection"
	connectionClose         = "close"
	msgBridgeTokenRevoked   = "Bridge token was revoked."
)

func (b *Bridge) readRequestBody(
	w http.ResponseWriter,
	r *http.Request,
	binding tokenBinding,
) ([]byte, bool) {
	if binding.ctx != nil && binding.ctx.Err() != nil {
		w.Header().Set(headerConnection, connectionClose)
		b.writeGenAIError(w, http.StatusUnauthorized, errCodeUnauthenticated, msgBridgeTokenRevoked)
		return nil, false
	}
	if r.ContentLength > b.maxBodyBytes {
		w.Header().Set(headerConnection, connectionClose)
		b.writeGenAIError(
			w,
			http.StatusRequestEntityTooLarge,
			errCodeInvalidArgument,
			"Request body exceeds the 128 MiB limit.",
		)
		return nil, false
	}
	deadline, releaseSlot, ok := b.acquireBodyReadSlot(w, r, binding)
	if !ok {
		return nil, false
	}
	defer releaseSlot()

	rc := http.NewResponseController(w)
	deadlineSupported := rc.SetReadDeadline(deadline) == nil
	var deadlineMu sync.Mutex
	readDone := false

	abortRead := func() {
		deadlineMu.Lock()
		defer deadlineMu.Unlock()
		if readDone {
			return
		}
		if deadlineSupported {
			if err := rc.SetReadDeadline(time.Unix(1, 0)); err != nil {
				b.logger.Debug("agybridge: expire request body read deadline", logKeyError, err)
			}
			return
		}
		if err := r.Body.Close(); err != nil {
			b.logger.Debug("agybridge: close request body reader", logKeyError, err)
		}
	}

	var stopRevoke func() bool
	if binding.ctx != nil {
		stopRevoke = context.AfterFunc(binding.ctx, abortRead)
	}
	var fallbackTimer *time.Timer
	if !deadlineSupported {
		fallbackTimer = time.AfterFunc(max(time.Until(deadline), 0), abortRead)
	}

	limited := http.MaxBytesReader(w, r.Body, b.maxBodyBytes)
	body, err := io.ReadAll(limited)

	deadlineMu.Lock()
	readDone = true
	if err == nil && deadlineSupported {
		if clearErr := rc.SetReadDeadline(time.Time{}); clearErr != nil {
			b.logger.Debug("agybridge: clear request body read deadline", logKeyError, clearErr)
		}
	}
	deadlineMu.Unlock()
	if stopRevoke != nil {
		stopRevoke()
	}
	if fallbackTimer != nil {
		fallbackTimer.Stop()
	}
	if err != nil {
		b.handleRequestBodyReadError(w, binding, err)
		return nil, false
	}
	return body, true
}

func (b *Bridge) acquireBodyReadSlot(
	w http.ResponseWriter,
	r *http.Request,
	binding tokenBinding,
) (time.Time, func(), bool) {
	timeout := b.bodyReadTimeout
	if timeout <= 0 {
		timeout = defaultBodyReadTimeout
	}
	acquireCtx, cancel := context.WithTimeout(r.Context(), timeout)
	var stopRevoke func() bool
	if binding.ctx != nil {
		stopRevoke = context.AfterFunc(binding.ctx, cancel)
	}
	deadline, _ := acquireCtx.Deadline()
	cleanup := func() {
		if stopRevoke != nil {
			stopRevoke()
		}
		cancel()
	}
	if b.bodyReadSem == nil {
		cleanup()
		return deadline, func() {}, true
	}
	select {
	case b.bodyReadSem <- struct{}{}:
		cleanup()
		return deadline, func() { <-b.bodyReadSem }, true
	default:
		if b.onBodyReadBlocked != nil {
			b.onBodyReadBlocked()
		}
	}
	select {
	case b.bodyReadSem <- struct{}{}:
		cleanup()
		return deadline, func() { <-b.bodyReadSem }, true
	case <-acquireCtx.Done():
		cleanup()
		if r.Context().Err() != nil {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set(headerConnection, connectionClose)
		if binding.ctx != nil && binding.ctx.Err() != nil {
			b.writeGenAIError(w, http.StatusUnauthorized, errCodeUnauthenticated, msgBridgeTokenRevoked)
			return time.Time{}, nil, false
		}
		b.writeGenAIError(
			w,
			http.StatusRequestTimeout,
			errCodeDeadlineExceeded,
			"Timed out waiting to read request body.",
		)
		return time.Time{}, nil, false
	}
}

func (b *Bridge) handleRequestBodyReadError(
	w http.ResponseWriter,
	binding tokenBinding,
	err error,
) {
	// net/http cancels the request context after each connection read error, also after an expired read
	// deadline. The context does not prove that the client left, and a return without a status sends 200.
	w.Header().Set(headerConnection, connectionClose)
	if binding.ctx != nil && binding.ctx.Err() != nil {
		b.writeGenAIError(w, http.StatusUnauthorized, errCodeUnauthenticated, msgBridgeTokenRevoked)
		return
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		b.writeGenAIError(
			w,
			http.StatusRequestEntityTooLarge,
			errCodeInvalidArgument,
			"Request body exceeds the 128 MiB limit.",
		)
		return
	}
	if isReadTimeoutError(err) {
		b.writeGenAIError(
			w,
			http.StatusRequestTimeout,
			errCodeDeadlineExceeded,
			"Timed out reading request body.",
		)
		return
	}
	b.writeGenAIError(w, http.StatusBadRequest, errCodeInvalidArgument, "Failed to read request body.")
}

func isReadTimeoutError(err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return true
	}
	return false
}
