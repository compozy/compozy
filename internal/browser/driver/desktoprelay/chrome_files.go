package desktoprelay

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"
)

const (
	CapabilityChromeFiles = "chrome_files"
	// CapabilityDiaFiles says that the app knows the source of a request. An older app would answer a request for
	// Dia with the files of Chrome.
	CapabilityDiaFiles  = "dia_files"
	ChromeFilesRequest  = "chrome_files_req"
	ChromeFilesResponse = "chrome_files_res"

	chromeFilesTimeout = 20 * time.Second
)

// Operations of a ChromeFiles request.
const (
	ChromeFilesProfiles = "profiles"
	ChromeFilesVersion  = "version"
	ChromeFilesCopy     = "copy"
)

// Failures that the desktop app reports. Each other text is an unknown failure.
const (
	ChromeFilesDenied  = "denied"
	ChromeFilesMissing = "missing"
	ChromeFilesEmpty   = "empty"
	ChromeFilesUnknown = "unknown_format"
	ChromeFilesChanged = "changed"
)

// ChromeFilesDia is the source of a request for Dia. A request without a source means Chrome.
const ChromeFilesDia = "dia"

// ErrChromeFilesUnavailable means that no connected desktop app can read the folder of the browser.
var ErrChromeFilesUnavailable = errors.New("no connected desktop app can read the browser folder")

// ErrChromeFilesOutdated means that a desktop app is connected, but its version cannot read this folder.
var ErrChromeFilesOutdated = fmt.Errorf("%w: the app needs an update", ErrChromeFilesUnavailable)

// ChromeFiles is a request to read the folder of Chrome or Dia, or its answer. A request has only the source, the
// operation and the profile. It never has a path, because the app reads only the standard folders. The cookies in
// the files stay encrypted.
type ChromeFiles struct {
	Source    string            `json:"source,omitempty"`
	Operation string            `json:"operation,omitempty"`
	Profile   string            `json:"profile,omitempty"`
	Failure   string            `json:"failure,omitempty"`
	Version   string            `json:"version,omitempty"`
	Folders   []string          `json:"folders,omitempty"`
	Files     map[string][]byte `json:"files,omitempty"`
}

// ChromeFiles sends the request to one connected desktop app and waits for its answer.
func (h *Hub) ChromeFiles(ctx context.Context, source, operation, profile string) (*ChromeFiles, error) {
	capability := CapabilityChromeFiles
	if source == ChromeFilesDia {
		capability = CapabilityDiaFiles
	}
	h.mu.Lock()
	var relay *Relay
	for _, r := range h.profiles {
		if r.supports(capability) {
			relay = r
			break
		}
	}
	connected := len(h.profiles) > 0
	h.mu.Unlock()
	if relay == nil {
		if connected {
			return nil, ErrChromeFilesOutdated
		}
		return nil, ErrChromeFilesUnavailable
	}
	return relay.chromeFiles(ctx, &ChromeFiles{Source: source, Operation: operation, Profile: profile})
}

func (r *Relay) chromeFiles(ctx context.Context, request *ChromeFiles) (*ChromeFiles, error) {
	ctx, cancel := context.WithTimeout(ctx, chromeFilesTimeout)
	defer cancel()
	id, answer := rand.Text(), make(chan *ChromeFiles, 1)
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, ErrChromeFilesUnavailable
	}
	if r.chromeReads == nil {
		r.chromeReads = make(map[string]chan<- *ChromeFiles)
	}
	r.chromeReads[id] = answer
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.chromeReads, id)
		r.mu.Unlock()
	}()
	if err := r.send(ctx, &Envelope{Type: ChromeFilesRequest, RequestID: id, ChromeFiles: request}); err != nil {
		return nil, errors.Join(ErrChromeFilesUnavailable, err)
	}
	select {
	case files := <-answer:
		return files, nil
	case <-r.done:
		return nil, ErrChromeFilesUnavailable
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// receiveChromeFiles ignores an answer that nobody waits for, because the app can answer after the timeout.
func (r *Relay) receiveChromeFiles(e *Envelope) error {
	if e.ChromeFiles == nil {
		return denied()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if answer := r.chromeReads[e.RequestID]; answer != nil {
		delete(r.chromeReads, e.RequestID)
		answer <- e.ChromeFiles
	}
	return nil
}
