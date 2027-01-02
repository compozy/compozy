package core

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/worktree"
)

// sessionCreateReplayTTL is how long a repeated create request gets the first session.
const sessionCreateReplayTTL = 10 * time.Minute

func sessionCreateTTL(forwarded bool) time.Duration {
	if forwarded {
		// Allow a lost reply and one last full send after the caller's retry window.
		return sessionCreateReplayTTL + 2*worktree.MoveProjectTimeout
	}
	return sessionCreateReplayTTL
}

// Only the owner of a forwarded create key can finish a worktree after a disconnect.
func claimedWorktreeContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), worktree.MoveProjectTimeout)
}

var errSessionCreateKeyReused = errors.New("api: idempotency key belongs to another create request")

type sessionCreateKey struct {
	nativeSender string
	deviceID     remoteproto.DeviceID
	profileID    string
	id           string
}

// sessionCreateReplay is one keyed create request. Its result is final when done closes.
type sessionCreateReplay struct {
	request         contract.CreateSessionRequest
	done            chan struct{}
	sessionID       string
	folderID        string
	expiresAt       time.Time
	heldByPlacement bool
}

// sessionCreateReplays lets a client that lost the answer of a create request send the request
// again without a second session. The zero value is ready.
type sessionCreateReplays struct {
	mu      sync.Mutex
	entries map[sessionCreateKey]*sessionCreateReplay
}

// claim returns the entry of the key. The first request owns the entry and must settle it. A repeat
// waits for the owner, and takes its place when the owner created nothing.
func (r *sessionCreateReplays) claim(
	ctx context.Context,
	key sessionCreateKey,
	request contract.CreateSessionRequest,
	now time.Time,
) (*sessionCreateReplay, bool, error) {
	for {
		entry, owner, err := r.reserve(ctx, key, request, now)
		if err != nil || owner {
			return entry, owner, err
		}
		if !reflect.DeepEqual(entry.request, request) {
			return nil, false, errSessionCreateKeyReused
		}
		select {
		case <-entry.done:
		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
		if entry.sessionID != "" {
			return entry, false, nil
		}
	}
}

func (r *sessionCreateReplays) reserve(
	ctx context.Context,
	key sessionCreateKey,
	request contract.CreateSessionRequest,
	now time.Time,
) (*sessionCreateReplay, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// A delayed retry can outlive the original result while it waits for this lock.
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	maps.DeleteFunc(r.entries, func(_ sessionCreateKey, entry *sessionCreateReplay) bool {
		return entry.sessionID != "" && !entry.heldByPlacement && !now.Before(entry.expiresAt)
	})
	if entry, found := r.entries[key]; found {
		return entry, false, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if r.entries == nil {
		r.entries = make(map[sessionCreateKey]*sessionCreateReplay)
	}
	entry := &sessionCreateReplay{request: request, done: make(chan struct{})}
	r.entries[key] = entry
	return entry, true, nil
}

// settle publishes the session of the owner. Without a session the key is free again.
func (r *sessionCreateReplays) settle(
	key sessionCreateKey,
	info *session.Info,
	folderID string,
	now time.Time,
	ttl time.Duration,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.entries[key]
	if info == nil {
		delete(r.entries, key)
	} else {
		entry.sessionID, entry.folderID, entry.expiresAt = info.ID, folderID, now.Add(ttl)
	}
	close(entry.done)
}

// forget frees the key of a session that is gone.
func (r *sessionCreateReplays) forget(key sessionCreateKey, entry *sessionCreateReplay) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries[key] == entry {
		delete(r.entries, key)
	}
}

// claimSessionCreate answers a repeated create request with the session of the first one. A non-nil
// settle function gives the caller ownership of a new create. Call it with the result.
func (h *BaseHandlers) claimSessionCreate(
	c *gin.Context,
	profileID string,
	req contract.CreateSessionRequest,
	computerID remoteproto.ComputerID,
) (settle func(*session.Info, string), outcome placementOutcome) {
	forwarded := req.Placed != nil || req.ReservationID != ""
	req.ReservationID, req.Placed = "", nil
	id := strings.TrimSpace(req.IdempotencyKey)
	if id == "" {
		return func(*session.Info, string) {}, placementUnbound
	}
	ctx := c.Request.Context()
	key := sessionCreateKey{profileID: profileID, id: id}
	principal, linked := remotehost.PrincipalFromContext(ctx)
	if linked {
		key.deviceID = principal.DeviceID
	}
	ttl := sessionCreateTTL(forwarded && linked)
	info, folder, settle, err := h.claimCreateResult(ctx, key, req, ttl, forwarded)
	if errors.Is(err, errSessionCreateKeyReused) {
		c.AbortWithStatusJSON(http.StatusConflict, contract.ErrorPayload{
			Code:  deriveCodeIdempotencyConflict,
			Error: "This idempotency key was already used for a different create request.",
		})
		return nil, placementUnbound
	}
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return nil, placementUnconfirmed
	}
	if settle != nil {
		return settle, placementUnbound
	}
	h.respondCreatedSession(c, info, folder, computerID)
	return nil, placementAccepted
}

// claimCreateResult checks for a previous result before either transport consumes a reservation.
func (h *BaseHandlers) claimCreateResult(
	ctx context.Context, key sessionCreateKey, req contract.CreateSessionRequest, ttl time.Duration, refresh bool,
) (*session.Info, string, func(*session.Info, string), error) {
	for {
		entry, owner, err := h.sessionCreates.claim(ctx, key, req, h.nowUTC())
		if err != nil {
			return nil, "", nil, err
		}
		if owner {
			return nil, "", func(info *session.Info, folderID string) {
				h.sessionCreates.settle(key, info, folderID, h.nowUTC(), ttl)
			}, nil
		}
		info, err := h.Sessions.Status(ctx, entry.sessionID)
		if errors.Is(err, session.ErrSessionNotFound) {
			h.sessionCreates.forget(key, entry)
			continue
		}
		if err != nil {
			return nil, "", nil, err
		}
		if refresh {
			h.sessionCreates.mu.Lock()
			entry.expiresAt = h.nowUTC().Add(ttl)
			h.sessionCreates.mu.Unlock()
		}
		return info, entry.folderID, nil, nil
	}
}

func (h *BaseHandlers) respondCreatedSession(
	c *gin.Context,
	info *session.Info,
	folderID string,
	computerID remoteproto.ComputerID,
) {
	payload, err := h.sessionPayloadForCaller(c, info, false)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	payload.FolderID = folderID
	c.JSON(http.StatusCreated, contract.SessionResponse{Session: payload, ComputerID: computerID})
}
