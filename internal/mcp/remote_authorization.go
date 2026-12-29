package mcp

import (
	"net/http"
	"sync/atomic"

	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
)

type remoteAuthorization struct {
	epoch   mcpauth.CredentialEpoch
	current atomic.Pointer[remoteHeader]
}

type remoteHeader struct {
	header   string
	revision uint64
}

func (a *remoteAuthorization) update(header string, revision uint64) {
	next := &remoteHeader{header, revision}
	for {
		previous := a.current.Load()
		if previous != nil && previous.revision >= revision {
			return
		}
		if a.current.CompareAndSwap(previous, next) {
			return
		}
	}
}

func (a *remoteAuthorization) read(method string) (string, error) {
	// A retired session may still send its DELETE, always with its own grant.
	if method != http.MethodDelete {
		unlock, current := a.epoch.LockCurrent()
		if !current {
			return "", mcpauth.ErrTokenMutationStale
		}
		defer unlock()
	}
	return a.current.Load().header, nil
}

func (p *RemoteSessionPool) closeTarget(target string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, slot := range p.slots {
		if key.target == target {
			p.removeLocked(slot)
		}
	}
}
