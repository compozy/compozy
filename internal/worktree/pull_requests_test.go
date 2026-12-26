package worktree

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Invariants: canonical display refresh admission, identity and failure retention.
// Owner: PullRequestService; this is its canonical suite (new subsystem).
func TestPullRequestService(t *testing.T) {
	t.Parallel()
	t.Run("Should keep fork discovery scoped to the workspace that has the upstream remote", func(t *testing.T) {
		t.Parallel()
		runner := gitRunnerFunc(func(_ context.Context, dir string, args ...string) ([]byte, []byte, error) {
			if dir == "/fork" && slices.Equal(args, []string{"remote", "get-url", "upstream"}) {
				return []byte("https://github.com/acme/repo.git\n"), nil, nil
			}
			if args[0] == "config" {
				if dir == "/fork" {
					return []byte("remote.upstream.url gh:acme/repo.git\n"), nil, nil
				}
				return nil, nil, nil
			}
			return []byte("https://github.com/alice/repo.git"), nil, nil
		})
		forge := pullRequestTestForge{status: func(_ context.Context, req ForgeStatusRequest) (*ForgeStatus, error) {
			want := []string{"https://github.com/alice/repo.git"}
			if req.WorkspaceID == "fork" && !req.OriginOnly {
				want = append(want, "https://github.com/acme/repo.git")
			}
			if !slices.Equal(req.RemoteURLs, want) {
				t.Errorf("%s remotes = %v", req.WorkspaceID, req.RemoteURLs)
			}
			return &ForgeStatus{}, nil
		}}
		service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), forge, runner, nil)
		t.Cleanup(service.Close)
		for _, ws := range []string{"fork", "independent"} {
			key, err := service.WorkspaceRepoKey(t.Context(), ws, "/"+ws)
			if err != nil {
				t.Fatal(err)
			}
			for _, originOnly := range []bool{false, true} {
				if _, err := service.Refresh(
					t.Context(),
					PullRequestKey{WorkspaceID: ws, RepoKey: key, Branch: "branch", OriginOnly: originOnly},
				); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
	t.Run("Should return empty cached and refreshing reads without storage", func(t *testing.T) {
		t.Parallel()
		service := NewPullRequestService(t.Context(), nil, nil, nil, nil)
		t.Cleanup(service.Close)
		for _, read := range []func(context.Context, []PullRequestKey) map[PullRequestKey]PullRequestEntry{
			service.Peek, service.Read,
		} {
			if entries := read(t.Context(), nil); entries == nil || len(entries) != 0 {
				t.Fatalf("empty read returned %v", entries)
			}
		}
	})
	// Invariant: passive display reads preserve the no-PR backoff owned by this service.
	t.Run("Should retain absence backoff across cached reads", func(t *testing.T) {
		t.Parallel()
		now := statusTestClock()
		provider := pullRequestTestForge{
			status: func(context.Context, ForgeStatusRequest) (*ForgeStatus, error) { return &ForgeStatus{}, nil },
		}
		service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), provider, nil, nil)
		t.Cleanup(service.Close)
		service.now = func() time.Time { return now }
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "topic"}
		for range 2 {
			if _, err := service.Refresh(t.Context(), key); err != nil {
				t.Fatal(err)
			}
		}
		entry := service.Peek(t.Context(), []PullRequestKey{key})[key]
		if service.stale(key, entry, now.Add(15*time.Minute)) {
			t.Fatal("cached read erased the 20 minute absence window")
		}
	})
	t.Run("Should leave the forge alone while a watcher's retry-after holds", func(t *testing.T) {
		t.Parallel()
		cache := newPullRequestMemoryStore()
		now := statusTestClock()
		retry := now.Add(time.Hour)
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "limited"}
		if err := cache.SavePullRequest(t.Context(), PullRequestEntry{
			Key: key, LookupState: "error", LookupCause: "rate_limited", RetryAfter: &retry,
		}); err != nil {
			t.Fatal(err)
		}
		var calls atomic.Int32
		provider := pullRequestTestForge{status: func(context.Context, ForgeStatusRequest) (*ForgeStatus, error) {
			calls.Add(1)
			return &ForgeStatus{Reviews: &ForgeReviews{UnresolvedThreads: 1}}, nil
		}}
		service := NewPullRequestService(t.Context(), cache, provider, nil, nil)
		t.Cleanup(service.Close)
		service.now = func() time.Time { return now }
		held, err := service.RefreshDue(t.Context(), key)
		if err != nil || held.LookupState != "error" || calls.Load() != 0 {
			t.Fatalf("held = %+v err = %v calls = %d", held, err, calls.Load())
		}
		service.now = func() time.Time { return retry.Add(time.Second) }
		due, err := service.RefreshDue(t.Context(), key)
		if err != nil || due.LookupState != "ok" || calls.Load() != 1 {
			t.Fatalf("due = %+v err = %v calls = %d", due, err, calls.Load())
		}
		if due.Facts == nil || due.Facts.Reviews == nil || due.Facts.Reviews.UnresolvedThreads != 1 {
			t.Fatalf("live entry lost review activity: %+v", due.Facts)
		}
	})
	t.Run("Should reuse a successful watcher read for the polling interval", func(t *testing.T) {
		t.Parallel()
		cache := newPullRequestMemoryStore()
		now := statusTestClock()
		var calls atomic.Int32
		state := "open"
		provider := pullRequestTestForge{status: func(context.Context, ForgeStatusRequest) (*ForgeStatus, error) {
			calls.Add(1)
			return &ForgeStatus{PRState: &state}, nil
		}}
		service := NewPullRequestService(t.Context(), cache, provider, nil, nil)
		t.Cleanup(service.Close)
		service.now = func() time.Time { return now }
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "shared"}
		for range 3 {
			entry, err := service.RefreshPolled(t.Context(), key, now)
			if err != nil || entry.LookupState != "ok" {
				t.Fatalf("cached read = %+v err = %v", entry, err)
			}
		}
		if calls.Load() != 1 {
			t.Fatalf("forge calls within one interval = %d, want 1", calls.Load())
		}
		since := now
		now = now.Add(pullRequestOpenTTL)
		if _, err := service.RefreshPolled(t.Context(), key, since); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 2 {
			t.Fatalf("forge calls after the interval = %d, want 2", calls.Load())
		}
	})
	t.Run("Should not reuse a read from before the watcher started", func(t *testing.T) {
		t.Parallel()
		now := statusTestClock()
		state, head := "open", "old-head"
		provider := pullRequestTestForge{status: func(context.Context, ForgeStatusRequest) (*ForgeStatus, error) {
			return &ForgeStatus{PRState: &state, HeadSHA: head}, nil
		}}
		service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), provider, nil, nil)
		t.Cleanup(service.Close)
		service.now = func() time.Time { return now }
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "pushed"}
		if _, err := service.Refresh(t.Context(), key); err != nil {
			t.Fatal(err)
		}
		head = "new-head"
		now = now.Add(time.Second)
		entry, err := service.RefreshPolled(t.Context(), key, now)
		if err != nil || entry.Facts == nil || entry.Facts.HeadSHA != "new-head" {
			t.Fatalf("read after the push = %+v err = %v, want the new head", entry, err)
		}
	})
	t.Run("Should bypass backoff when joining a queued automatic flight", func(t *testing.T) {
		t.Parallel()
		cache := newPullRequestMemoryStore()
		now := statusTestClock()
		retry := now.Add(time.Hour)
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "backoff"}
		if err := cache.SavePullRequest(t.Context(), PullRequestEntry{
			Key: key, LookupState: "error", LookupCause: "rate_limited", RetryAfter: &retry,
		}); err != nil {
			t.Fatal(err)
		}
		entered := make(chan struct{}, 4)
		release := make(chan struct{})
		var targetCalls atomic.Int32
		provider := pullRequestTestForge{
			status: func(ctx context.Context, request ForgeStatusRequest) (*ForgeStatus, error) {
				if request.Branch == key.Branch {
					targetCalls.Add(1)
					return &ForgeStatus{}, nil
				}
				entered <- struct{}{}
				select {
				case <-release:
					return &ForgeStatus{}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		}
		service := NewPullRequestService(t.Context(), cache, provider, nil, nil)
		t.Cleanup(service.Close)
		service.now = func() time.Time { return now }
		for _, branch := range []string{"busy-a", "busy-b", "busy-c", "busy-d"} {
			service.start(PullRequestKey{WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: branch}, true)
		}
		for range 4 {
			<-entered
		}
		automatic := service.start(key, false)
		explicit := service.start(key, true)
		close(release)
		<-explicit.done
		if explicit != automatic {
			t.Fatal("expected single flight")
		}
		if got := targetCalls.Load(); got != 1 {
			t.Fatalf(
				"explicit refresh made %d provider calls; want 1 despite automatic backoff (error=%v)",
				got,
				explicit.err,
			)
		}
	})

	// Invariant: a removed branch never spends quota on a queued automatic refresh.
	// Owner: PullRequestService admission; canonical service suite.
	t.Run("Should discard queued automatic refreshes on removal", func(t *testing.T) {
		t.Parallel()
		entered := make(chan struct{}, 4)
		release := make(chan struct{})
		var removedCalls atomic.Int32
		provider := pullRequestTestForge{
			status: func(ctx context.Context, request ForgeStatusRequest) (*ForgeStatus, error) {
				if request.Branch == "removed" {
					removedCalls.Add(1)
					return &ForgeStatus{}, nil
				}
				entered <- struct{}{}
				select {
				case <-release:
					return &ForgeStatus{}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		}
		service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), provider, nil, nil)
		t.Cleanup(service.Close)
		for i := range 4 {
			service.RequestRefresh(
				PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: fmt.Sprint(i)},
			)
		}
		for range 4 {
			<-entered
		}
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "removed"}
		service.RequestRefresh(key)
		service.ForgetAutomatic(key)
		close(release)
		service.Close()
		if removedCalls.Load() != 0 {
			t.Fatal("removed branch reached the forge")
		}
	})
	// Invariant: incomplete matches do not inherit confirmed absence backoff.
	// Owner: PullRequestService refresh; canonical service suite.
	t.Run("Should clear absence after an incomplete match", func(t *testing.T) {
		t.Parallel()
		incomplete := false
		provider := pullRequestTestForge{status: func(context.Context, ForgeStatusRequest) (*ForgeStatus, error) {
			if incomplete {
				return &ForgeStatus{Selection: pullRequestIncomplete}, nil
			}
			return &ForgeStatus{}, nil
		}}
		service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), provider, nil, nil)
		t.Cleanup(service.Close)
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "topic"}
		if _, err := service.Refresh(t.Context(), key); err != nil {
			t.Fatal(err)
		}
		incomplete = true
		entry, err := service.Refresh(t.Context(), key)
		if err != nil || entry.LookupState != pullRequestIncomplete || entry.Facts.PRState != nil {
			t.Fatalf("incomplete entry = %+v, %v", entry, err)
		}
		if !service.stale(key, entry, entry.Facts.FetchedAt.Add(time.Minute)) {
			t.Fatal("incomplete match inherited absence window")
		}
	})

	// Invariant: explicit requests take the next free slot, including promoted automatic flights.
	t.Run("Should prioritize explicit refreshes over automatic backlog", func(t *testing.T) {
		t.Parallel()
		for _, promote := range []bool{false, true} {
			t.Run(fmt.Sprintf("Should prioritize with promotion %t", promote), func(t *testing.T) {
				t.Parallel()
				entered := make(chan string, 32)
				release := make(chan struct{})
				provider := pullRequestTestForge{
					status: func(ctx context.Context, request ForgeStatusRequest) (*ForgeStatus, error) {
						entered <- request.Branch
						select {
						case <-release:
							return &ForgeStatus{}, nil
						case <-ctx.Done():
							return nil, ctx.Err()
						}
					},
				}
				service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), provider, nil, nil)
				t.Cleanup(service.Close)
				for i := range 20 {
					service.RequestRefresh(PullRequestKey{
						WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: fmt.Sprintf("auto-%d", i),
					})
				}
				for range 4 {
					<-entered
				}
				key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "explicit"}
				if promote {
					key.Branch = "auto-19"
				}
				flight := service.start(key, true)
				release <- struct{}{}
				if branch := <-entered; branch != key.Branch {
					t.Fatalf("next admitted branch=%q want %q", branch, key.Branch)
				}
				service.Close()
				<-flight.done
			})
		}
	})

	// Invariant: unavailable repository identities share the per-root freshness window.
	// Owner: PullRequestService; repository identity belongs to this canonical suite.
	t.Run("Should cache unavailable origins per root and recover after the identity window", func(t *testing.T) {
		t.Parallel()
		for _, remote := range []string{"missing", "local"} {
			t.Run("Should recover from "+remote+" origin", func(t *testing.T) {
				t.Parallel()
				runner, err := NewRealGitRunner(0)
				if err != nil {
					t.Fatal(err)
				}
				root := t.TempDir()
				git := func(dir string, args ...string) {
					t.Helper()
					if _, _, err := runner.Run(t.Context(), dir, args...); err != nil {
						t.Fatal(err)
					}
				}
				git(root, "init", "--initial-branch=main")
				if remote == "local" {
					git(root, "remote", "add", "origin", "/tmp/local-repository.git")
				}
				service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), nil, runner, nil)
				t.Cleanup(service.Close)
				now := statusTestClock()
				service.now = func() time.Time { return now }
				assertUnavailableOrigin := func() {
					t.Helper()
					key, err := service.RepoKey(t.Context(), root)
					if key != "" {
						t.Fatalf("unsupported origin key = %q", key)
					}
					if remote == "missing" {
						if _, ok := errors.AsType[*exec.ExitError](err); !ok {
							t.Fatalf("missing origin error = %v; want Git exit error", err)
						}
					} else if err == nil || err.Error() != "worktree: origin repository unavailable" {
						t.Fatalf("local origin error = %v; want unavailable repository", err)
					}
				}
				assertUnavailableOrigin()
				command := "add"
				if remote == "local" {
					command = "set-url"
				}
				git(root, "remote", command, "origin", "https://github.com/acme/recovered.git")
				assertUnavailableOrigin()
				other := t.TempDir()
				git(other, "init", "--initial-branch=main")
				git(other, "remote", "add", "origin", "https://github.com/acme/other.git")
				if key, err := service.RepoKey(t.Context(), other); err != nil || key != "github.com/acme/other" {
					t.Fatalf("other root identity = %q, %v", key, err)
				}
				now = now.Add(time.Minute)
				if key, err := service.RepoKey(t.Context(), root); err != nil || key != "github.com/acme/recovered" {
					t.Fatalf("recovered identity = %q, %v", key, err)
				}
			})
		}
	})
	t.Run("Should retry repository identity after interruption or an unavailable runner", func(t *testing.T) {
		t.Parallel()
		for _, failure := range []error{context.Canceled, context.DeadlineExceeded, ErrGitUnavailable} {
			t.Run("Should retry after "+failure.Error(), func(t *testing.T) {
				t.Parallel()
				runner := &scriptedGitRunner{err: fmt.Errorf("git interrupted: %w", failure)}
				service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), nil, runner, nil)
				t.Cleanup(service.Close)
				if _, err := service.RepoKey(t.Context(), "/workspace"); !errors.Is(err, failure) {
					t.Fatalf("interrupted read = %v", err)
				}
				runner.err = nil
				runner.stdout = []byte("https://github.com/acme/repo.git")
				if key, err := service.RepoKey(t.Context(), "/workspace"); err != nil || key != "github.com/acme/repo" {
					t.Fatalf("retry identity = %q, %v", key, err)
				}
			})
		}
	})

	// Invariant: SQL names and display filtering share origin HEAD and its TTL.
	// Owner: PullRequestService; canonical service suite, exercised with real Git.
	t.Run("Should share cached default branch names with display filtering", func(t *testing.T) {
		t.Parallel()
		runner, err := NewRealGitRunner(0)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		if _, _, err := runner.Run(t.Context(), root, "init", "--initial-branch=main"); err != nil {
			t.Fatal(err)
		}
		service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), nil, runner, nil)
		t.Cleanup(service.Close)
		now := statusTestClock()
		service.now = func() time.Time { return now }
		names := service.DefaultBranchNames(t.Context(), root)
		if len(names) != 2 || names[0] != "main" || names[1] != "master" {
			t.Fatalf("fallback: %v", names)
		}
		if _, _, err := runner.Run(
			t.Context(),
			root,
			"symbolic-ref",
			"refs/remotes/origin/HEAD",
			"refs/remotes/origin/trunk",
		); err != nil {
			t.Fatal(err)
		}
		if !service.IsDefaultBranch(t.Context(), root, "main") {
			t.Fatal("cached fallback changed early")
		}
		now = now.Add(time.Minute)
		names = service.DefaultBranchNames(t.Context(), root)
		if len(names) != 1 || names[0] != "trunk" || !service.IsDefaultBranch(t.Context(), root, "trunk") ||
			service.IsDefaultBranch(t.Context(), root, "main") {
			t.Fatalf("origin default: %v", names)
		}
	})
	t.Run("Should retain successful facts and suppress identical failure wakes", func(t *testing.T) {
		t.Parallel()
		cache := newPullRequestMemoryStore()
		now := statusTestClock()
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "topic"}
		var calls, wakes int
		provider := pullRequestTestForge{status: func(context.Context, ForgeStatusRequest) (*ForgeStatus, error) {
			calls++
			if calls == 1 {
				return &ForgeStatus{PRNumber: new(42), PRState: new("open"), HeadSHA: "abc"}, nil
			}
			return nil, NewForgeFailure(ErrForge, "rate_limited", errors.New("secret"))
		}}
		service := NewPullRequestService(t.Context(), cache, provider, nil, func(string) { wakes++ })
		service.now = func() time.Time { return now }
		t.Cleanup(service.Close)
		first, err := service.Refresh(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		for i, delay := range []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
			got, err := service.Refresh(t.Context(), key)
			if err == nil || got.Facts.HeadSHA != first.Facts.HeadSHA || got.LookupState != "error" ||
				got.LookupCause != "rate_limited" ||
				got.RetryAfter.Sub(now) != delay ||
				got.FailureCount != i+1 {
				t.Fatalf("failure %d: %#v %v", i, got, err)
			}
		}
		if wakes != 2 {
			t.Fatalf("wakes=%d want 2", wakes)
		}
		flight := service.start(key, false)
		<-flight.done
		if calls != 6 {
			t.Fatalf("backoff calls=%d", calls)
		}
	})
	t.Run("Should join flights and bound provider concurrency", func(t *testing.T) {
		t.Parallel()
		entered := make(chan struct{}, 8)
		release := make(chan struct{})
		var calls, active, maximum atomic.Int32
		provider := pullRequestTestForge{status: func(ctx context.Context, _ ForgeStatusRequest) (*ForgeStatus, error) {
			calls.Add(1)
			n := active.Add(1)
			defer active.Add(-1)
			for old := maximum.Load(); n > old; old = maximum.Load() {
				if maximum.CompareAndSwap(old, n) {
					break
				}
			}
			entered <- struct{}{}
			select {
			case <-release:
				return &ForgeStatus{}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}}
		service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), provider, nil, nil)
		t.Cleanup(service.Close)
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "a"}
		first := service.start(key, true)
		if joined := service.start(key, true); joined != first {
			t.Fatal("did not join")
		}
		flights := []*pullRequestFlight{first}
		for _, branch := range []string{"b", "c", "d", "e", "f"} {
			key.Branch = branch
			flights = append(flights, service.start(key, true))
		}
		for range 4 {
			select {
			case <-entered:
			case <-t.Context().Done():
				t.Fatal("refresh did not start")
			}
		}
		if calls.Load() != 4 {
			t.Fatalf("calls=%d before release", calls.Load())
		}
		close(release)
		for _, flight := range flights {
			<-flight.done
			if flight.err != nil {
				t.Fatal(flight.err)
			}
		}
		if maximum.Load() > 4 || calls.Load() != 6 {
			t.Fatalf("max=%d calls=%d", maximum.Load(), calls.Load())
		}
	})
	t.Run("Should preserve provider retry time and reset it after success", func(t *testing.T) {
		t.Parallel()
		now := statusTestClock()
		retry := now.Add(time.Hour)
		failed := true
		provider := pullRequestTestForge{status: func(context.Context, ForgeStatusRequest) (*ForgeStatus, error) {
			if failed {
				return nil, &ForgeFailure{kind: ErrForge, cause: "rate_limited", RetryAfter: &retry}
			}
			return &ForgeStatus{}, nil
		}}
		service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), provider, nil, nil)
		service.now = func() time.Time { return now }
		t.Cleanup(service.Close)
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "topic"}
		got, err := service.Refresh(t.Context(), key)
		if err == nil || !got.RetryAfter.Equal(retry) {
			t.Fatalf("retry=%#v %v", got, err)
		}
		failed = false
		got, err = service.Refresh(t.Context(), key)
		if err != nil || got.RetryAfter != nil || got.FailureCount != 0 || got.LookupState != "ok" {
			t.Fatalf("reset=%#v %v", got, err)
		}
	})
	// Invariant: open PRs refresh every minute, terminal ones every 30 minutes, and branches
	// without a PR start at 10 minutes and back off toward an hour.
	t.Run("Should apply open, terminal, and absent freshness windows", func(t *testing.T) {
		t.Parallel()
		now := statusTestClock()
		observed := now.Add(-time.Minute)
		entry := PullRequestEntry{Facts: &ForgeStatus{PRState: new("open"), FetchedAt: &observed}}
		if !pullRequestStale(entry, now, 0) {
			t.Fatal("open cache remained fresh")
		}
		entry.Facts.PRState = new("merged")
		if pullRequestStale(entry, observed.Add(29*time.Minute), 0) {
			t.Fatal("terminal cache expired early")
		}
		if !pullRequestStale(entry, observed.Add(30*time.Minute), 0) {
			t.Fatal("terminal cache remained fresh")
		}
		retry := observed.Add(5 * time.Minute)
		failed := PullRequestEntry{LookupState: "error", RetryAfter: &retry, Facts: entry.Facts}
		if pullRequestStale(failed, retry.Add(-time.Second), 0) || !pullRequestStale(failed, retry, 0) {
			t.Fatal("a failed lookup over terminal facts was not retried at its retry time")
		}
		entry.Facts.PRState = nil
		for _, state := range []string{pullRequestIncomplete, "error"} {
			entry.LookupState = state
			if !pullRequestStale(entry, observed.Add(time.Minute), 3) {
				t.Fatalf("a %s lookup took the confirmed no-PR window", state)
			}
		}
		entry.LookupState = "ok"
		for absent, window := range []time.Duration{
			10 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute, time.Hour, time.Hour,
		} {
			if pullRequestStale(entry, observed.Add(window-time.Second), absent) ||
				!pullRequestStale(entry, observed.Add(window), absent) {
				t.Fatalf("absent=%d window != %s", absent, window)
			}
		}
	})
	t.Run("Should back off branches without a pull request until one appears", func(t *testing.T) {
		t.Parallel()
		now := statusTestClock()
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "quiet"}
		var opened atomic.Bool
		provider := pullRequestTestForge{status: func(context.Context, ForgeStatusRequest) (*ForgeStatus, error) {
			if opened.Load() {
				return &ForgeStatus{PRNumber: new(7), PRState: new("open")}, nil
			}
			return &ForgeStatus{}, nil
		}}
		service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), provider, nil, nil)
		t.Cleanup(service.Close)
		service.now = func() time.Time { return now }
		for range 3 {
			if _, err := service.Refresh(t.Context(), key); err != nil {
				t.Fatal(err)
			}
		}
		later := service.Read(t.Context(), []PullRequestKey{key})[key]
		service.now = func() time.Time { return now.Add(30 * time.Minute) }
		if later.Stale || service.Read(t.Context(), []PullRequestKey{key})[key].Stale {
			t.Fatal("third absent answer did not back off to 40 minutes")
		}
		opened.Store(true)
		got, err := service.Refresh(t.Context(), key)
		if err != nil || got.Facts.PRState == nil {
			t.Fatalf("opened = %+v, %v", got, err)
		}
		service.now = func() time.Time { return now.Add(32 * time.Minute) }
		if !service.Read(t.Context(), []PullRequestKey{key})[key].Stale {
			t.Fatal("open pull request kept the absent window")
		}
	})
	// Invariant: a refresh that only moves the fetch time publishes no catalog change, so clients do
	// not re-read the list and schedule more refreshes.
	t.Run("Should publish a change only when pull request facts change", func(t *testing.T) {
		t.Parallel()
		now := statusTestClock()
		key := PullRequestKey{WorkspaceID: "ws", RepoKey: "github.com/acme/repo", Branch: "steady"}
		var checks atomic.Int32
		provider := pullRequestTestForge{status: func(context.Context, ForgeStatusRequest) (*ForgeStatus, error) {
			return &ForgeStatus{
				PRNumber: new(7), PRState: new("open"),
				Checks: &ForgeChecks{State: "pending", Pending: int(checks.Load())},
			}, nil
		}}
		var wakes atomic.Int32
		service := NewPullRequestService(
			t.Context(), newPullRequestMemoryStore(), provider, nil, func(string) { wakes.Add(1) },
		)
		t.Cleanup(service.Close)
		for minute := range 3 {
			service.now = func() time.Time { return now.Add(time.Duration(minute) * time.Minute) }
			if _, err := service.Refresh(t.Context(), key); err != nil {
				t.Fatal(err)
			}
		}
		if wakes.Load() != 1 {
			t.Fatalf("unchanged facts published %d changes, want 1", wakes.Load())
		}
		checks.Store(1)
		if _, err := service.Refresh(t.Context(), key); err != nil || wakes.Load() != 2 {
			t.Fatalf("changed checks published %d changes (err %v), want 2", wakes.Load(), err)
		}
	})
	t.Run("Should give an SSH host alias the identity of its forge", func(t *testing.T) {
		t.Parallel()
		aliases := map[string]string{
			"github.com-work": "github.com", "gitlab-443": "altssh.gitlab.com", "build-box": "10.0.0.7",
		}
		for _, testCase := range []struct {
			remote, want string
			lookups      int
		}{
			{"git@github.com-work:Acme/Repo.git", "github.com/acme/repo", 1},
			{"ssh://git@gitlab-443/Group/Sub/Repo.git", "gitlab.com/group/sub/repo", 1},
			{"git@build-box:Acme/Repo.git", "build-box/acme/repo", 1},
			{"git@unknown.example:Acme/Repo.git", "unknown.example/acme/repo", 1},
			{"ssh://git@ssh.github.com:443/Acme/Repo.git", "github.com/acme/repo", 0},
			{"git@github.com:Acme/Repo.git", "github.com/acme/repo", 0},
			{"https://github.com-work/Acme/Repo.git", "github.com-work/acme/repo", 0},
		} {
			t.Run("Should identify "+testCase.remote, func(t *testing.T) {
				t.Parallel()
				runner := &scriptedGitRunner{stdout: []byte(testCase.remote + "\n")}
				service := NewPullRequestService(t.Context(), newPullRequestMemoryStore(), nil, runner, nil)
				t.Cleanup(service.Close)
				lookups := 0
				service.hosts.lookup = func(_ context.Context, alias string) (string, error) {
					lookups++
					if name, ok := aliases[alias]; ok {
						return name, nil
					}
					return "", errors.New("unknown host")
				}
				for _, root := range []string{"/workspace", "/workspace/other"} {
					if key, err := service.RepoKey(t.Context(), root); err != nil || key != testCase.want {
						t.Fatalf("identity of %s = %q, %v; want %q", root, key, err, testCase.want)
					}
				}
				// Computers compare this key, and an earlier version sends the alias.
				literal, err := NormalizeRepoKey(testCase.remote)
				if err != nil {
					t.Fatal(err)
				}
				worktrees := NewService(newMemoryWorktreeStore(), runner, WithPullRequests(service))
				if key, err := worktrees.RepositoryKey(t.Context(), "/workspace"); err != nil || key != literal {
					t.Fatalf("project key = %q, %v; want %q", key, err, literal)
				}
				if lookups != testCase.lookups {
					t.Fatalf("SSH lookups = %d, want %d", lookups, testCase.lookups)
				}
			})
		}
	})
	t.Run("Should ask again for an SSH host alias after an interrupted lookup", func(t *testing.T) {
		t.Parallel()
		hosts := newSSHHosts()
		ctx, cancel := context.WithCancel(t.Context())
		hosts.lookup = func(ctx context.Context, _ string) (string, error) {
			cancel()
			<-ctx.Done()
			return "", ctx.Err()
		}
		const remote = "git@github.com-work:acme/repo.git"
		if got, ended := hosts.resolve(ctx, remote); got != remote || ended {
			t.Fatalf("interrupted lookup = %q, ended %t; want the same remote without an end", got, ended)
		}
		hosts.lookup = func(context.Context, string) (string, error) { return "github.com", nil }
		if got := hosts.remote(t.Context(), remote); got != "ssh://git@github.com/acme/repo.git" {
			t.Fatalf("remote after the retry = %q", got)
		}
	})
	t.Run("Should normalize hosted subgroup repositories", func(t *testing.T) {
		t.Parallel()
		got, err := NormalizeRepoKey("git@gitlab.com:Group/Subgroup/Repo.git")
		if err != nil || got != "gitlab.com/group/subgroup/repo" {
			t.Fatalf("key=%s err=%v", got, err)
		}
	})
	t.Run("Should normalize repository identity without retaining credentials", func(t *testing.T) {
		t.Parallel()
		for _, remote := range []string{"git@GitHub.com:Acme/Repo.git", "https://secret@github.com/ACME/Repo.git", "ssh://git@github.com/Acme/repo.git"} {
			got, err := NormalizeRepoKey(remote)
			if err != nil || got != "github.com/acme/repo" {
				t.Fatalf("identity=%q %v", got, err)
			}
		}
	})
}

