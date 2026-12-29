package remotehost

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"golang.org/x/sync/singleflight"
)

type callerComputer struct {
	accountID string
	name      string
	kid       string
	key       remoteproto.JWK
	expires   time.Time
}

type callerDirectory struct {
	refresh singleflight.Group
	mu      sync.Mutex
	entries map[remoteproto.ComputerID]callerComputer
}

func (h *Host) callerComputer(
	ctx context.Context, accountID string, id remoteproto.ComputerID, kid string,
) (callerComputer, error) {
	directory := &h.callers.directory
	directory.mu.Lock()
	cached := directory.entries[id]
	directory.mu.Unlock()
	reads := 2
	if cached.accountID == accountID && h.opts.Now().Before(cached.expires) {
		if cached.kid == kid {
			return cached, nil
		}
		reads = 1
	}
	if h.opts.AccountComputer == nil {
		return callerComputer{}, ErrCallerUnavailable
	}
	// Share a refresh for one computer without blocking cache hits for other computers.
	for range reads {
		if err := ctx.Err(); err != nil {
			return callerComputer{}, err
		}
		_, err, _ := directory.refresh.Do(accountID+"\x00"+string(id), func() (any, error) {
			item, err := h.opts.AccountComputer(ctx, id)
			return nil, directory.update(accountID, id, item, err, h.opts.Now())
		})
		if err != nil {
			return callerComputer{}, err
		}
		directory.mu.Lock()
		entry := directory.entries[id]
		directory.mu.Unlock()
		if entry.accountID == accountID && entry.kid == kid && h.opts.Now().Before(entry.expires) {
			return entry, nil
		}
	}
	return callerComputer{}, ErrCallerInvalid
}

func (directory *callerDirectory) update(
	accountID string, id remoteproto.ComputerID, item remoteproto.AccountComputer, err error, now time.Time,
) error {
	directory.mu.Lock()
	defer directory.mu.Unlock()
	if errors.Is(err, ErrMissing) {
		delete(directory.entries, id)
		return ErrCallerInvalid
	}
	if err != nil {
		return ErrCallerUnavailable
	}
	delete(directory.entries, id)
	if item.ID != id || item.AccountID != accountID {
		return ErrCallerInvalid
	}
	if item.SigningJWK == nil && item.SigningKID == "" {
		return ErrCallerUnavailable
	}
	if item.SigningJWK == nil || item.SigningKID == "" {
		return ErrCallerInvalid
	}
	key := *item.SigningJWK
	kid, err := key.Thumbprint()
	if err != nil || key.Crv != "Ed25519" || kid != item.SigningKID || (key.Kid != "" && key.Kid != kid) {
		return ErrCallerInvalid
	}
	if directory.entries == nil {
		directory.entries = make(map[remoteproto.ComputerID]callerComputer)
	}
	maps.DeleteFunc(directory.entries, func(_ remoteproto.ComputerID, c callerComputer) bool {
		return c.accountID != accountID || !now.Before(c.expires)
	})
	entry := callerComputer{accountID: accountID, name: item.Name, kid: kid, key: key, expires: now.Add(time.Hour)}
	directory.entries[id] = entry
	return nil
}
