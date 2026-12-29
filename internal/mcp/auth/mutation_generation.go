package auth

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// WithMutationGeneration shares token mutation ordering across Service instances.
func WithMutationGeneration(generation *MutationGeneration) ServiceOption {
	return func(service *Service) {
		service.generation = generation
	}
}

// MutationGeneration coordinates durable token mutations across Service instances.
type MutationGeneration struct {
	beforeReplacement, afterReplacement func(Target)
	notifyGrantRejection                func(GrantRejection)
	revision                            atomic.Uint64
	mu                                  sync.Mutex
	targets                             map[string]*targetMutationGeneration
}

type targetMutationGeneration struct {
	grant    uint64
	mu       sync.Mutex
	value    uint64
	revision uint64
	// credentialRevision changes only with credential state; failure records bump revision alone.
	credentialRevision uint64
	refreshGate        chan struct{}
	refreshGeneration  uint64
	refreshAttempts    int
	// refreshRejections counts consecutive limit-eligible rejections; see ambiguousRejectionAttempts.
	refreshRejections int
	// refreshUnreachable counts consecutive renewals without a usable answer from a server.
	refreshUnreachable       int
	refreshRetryAt           time.Time
	refreshCanUseAccessToken bool
	remoteRejected           bool
	// refreshLogged is the failure of the last warning, so an outage does not log each retry.
	refreshLogged RefreshFailure
	// refreshFailure is the latest failed renewal of the current grant; a new grant or logout clears it.
	refreshFailure *RefreshFailure
}

// NewMutationGeneration constructs a process-wide token mutation coordinator.
func NewMutationGeneration() *MutationGeneration {
	return &MutationGeneration{targets: make(map[string]*targetMutationGeneration)}
}