// Invariant: readers of one root share one Git process, a list never waits for a repeated answer,
// and an interrupted lookup is not an answer.
// Owner: PullRequestService; repository identity belongs to this canonical suite.
func TestPullRequestRepositoryFacts(t *testing.T) {
	t.Parallel()
	const root = "/workspace"
	t.Run("Should share one Git process and keep it when one reader leaves", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var runs atomic.Int32
			release := make(chan struct{})
			service := NewPullRequestService(t.Context(), nil, nil, gitRunnerFunc(
				func(context.Context, string, ...string) ([]byte, []byte, error) {
					runs.Add(1)
					<-release
					return []byte("https://github.com/acme/repo.git\n"), nil, nil
				}), nil)
			t.Cleanup(service.Close)
			leaving, leave := context.WithCancel(t.Context())
			defer leave()
			left := make(chan error, 1)
			go func() {
				_, err := service.RepoKey(leaving, root)
				left <- err
			}()
			keys := make(chan string, 8)
			for range cap(keys) {
				go func() {
					key, err := service.RepoKey(t.Context(), root)
					if err != nil {
						t.Errorf("shared identity: %v", err)
					}
					keys <- key
				}()
			}
			synctest.Wait()
			leave()
			if err := <-left; !errors.Is(err, context.Canceled) || !errors.Is(err, ErrOriginLookupFailed) {
				t.Errorf("reader that left = %v, want a canceled lookup", err)
			}
			close(release)
			for range cap(keys) {
				if key := <-keys; key != "github.com/acme/repo" {
					t.Errorf("shared identity = %q", key)
				}
			}
			if runs.Load() != 1 {
				t.Errorf("Git processes = %d, want 1", runs.Load())
			}
		})
	})
	t.Run("Should show the last known origin while Git reads the current one", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			origins := make(chan string, 1)
			changed := make(chan string, 1)
			service := NewPullRequestService(t.Context(), nil, nil, gitRunnerFunc(
				func(ctx context.Context, _ string, _ ...string) ([]byte, []byte, error) {
					select {
					case origin := <-origins:
						return []byte(origin), nil, nil
					case <-ctx.Done():
						return nil, nil, ctx.Err()
					}
				}), func(workspaceID string) { changed <- workspaceID })
			t.Cleanup(service.Close)
			now := statusTestClock()
			service.now = func() time.Time { return now }
			show := func(want string) {
				t.Helper()
				if key, err := service.DisplayRepoKey(t.Context(), "ws", root); err != nil || key != want {
					t.Errorf("shown identity = %q, %v, want %q", key, err, want)
				}
			}
			origins <- "https://github.com/acme/first.git"
			show("github.com/acme/first")
			now = now.Add(time.Minute)
			show("github.com/acme/first")
			origins <- "https://github.com/acme/second.git"
			synctest.Wait()
			if len(changed) != 1 || <-changed != "ws" {
				t.Error("a new origin did not report its workspace")
			}
			show("github.com/acme/second")
			now = now.Add(time.Minute)
			show("github.com/acme/second")
			origins <- "https://github.com/acme/second.git"
			synctest.Wait()
			if len(changed) != 0 {
				t.Error("an unchanged origin reported its workspace")
			}
		})
	})
	t.Run("Should limit the first list read and report the answer that arrives later", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var runs atomic.Int32
			release := make(chan struct{})
			changed := make(chan string, 1)
			service := NewPullRequestService(t.Context(), nil, nil, gitRunnerFunc(
				func(context.Context, string, ...string) ([]byte, []byte, error) {
					runs.Add(1)
					<-release
					return []byte("https://github.com/acme/repo.git"), nil, nil
				}), func(workspaceID string) { changed <- workspaceID }, WithDisplayWait(time.Second))
			t.Cleanup(service.Close)
			started := time.Now()
			for range 2 {
				if _, err := service.DisplayRepoKey(t.Context(), "ws", root); !errors.Is(err, ErrOriginLookupFailed) {
					t.Errorf("unanswered identity = %v, want a failed lookup", err)
				}
			}
			if waited := time.Since(started); waited != time.Second {
				t.Errorf("two list reads waited %s, want one second in total", waited)
			}
			close(release)
			synctest.Wait()
			if len(changed) != 1 || <-changed != "ws" {
				t.Error("the late origin did not report its workspace")
			}
			if key, err := service.DisplayRepoKey(
				t.Context(),
				"ws",
				root,
			); err != nil ||
				key != "github.com/acme/repo" {
				t.Errorf("late identity = %q, %v", key, err)
			}
			if runs.Load() != 1 {
				t.Errorf("Git processes = %d, want 1", runs.Load())
			}
		})
	})
	t.Run("Should start at most four Git processes for many workspaces", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var runs atomic.Int32
			release := make(chan struct{})
			service := NewPullRequestService(t.Context(), nil, nil, gitRunnerFunc(
				func(context.Context, string, ...string) ([]byte, []byte, error) {
					runs.Add(1)
					<-release
					return []byte("refs/remotes/origin/trunk"), nil, nil
				}), nil)
			t.Cleanup(service.Close)
			roots := make(map[string]string)
			for index := range 6 {
				id := fmt.Sprintf("ws-%d", index)
				roots[id] = "/" + id
			}
			service.PrepareDisplay(roots)
			synctest.Wait()
			if runs.Load() != 4 {
				t.Errorf("concurrent Git processes = %d, want 4", runs.Load())
			}
			close(release)
			for id, dir := range roots {
				if names := service.DisplayDefaultBranchNames(
					t.Context(),
					id,
					dir,
				); !slices.Equal(
					names,
					[]string{"trunk"},
				) {
					t.Errorf("default branch of %s = %v", id, names)
				}
			}
		})
	})
	t.Run("Should not take an interrupted default branch lookup for an answer", func(t *testing.T) {
		t.Parallel()
		runner := &scriptedGitRunner{stdout: []byte("refs/remotes/origin/trunk\n")}
		service := NewPullRequestService(t.Context(), nil, nil, runner, nil)
		t.Cleanup(service.Close)
		now := statusTestClock()
		service.now = func() time.Time { return now }
		runner.err = context.Canceled
		if names := service.DefaultBranchNames(t.Context(), root); !slices.Equal(names, []string{"main", "master"}) {
			t.Fatalf("names without an answer = %v", names)
		}
		runner.err = nil
		if names := service.DefaultBranchNames(t.Context(), root); !slices.Equal(names, []string{"trunk"}) {
			t.Fatalf("names after an interrupted lookup = %v, want trunk", names)
		}
		now = now.Add(time.Minute)
		runner.err = context.DeadlineExceeded
		if names := service.DefaultBranchNames(t.Context(), root); !slices.Equal(names, []string{"trunk"}) {
			t.Fatalf("names after a timeout = %v, want the last known trunk", names)
		}
	})
}

