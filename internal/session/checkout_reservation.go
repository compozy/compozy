package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/compozy/compozy/internal/fileutil"
)

// CheckoutReservationRegistry coordinates checkout ownership across the daemon.
type CheckoutReservationRegistry interface {
	ReserveExclusive(ctx context.Context, canonicalScope string) (release func(), err error)
	EnterShared(ctx context.Context, canonicalScope string) (release func(), err error)
}

type checkoutReservation struct {
	root      string
	exclusive bool
}

type checkoutReservations struct {
	mu      sync.Mutex
	holders map[*checkoutReservation]struct{}
	changed chan struct{}
}

// NewCheckoutReservationRegistry creates one registry for sessions, worktrees and recovery.
func NewCheckoutReservationRegistry() CheckoutReservationRegistry {
	return &checkoutReservations{
		holders: make(map[*checkoutReservation]struct{}),
		changed: make(chan struct{}),
	}
}

func (r *checkoutReservations) ReserveExclusive(ctx context.Context, root string) (func(), error) {
	return r.acquire(ctx, root, true)
}

func (r *checkoutReservations) EnterShared(ctx context.Context, root string) (func(), error) {
	return r.acquire(ctx, root, false)
}

func (r *checkoutReservations) acquire(ctx context.Context, root string, exclusive bool) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		canonical, err := checkoutPath(root)
		if err != nil {
			return nil, err
		}
		request := &checkoutReservation{root: canonical, exclusive: exclusive}
		r.mu.Lock()
		if !r.conflicts(request) {
			if err := ctx.Err(); err != nil {
				r.mu.Unlock()
				return nil, err
			}
			r.holders[request] = struct{}{}
			r.mu.Unlock()
			return sync.OnceFunc(func() { r.release(request) }), nil
		}
		changed := r.changed
		r.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
	}
}

func (r *checkoutReservations) conflicts(request *checkoutReservation) bool {
	for held := range r.holders {
		if (request.exclusive || held.exclusive) && CheckoutPathsOverlap(request.root, held.root) {
			return true
		}
	}
	return false
}

func (r *checkoutReservations) release(request *checkoutReservation) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.holders, request)
	close(r.changed)
	r.changed = make(chan struct{})
}

// CheckoutPathsOverlap treats ambiguous containment as a conflict between canonical paths.
func CheckoutPathsOverlap(a, b string) bool {
	contains, err := fileutil.PathWithinRoot(a, b)
	if err != nil || contains {
		return true
	}
	contained, err := fileutil.PathWithinRoot(b, a)
	return err != nil || contained
}

// Missing checkouts still participate in unbind, removal and recovery.
func checkoutPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("session: checkout requires an absolute path")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileutil.CanonicalPathWithExistingPrefix(path)
	}
	return resolved, err
}
