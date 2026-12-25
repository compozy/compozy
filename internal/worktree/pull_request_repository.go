package worktree

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Repository facts come from local Git and seldom change, but every session list, facet read and
// worktree list needs them. All readers of one root share one Git process per window.
const (
	repoFactTTL           = time.Minute
	repoLookupTimeout     = 10 * time.Second
	repoLookupConcurrency = 4
)

// PullRequestOption configures a PullRequestService.
type PullRequestOption func(*PullRequestService)

// WithDisplayWait bounds how long a display read waits for a repository fact that no read has seen
// yet. The changed callback then reports the workspace when the fact arrives. Zero waits for Git.
func WithDisplayWait(wait time.Duration) PullRequestOption {
	return func(s *PullRequestService) { s.displayWait = wait }
}

// repoLookup names one local Git question: the origin of a root, or its default branch.
type repoLookup struct {
	root          string
	defaultBranch bool
}

// repoFact is an answer about the repository. Its error is an answer too, such as a missing origin.
type repoFact struct {
	value string
	// originKey is the repository key with the SSH host alias of the origin. The value has the forge instead.
	originKey string
	err       error
	until     time.Time
}

// repoFlight is one running lookup. It belongs to the service, so a reader that leaves cannot stop
// it for the others.
type repoFlight struct {
	started time.Time
	done    chan struct{}
	fact    repoFact
	// outdated holds the workspaces whose display read left with an old fact or without one.
	outdated map[string]struct{}
}

// PrepareDisplay starts the lookups that the display reads of these roots need, so that the reads
// do not wait for one root after the other.
func (s *PullRequestService) PrepareDisplay(roots map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, root := range roots {
		for _, defaultBranch := range []bool{false, true} {
			lookup := repoLookup{root: root, defaultBranch: defaultBranch}
			if known, ok := s.repoFacts[lookup]; !ok || !now.Before(known.until) {
				s.startRepoLookupLocked(lookup)
			}
		}
	}
}

// currentRepoFact answers only with a current fact and waits for Git when it has none.
func (s *PullRequestService) currentRepoFact(ctx context.Context, lookup repoLookup) repoFact {
	s.mu.Lock()
	known, ok := s.repoFacts[lookup]
	if ok && s.now().Before(known.until) {
		s.mu.Unlock()
		return known
	}
	flight := s.startRepoLookupLocked(lookup)
	s.mu.Unlock()
	select {
	case <-flight.done:
		return flight.fact
	case <-ctx.Done():
		return repoFact{err: fmt.Errorf("%w: %w", ErrOriginLookupFailed, ctx.Err())}
	}
}

// displayRepoFact answers with the last known fact and refreshes an old one in the background. It
// waits for Git only when nothing is known.
func (s *PullRequestService) displayRepoFact(ctx context.Context, workspaceID string, lookup repoLookup) repoFact {
	s.mu.Lock()
	known, ok := s.repoFacts[lookup]
	if ok && s.now().Before(known.until) {
		s.mu.Unlock()
		return known
	}
	flight := s.startRepoLookupLocked(lookup)
	if ok {
		flight.outdated[workspaceID] = struct{}{}
		s.mu.Unlock()
		return known
	}
	s.mu.Unlock()
	var patience <-chan time.Time
	if s.displayWait > 0 {
		timer := time.NewTimer(time.Until(flight.started.Add(s.displayWait)))
		defer timer.Stop()
		patience = timer.C
	}
	select {
	case <-flight.done:
		return flight.fact
	case <-ctx.Done():
		return repoFact{err: fmt.Errorf("%w: %w", ErrOriginLookupFailed, ctx.Err())}
	case <-patience:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-flight.done:
		return flight.fact
	default:
		flight.outdated[workspaceID] = struct{}{}
		return repoFact{err: fmt.Errorf("%w: git did not answer in %s", ErrOriginLookupFailed, s.displayWait)}
	}
}