// gitRunnerFunc runs concurrently like real Git, so tests can hold one process open.
type gitRunnerFunc func(context.Context, string, ...string) ([]byte, []byte, error)

func (f gitRunnerFunc) Run(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
	return f(ctx, dir, args...)
}

type pullRequestMemoryStore struct {
	mu      sync.Mutex
	entries map[PullRequestKey]PullRequestEntry
}

func newPullRequestMemoryStore() *pullRequestMemoryStore {
	return &pullRequestMemoryStore{entries: make(map[PullRequestKey]PullRequestEntry)}
}

func (s *pullRequestMemoryStore) ReadPullRequests(
	_ context.Context,
	keys []PullRequestKey,
) (map[PullRequestKey]PullRequestEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[PullRequestKey]PullRequestEntry)
	for _, key := range keys {
		if entry, ok := s.entries[key]; ok {
			out[key] = entry
		}
	}
	return out, nil
}
func (s *pullRequestMemoryStore) SavePullRequest(_ context.Context, entry PullRequestEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[entry.Key] = entry
	return nil
}

type pullRequestTestForge struct {
	status func(context.Context, ForgeStatusRequest) (*ForgeStatus, error)
}

func (f pullRequestTestForge) Status(ctx context.Context, r ForgeStatusRequest) (*ForgeStatus, error) {
	return f.status(ctx, r)
}
func (f pullRequestTestForge) Capabilities(context.Context, []string) (*ForgeCapabilities, error) {
	return nil, nil
}
func (f pullRequestTestForge) CreatePR(context.Context, ForgePRRequest) (*ForgePRResult, error) {
	return nil, nil
}

