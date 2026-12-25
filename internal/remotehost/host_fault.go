package remotehost

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"
	"time"
)

const (
	startPortInUse          = "remote_port_in_use"
	startAddressUnavailable = "remote_address_unavailable"
	startKeysMissing        = "remote_keys_missing"
	startKeyStore           = "remote_key_store_unavailable"
	startFailed             = "remote_start_failed"

	startRetryBase = 5 * time.Second
	startRetryMax  = time.Minute
	// keyStoreRetry is longer because each read of a locked keychain can open an unlock dialog.
	keyStoreRetry = 5 * time.Minute

	// windowsAddressInUse is WSAEADDRINUSE. The syscall package does not map it to EADDRINUSE.
	windowsAddressInUse = syscall.Errno(10048)
)

// RemoteDiagnosis names the reason that stops an enabled part of remote access.
type RemoteDiagnosis struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// startFailure explains a local reason that keeps remote access from starting. It returns nil for other errors.
func startFailure(err error) *Failure {
	if errors.Is(err, errHostKeysMissing) {
		return &Failure{
			http.StatusConflict, startKeysMissing,
			"The remote access keys of this computer are missing. Link this computer again.", nil,
		}
	}
	if errors.Is(err, errHostKeyStore) {
		return &Failure{
			http.StatusConflict, startKeyStore,
			"The credential store of this computer is locked or not available. Unlock it to start remote access.", nil,
		}
	}
	listen, ok := errors.AsType[*net.OpError](err)
	if !ok || listen.Op != "listen" {
		return nil
	}
	var details map[string]string
	if listen.Addr != nil {
		details = map[string]string{"address": listen.Addr.String()}
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok &&
		(errno == syscall.EADDRINUSE || errno == windowsAddressInUse) {
		return &Failure{
			http.StatusConflict, startPortInUse,
			"Another program uses the port of remote access. Stop that program or change the port in config.toml.",
			details,
		}
	}
	return &Failure{
		http.StatusConflict, startAddressUnavailable,
		"An address of remote access is not available. Check the network or change the address in config.toml.",
		details,
	}
}

func startDiagnosis(err error) RemoteDiagnosis {
	if failure := startFailure(err); failure != nil {
		return RemoteDiagnosis{Code: failure.Code, Message: failure.Message}
	}
	return RemoteDiagnosis{
		Code:    startFailed,
		Message: "Remote access could not start. The daemon tries again automatically.",
	}
}

// explainStart adds the local reason to a start error, so a client can show it.
func explainStart(err error) error {
	if failure := startFailure(err); failure != nil {
		return fmt.Errorf("%w: %w", failure, err)
	}
	return err
}

// faultLocked keeps remote access on without listeners after a start error. The daemon continues, and recoverLoop
// starts remote access again.
func (h *Host) faultLocked(ctx context.Context, err error) {
	fault := startDiagnosis(err)
	if h.fault == nil || *h.fault != fault {
		h.opts.Logger.WarnContext(ctx, "Remote access did not start", "code", fault.Code, "error", err)
	}
	h.fault = &fault
	if err := h.clearIngress(ctx); err != nil {
		h.opts.Logger.WarnContext(ctx, "Could not clear the advertised webhook endpoint", "error", err)
	}
}

// recoverLoop starts remote access again after a start error at boot. It ends when remote access runs or is off,
// because each later change of the settings reports its own error.
func (h *Host) recoverLoop() {
	delay := startRetryBase
	for {
		h.mu.Lock()
		fault, identity := h.fault, h.identity
		h.mu.Unlock()
		if fault == nil {
			return
		}
		wait := delay
		if fault.Code == startKeyStore {
			wait = keyStoreRetry
		}
		timer := h.opts.Clock.NewTimer(wait)
		select {
		case <-h.ctx.Done():
			timer.Stop()
			return
		case <-timer.Chan():
		}
		delay = min(delay*2, startRetryMax)
		// A locked credential store can wait for a person, so the first read holds no lock.
		_, err := loadHostKeys(h.account, identity, h.opts.Now())
		h.recoverStart(err)
	}
}

func (h *Host) recoverStart(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// A change of the settings, a new link or an unlink can end the fault during the wait.
	if h.closed || h.fault == nil {
		return
	}
	code := h.fault.Code
	if err == nil {
		err = h.start(h.ctx, h.config, false)
	}
	if err != nil {
		if h.ctx.Err() == nil {
			h.faultLocked(h.ctx, err)
		}
		return
	}
	h.opts.Logger.InfoContext(h.ctx, "Remote access started after an error", "code", code)
}

// faultStatusLocked describes remote access that is on but does not run.
func (h *Host) faultStatusLocked(status Status) Status {
	status.Enabled = true
	status.Diagnosis = new(*h.fault)
	if h.config.CloudRoute.Enabled {
		status.CloudRoute = hostedStatus(hostedStateRetrying, *h.fault)
	}
	return status
}