// Snapshot returns the current generation for one normalized target.
func (g *MutationGeneration) Snapshot(target Target) (uint64, error) {
	generation, err := g.forTarget(target)
	if err != nil {
		return 0, err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	return generation.value, nil
}

// Revision changes on every committed credential mutation without superseding open logins.
func (g *MutationGeneration) Revision(target Target) (uint64, error) {
	generation, err := g.forTarget(target)
	if err != nil {
		return 0, err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	return generation.revision, nil
}

// CredentialRevision changes only when credential state changes, never for a recorded refresh failure.
// RejectIfCurrent compares against it, so a retry failure cannot hide a resource's 401.
func (g *MutationGeneration) CredentialRevision(target Target) (uint64, error) {
	generation, err := g.forTarget(target)
	if err != nil {
		return 0, err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	return generation.credentialRevision, nil
}

// ReadAtRevision retries a credential observation if the target changes during the read and returns
// the credential revision it observed.
func (g *MutationGeneration) ReadAtRevision[T any](
	ctx context.Context,
	target Target,
	read func() (T, error),
) (T, uint64, error) {
	if g == nil {
		value, err := read()
		return value, 0, err
	}
	var zero T
	for {
		if err := ctx.Err(); err != nil {
			return zero, 0, err
		}
		before, err := g.Revision(target)
		if err != nil {
			return zero, 0, err
		}
		credential, err := g.CredentialRevision(target)
		if err != nil {
			return zero, 0, err
		}
		value, readErr := read()
		if errors.Is(readErr, context.Canceled) || errors.Is(readErr, context.DeadlineExceeded) {
			return zero, 0, readErr
		}
		after, err := g.Revision(target)
		if err != nil {
			return zero, 0, err
		}
		if before == after {
			return value, credential, readErr
		}
	}
}

// RejectIfCurrent records a 401 for the credential observed at a CredentialRevision without affecting
// a replacement login.
func (g *MutationGeneration) RejectIfCurrent(target Target, revision uint64) error {
	generation, err := g.forTarget(target)
	if err != nil {
		return err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	if generation.credentialRevision == revision && !generation.remoteRejected {
		generation.remoteRejected = true
		generation.revision++
		generation.credentialRevision++
		g.revision.Add(1)
	}
	return nil
}

// recordRefreshFailure publishes a failed renewal unless a login or logout replaced the grant meanwhile.
func (g *MutationGeneration) recordRefreshFailure(target Target, expected uint64, failure *RefreshFailure) error {
	generation, err := g.forTarget(target)
	if err != nil {
		return err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	if generation.value == expected {
		generation.refreshFailure = failure.clone()
		generation.revision++
		g.revision.Add(1)
	}
	return nil
}

func (g *MutationGeneration) lastRefreshFailure(target Target) (*RefreshFailure, error) {
	generation, err := g.forTarget(target)
	if err != nil {
		return nil, err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	return generation.refreshFailure.clone(), nil
}

func (g *MutationGeneration) remotelyRejected(target Target) (bool, error) {
	generation, err := g.forTarget(target)
	if err != nil {
		return false, err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	return generation.remoteRejected, nil
}

// Advance supersedes every mutation that started in an earlier generation.
func (g *MutationGeneration) Advance(target Target) (uint64, error) {
	generation, err := g.forTarget(target)
	if err != nil {
		return 0, err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	generation.value++
	generation.revision++
	generation.credentialRevision++
	g.revision.Add(1)
	return generation.value, nil
}

func (g *MutationGeneration) commitIfCurrent(
	target Target,
	expected uint64,
	replacesAccess bool,
	failure *RefreshFailure,
	commit func() error,
) (bool, error) {
	generation, err := g.forTarget(target)
	if err != nil {
		return false, err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	if generation.value != expected {
		return false, nil
	}
	if failure != nil {
		g.beforeGrantChange(target)
	}
	if err := commit(); err != nil {
		return false, err
	}
	if failure != nil {
		g.grantChanged(target, generation)
	}
	if replacesAccess {
		// Replacing access material settles the renewal: success clears the failure, rejection records it.
		generation.remoteRejected = false
		generation.refreshFailure = failure.clone()
	}
	generation.revision++
	generation.credentialRevision++
	g.revision.Add(1)
	return true, nil
}

// CommitAndAdvanceIfCurrent commits one replacement token and atomically
// supersedes every mutation that observed the replaced generation.
func (g *MutationGeneration) CommitAndAdvanceIfCurrent(
	target Target,
	expected uint64,
	commit func() error,
) (bool, error) {
	epoch, err := g.replaceGrant(target, expected, commit)
	return epoch.target != nil, err
}

// Capture the new grant under the commit lock. A later login can replace it before the caller resumes.
func (g *MutationGeneration) replaceGrant(
	target Target,
	expected uint64,
	commit func() error,
) (CredentialEpoch, error) {
	generation, err := g.forTarget(target)
	if err != nil {
		return CredentialEpoch{}, err
	}
	generation.mu.Lock()
	defer generation.mu.Unlock()
	if generation.value != expected {
		return CredentialEpoch{}, nil
	}
	g.beforeGrantChange(target)
	if err := commit(); err != nil {
		return CredentialEpoch{}, err
	}
	generation.remoteRejected = false
	generation.refreshFailure = nil
	generation.value++
	generation.revision++
	generation.credentialRevision++
	g.revision.Add(1)
	g.grantChanged(target, generation)
	return CredentialEpoch{target: generation, generation: generation.grant}, nil
}

func (g *MutationGeneration) forTarget(target Target) (*targetMutationGeneration, error) {
	key, err := target.Key()
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, ErrMutationGenerationUnavailable
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.targets == nil {
		g.targets = make(map[string]*targetMutationGeneration)
	}
	if generation := g.targets[key]; generation != nil {
		return generation, nil
	}
	generation := &targetMutationGeneration{refreshGate: make(chan struct{}, 1)}
	g.targets[key] = generation
	return generation, nil
}

// GlobalRevision changes on any committed credential mutation across normalized targets.
func (g *MutationGeneration) GlobalRevision() uint64 {
	if g == nil {
		return 0
	}
	return g.revision.Load()
}