// startRepoLookupLocked joins the running lookup or starts one. The caller holds s.mu.
func (s *PullRequestService) startRepoLookupLocked(lookup repoLookup) *repoFlight {
	if flight, ok := s.repoFlights[lookup]; ok {
		return flight
	}
	flight := &repoFlight{started: time.Now(), done: make(chan struct{}), outdated: make(map[string]struct{})}
	if s.closed {
		flight.fact = repoFact{err: fmt.Errorf("%w: %w", ErrOriginLookupFailed, context.Canceled)}
		close(flight.done)
		return flight
	}
	s.repoFlights[lookup] = flight
	s.wg.Go(func() { s.runRepoLookup(lookup, flight) })
	return flight
}

func (s *PullRequestService) runRepoLookup(lookup repoLookup, flight *repoFlight) {
	fact, answered := repoFact{err: ErrOriginLookupFailed}, false
	defer func() { s.finishRepoLookup(lookup, flight, fact, answered) }()
	select {
	case s.repoSlots <- struct{}{}:
		defer func() { <-s.repoSlots }()
	case <-s.ctx.Done():
		fact.err = fmt.Errorf("%w: %w", ErrOriginLookupFailed, s.ctx.Err())
		return
	}
	fact, answered = s.readRepoFact(lookup)
}

// readRepoFact asks Git and reports whether it answered. A stopped or failed Git process says
// nothing about the repository, so its error is never a fact.
func (s *PullRequestService) readRepoFact(lookup repoLookup) (repoFact, bool) {
	ctx, cancel := context.WithTimeout(s.ctx, repoLookupTimeout)
	defer cancel()
	value, err := s.askRepo(ctx, lookup)
	if err != nil {
		_, exited := errors.AsType[*exec.ExitError](err)
		if !exited || ctx.Err() != nil || errors.Is(err, context.Canceled) ||
			errors.Is(err, context.DeadlineExceeded) {
			return repoFact{err: fmt.Errorf("%w: %w", ErrOriginLookupFailed, err)}, false
		}
	}
	// Missing and local origins are facts too. Otherwise every list read starts Git again for a
	// workspace that cannot have a hosted pull request.
	fact := repoFact{until: s.now().Add(repoFactTTL)}
	switch {
	case lookup.defaultBranch:
		// Without a local remote HEAD the value is empty, and the conventional names apply.
		fact.value = value
	case err != nil:
		fact.err = err
	default:
		fact.originKey, fact.err = NormalizeRepoKey(value)
		if fact.err == nil {
			remote, ended := s.hosts.resolve(ctx, value)
			if !ended {
				// An alias can still be in the key.
				return repoFact{err: fmt.Errorf("%w: SSH host lookup did not end", ErrOriginLookupFailed)}, false
			}
			fact.value, fact.err = NormalizeRepoKey(remote)
		}
	}
	return fact, true
}

// askRepo reads local metadata only. It does not contact a remote.
func (s *PullRequestService) askRepo(ctx context.Context, lookup repoLookup) (string, error) {
	read := ReadGitWith(s.runner, lookup.root)
	if lookup.defaultBranch {
		remote, _, err := RemoteDefaultBranch(ctx, read)
		return remote.Branch, err
	}
	out, err := read(ctx, "remote", "get-url", originRemote)
	return strings.TrimSpace(string(out)), err
}

// finishRepoLookup stores an answer, releases the readers, and reports the workspaces that show an
// older one. A failed lookup keeps the last fact, so the next read tries again.
func (s *PullRequestService) finishRepoLookup(lookup repoLookup, flight *repoFlight, fact repoFact, answered bool) {
	s.mu.Lock()
	delete(s.repoFlights, lookup)
	var changed []string
	if answered {
		known, ok := s.repoFacts[lookup]
		s.repoFacts[lookup] = fact
		if !ok || known.value != fact.value || (known.err == nil) != (fact.err == nil) {
			changed = slices.Sorted(maps.Keys(flight.outdated))
		}
	}
	flight.fact = fact
	close(flight.done)
	s.mu.Unlock()
	if s.changed == nil {
		return
	}
	for _, workspaceID := range changed {
		s.changed(workspaceID)
	}
}