func BenchmarkPullRequestRepositoryIdentity(b *testing.B) {
	for _, remote := range []string{"missing", "local", "hosted"} {
		b.Run(remote, func(b *testing.B) {
			runner, err := NewRealGitRunner(0)
			if err != nil {
				b.Fatal(err)
			}
			root := b.TempDir()
			if _, _, err := runner.Run(b.Context(), root, "init", "--initial-branch=main"); err != nil {
				b.Fatal(err)
			}
			if remote != "missing" {
				origin := "/tmp/local-repository.git"
				if remote == "hosted" {
					origin = "https://github.com/acme/repo.git"
				}
				if _, _, err := runner.Run(b.Context(), root, "remote", "add", "origin", origin); err != nil {
					b.Fatal(err)
				}
			}
			service := NewPullRequestService(b.Context(), newPullRequestMemoryStore(), nil, runner, nil)
			b.Cleanup(service.Close)
			// Compare warm identity reads. Unsupported origins must stay unsupported.
			_, err = service.RepoKey(b.Context(), root)
			if (err == nil) != (remote == "hosted") {
				b.Fatalf("unexpected initial identity error: %v", err)
			}
			b.ReportAllocs()
			for b.Loop() {
				_, err = service.RepoKey(b.Context(), root)
				if (err == nil) != (remote == "hosted") {
					b.Fatalf("unexpected identity error: %v", err)
				}
			}
		})
	}
}
