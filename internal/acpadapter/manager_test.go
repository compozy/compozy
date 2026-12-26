package acpadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testAdapter = "pi-acp"
	testNext    = "1.0.0"
	testLatest  = "1.1.0"
)

var errOffline = errors.New("the registry is offline")

// fakeNPM writes the files that npm writes, without a process or a network.
type fakeNPM struct {
	mu         sync.Mutex
	installs   []string
	reads      int
	failures   map[string]error
	engines    map[string]string
	published  []release
	latest     string
	unlisted   map[string]bool
	offline    bool
	omitEntry  bool
	gate       chan struct{}
	installing chan struct{}
}

func (f *fakeNPM) install(ctx context.Context, dir string, req installRequest) error {
	data, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil {
		return err
	}
	var manifest struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return err
	}
	pkg, version := testAdapter, manifest.Dependencies[testAdapter]
	f.mu.Lock()
	f.installs = append(f.installs, version)
	failure, engine, omitEntry := f.failures[version], f.engines[version], f.omitEntry
	f.mu.Unlock()
	root := filepath.Join(dir, modulesDir, pkg)
	if err := os.MkdirAll(filepath.Join(root, "dist"), 0o700); err != nil {
		return err
	}
	if f.gate != nil {
		f.installing <- struct{}{}
		select {
		case <-f.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if failure != nil {
		return failure
	}
	files := map[string]string{
		filepath.Join(root, manifestFile): fmt.Sprintf(
			`{"name":%q,"version":%q,"bin":{%q:"dist/index.js"},"engines":{"node":%q}}`, pkg, version, pkg, engine,
		),
	}
	if !omitEntry {
		files[filepath.Join(root, "dist", "index.js")] = ""
	}
	if !req.locked {
		files[filepath.Join(dir, lockFile)] = fmt.Sprintf(
			`{"packages":{"node_modules/%s":{"version":%q,"integrity":"sha512-%s"}}}`, pkg, version, version,
		)
	}
	for file, content := range files {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeNPM) releases(context.Context, string) (registryAnswer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.offline {
		return registryAnswer{}, errOffline
	}
	return registryAnswer{latest: f.latest, releases: slices.Clone(f.published)}, nil
}

func (f *fakeNPM) deprecated(_ context.Context, _, version string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.unlisted[version], nil
}

func (f *fakeNPM) installed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.installs)
}

type fixture struct {
	*Manager
	npm      *fakeNPM
	unit     *unit
	baseline string
	mu       sync.Mutex
	broken   map[string]bool
	clock    time.Time
}

func (f *fixture) advance(by time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clock = f.clock.Add(by)
}

func (f *fixture) breakVersion(version string, broken bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.broken[version] = broken
}

func (f *fixture) installs(t *testing.T) int {
	t.Helper()
	return len(f.npm.installed())
}

func newFixture(t *testing.T, root string, npm *fakeNPM) *fixture {
	t.Helper()
	bin := t.TempDir()
	node := filepath.Join(bin, "node")
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	if err := os.WriteFile(node, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	f := &fixture{npm: npm, broken: make(map[string]bool), clock: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	manager, err := New(Options{
		Root: root, AutoUpdate: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Environment: func() []string { return []string{"PATH=" + bin} },
		Handshake: func(_ context.Context, launch Launch) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			for version, broken := range f.broken {
				if broken &&
					strings.Contains(launch.Entry, string(filepath.Separator)+version+string(filepath.Separator)) {
					return errors.New("the adapter closed its output")
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	manager.npm = npm
	manager.now = func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.clock
	}
	f.Manager, f.unit = manager, manager.units[testAdapter]
	f.baseline = f.unit.adapter.Baseline
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := manager.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown() error = %v", err)
		}
	})
	return f
}

func (f *fixture) acquire(t *testing.T, req Request) *Lease {
	t.Helper()
	lease, err := f.Acquire(t.Context(), testAdapter, req)
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	return lease
}

func (f *fixture) start(t *testing.T, want string) {
	t.Helper()
	lease := f.acquire(t, Request{})
	defer lease.Release()
	if lease.Version != want {
		t.Fatalf("Acquire() version = %q, want %q", lease.Version, want)
	}
	if _, err := os.Stat(lease.Entry); err != nil {
		t.Fatalf("entry point: %v", err)
	}
}

func (f *fixture) publish(version string, age time.Duration) {
	f.npm.mu.Lock()
	defer f.npm.mu.Unlock()
	f.npm.published = append(f.npm.published, release{version: version, publishedAt: f.now().Add(-age)})
	f.npm.latest = version
}

// check makes the next background pass due and runs it.
func (f *fixture) check() {
	f.advance(checkInterval)
	f.maintain(f.unit)
}

func (f *fixture) status(t *testing.T) Status {
	t.Helper()
	status, ok := f.Status(testAdapter)
	if !ok {
		t.Fatal("Status() has no adapter")
	}
	return status
}

func (f *fixture) versions(t *testing.T) []string {
	t.Helper()
	installed, err := f.unit.installed()
	if err != nil {
		t.Fatal(err)
	}
	versions := make([]string, 0, len(installed))
	for _, r := range installed {
		versions = append(versions, r.Version)
	}
	return versions
}

func TestAcquire(t *testing.T) {
	t.Parallel()

	t.Run("Should install the baseline once for concurrent first starts", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{})
		var starts sync.WaitGroup
		for range 8 {
			starts.Go(func() {
				lease, err := f.Acquire(t.Context(), testAdapter, Request{})
				if err != nil {
					t.Errorf("Acquire() error = %v", err)
					return
				}
				if lease.Version != f.baseline {
					t.Errorf("Acquire() version = %q, want %q", lease.Version, f.baseline)
				}
				lease.Release()
			})
		}
		starts.Wait()
		if got := f.installs(t); got != 1 {
			t.Fatalf("installs = %d, want 1", got)
		}
		if f.npm.reads != 0 {
			t.Fatalf("a start read the registry %d times", f.npm.reads)
		}
	})

	t.Run("Should start offline after a daemon restart without npm", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		first := newFixture(t, root, &fakeNPM{})
		first.start(t, first.baseline)
		second := newFixture(t, root, &fakeNPM{offline: true, failures: map[string]error{first.baseline: errOffline}})
		second.start(t, first.baseline)
		if got := second.installs(t); got != 0 {
			t.Fatalf("installs after a restart = %d, want 0", got)
		}
	})

	t.Run("Should continue the install when the first caller leaves", func(t *testing.T) {
		t.Parallel()
		npm := &fakeNPM{gate: make(chan struct{}), installing: make(chan struct{}, 1)}
		f := newFixture(t, t.TempDir(), npm)
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() {
			_, err := f.Acquire(ctx, testAdapter, Request{})
			result <- err
		}()
		<-npm.installing
		if state := f.status(t).State; state != StateInstalling {
			t.Fatalf("State = %q, want %q", state, StateInstalling)
		}
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("Acquire() error = %v, want canceled", err)
		}
		close(npm.gate)
		f.start(t, f.baseline)
		if got := f.installs(t); got != 1 {
			t.Fatalf("installs = %d, want 1", got)
		}
	})

	t.Run("Should report a failed first install and wait before the next one", func(t *testing.T) {
		t.Parallel()
		npm := &fakeNPM{}
		f := newFixture(t, t.TempDir(), npm)
		npm.failures = map[string]error{f.baseline: errOffline}
		for range 2 {
			if _, err := f.Acquire(t.Context(), testAdapter, Request{}); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("Acquire() error = %v, want ErrUnavailable", err)
			}
		}
		if got := f.installs(t); got != 1 {
			t.Fatalf("installs = %d, want 1", got)
		}
		if state := f.status(t).State; state != StateFailed {
			t.Fatalf("State = %q, want %q", state, StateFailed)
		}
		if got := f.versions(t); len(got) != 0 {
			t.Fatalf("a failed install published %v", got)
		}
		npm.mu.Lock()
		npm.failures = nil
		npm.mu.Unlock()
		f.advance(firstInstallBackoff)
		f.start(t, f.baseline)
	})

	t.Run("Should install only the wanted adapter before a first start", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{})
		f.maintain(f.unit)
		if got := f.installs(t); got != 0 {
			t.Fatalf("installs of an unused adapter = %d, want 0", got)
		}
		f.wanted = func() string { return testAdapter }
		f.maintain(f.unit)
		f.start(t, f.baseline)
		if got := f.installs(t); got != 1 {
			t.Fatalf("installs = %d, want 1", got)
		}
	})

	t.Run("Should leave the first install to a session start when updates are off", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{})
		f.wanted = func() string { return testAdapter }
		f.SetAutoUpdate(false)
		<-f.wake
		f.check()
		if got := f.installs(t); got != 0 {
			t.Fatalf("background installs = %d, want 0", got)
		}
		f.start(t, f.baseline)
		if got := f.installs(t); got != 1 {
			t.Fatalf("installs after a session start = %d, want 1", got)
		}
	})

	t.Run("Should do the first install in the background after updates change to on", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{})
		f.wanted = func() string { return testAdapter }
		f.SetAutoUpdate(false)
		<-f.wake
		f.SetAutoUpdate(true)
		select {
		case <-f.wake:
		default:
			t.Fatal("the changed setting did not wake the background pass")
		}
		f.maintain(f.unit)
		if got := f.installs(t); got != 1 {
			t.Fatalf("background installs = %d, want 1", got)
		}
	})

	t.Run("Should repair the active version in the background when updates are off", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{})
		f.start(t, f.baseline)
		f.publish(testNext, 48*time.Hour)
		f.check()
		f.SetAutoUpdate(false)
		f.publish(testLatest, 48*time.Hour)
		if err := os.Remove(filepath.Join(f.unit.versionDir(testNext), receiptFile)); err != nil {
			t.Fatal(err)
		}
		f.start(t, f.baseline)
		f.check()
		f.start(t, testNext)
	})

	t.Run("Should reject a package without its entry point", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{omitEntry: true})
		if _, err := f.Acquire(t.Context(), testAdapter, Request{}); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Acquire() error = %v, want ErrUnavailable", err)
		}
	})

	t.Run("Should use the previous version and repair a damaged active version", func(t *testing.T) {
		t.Parallel()
		damages := map[string]func(*fixture) error{
			"Should repair a corrupt receipt": func(f *fixture) error {
				return os.WriteFile(filepath.Join(f.unit.versionDir(testNext), receiptFile), []byte("{"), 0o600)
			},
			"Should repair a missing entry point": func(f *fixture) error {
				return os.Remove(
					filepath.Join(f.unit.versionDir(testNext), modulesDir, testAdapter, "dist", "index.js"),
				)
			},
		}
		for name, damage := range damages {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				f := newFixture(t, t.TempDir(), &fakeNPM{})
				f.start(t, f.baseline)
				f.publish(testNext, 48*time.Hour)
				f.check()
				f.start(t, testNext)
				if err := damage(f); err != nil {
					t.Fatal(err)
				}
				f.start(t, f.baseline)
				f.maintain(f.unit)
				f.start(t, testNext)
			})
		}
	})

	t.Run("Should recover from a crash during an install", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		first := newFixture(t, root, &fakeNPM{})
		partial := filepath.Join(first.unit.dir, scratchPrefix+"partial")
		if err := os.MkdirAll(filepath.Join(partial, modulesDir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := first.install(t.Context(), first.unit.store, first.baseline, 0); err != nil {
			t.Fatalf("install() error = %v", err)
		}
		// The process ended after the rename and before the state write.
		second := newFixture(t, root, &fakeNPM{})
		if _, err := os.Stat(partial); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("partial install still exists: %v", err)
		}
		second.start(t, second.baseline)
		if got := second.installs(t); got != 0 {
			t.Fatalf("installs after a crash = %d, want 0", got)
		}
	})

	t.Run("Should prefer a version that accepts the Node of the start", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{engines: map[string]string{testNext: ">=24"}})
		f.start(t, f.baseline)
		f.publish(testNext, 48*time.Hour)
		f.check()
		for node, want := range map[string]string{"22.1.0": f.baseline, "24.2.0": testNext, "": testNext} {
			lease := f.acquire(t, Request{NodeVersion: node})
			if lease.Version != want {
				t.Errorf("Acquire(Node %q) version = %q, want %q", node, lease.Version, want)
			}
			lease.Release()
		}
	})

	t.Run("Should try an unblocked version before a blocked previous release", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{engines: map[string]string{testNext: ">=24"}})
		f.start(t, f.baseline)
		f.publish(testNext, 48*time.Hour)
		f.check()
		f.unit.mu.Lock()
		f.unit.rec.Blocked = map[string]Failure{f.baseline: {}}
		f.unit.mu.Unlock()
		lease := f.acquire(t, Request{NodeVersion: "22.1.0"})
		defer lease.Release()
		if lease.Version != testNext {
			t.Fatalf("selected a blocked version %s", lease.Version)
		}
		last := f.acquire(t, Request{Avoid: testNext, NodeVersion: "22.1.0"})
		defer last.Release()
		if last.Version != f.baseline {
			t.Fatal("did not retain the last usable version")
		}
	})

	t.Run("Should not install a replacement for an avoided version", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{})
		f.start(t, f.baseline)
		_, err := f.Acquire(t.Context(), testAdapter, Request{Avoid: f.baseline})
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Acquire() error = %v, want ErrUnavailable", err)
		}
		if got := f.installs(t); got != 1 {
			t.Fatalf("installs = %d, want 1", got)
		}
	})
}

func TestUpdates(t *testing.T) {
	t.Parallel()

	installed := func(t *testing.T, npm *fakeNPM) *fixture {
		t.Helper()
		f := newFixture(t, t.TempDir(), npm)
		f.start(t, f.baseline)
		return f
	}

	t.Run("Should keep installed files without polling an unused adapter", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		reads := f.npm.reads
		f.configured = func(string) bool { return false }
		f.publish(testNext, 48*time.Hour)
		f.check()
		if f.npm.reads != reads || f.installs(t) != 1 {
			t.Fatal("updated an unused adapter")
		}
		f.start(t, f.baseline)
		f.configured = func(id string) bool { return id == testAdapter }
		f.check()
		f.start(t, testNext)
	})
	t.Run("Should respect the minimum release age of the user", func(t *testing.T) {
		t.Parallel()
		refusal := errors.New(
			"npm error notarget No matching version found for pi-acp@1.0.0 with a date before 12/14/2026",
		)
		f := installed(t, &fakeNPM{failures: map[string]error{testLatest: refusal}})
		f.publish(testLatest, 48*time.Hour)
		for range maxAttempts + 1 {
			f.check()
			f.start(t, f.baseline)
			if status := f.status(t); status.LastError != nil || status.State == StateFailed {
				t.Fatalf("age restriction caused failure: %+v", status)
			}
		}
		if got := f.installs(t); got != maxAttempts+2 {
			t.Fatalf("installs=%d, want %d", got, maxAttempts+2)
		}
		f.publish(testNext, 10*24*time.Hour)
		f.npm.latest = testLatest
		f.check()
		f.start(t, testNext)
		f.npm.failures = nil
		f.check()
		f.start(t, testLatest)
	})
	t.Run("Should activate a release for new starts and keep a leased version", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		running := f.acquire(t, Request{})
		for _, version := range []string{testNext, testLatest} {
			f.publish(version, 48*time.Hour)
			f.check()
			f.start(t, version)
		}
		if _, err := os.Stat(running.Entry); err != nil {
			t.Fatalf("a running version lost its files: %v", err)
		}
		running.Release()
		f.maintain(f.unit)
		if got, want := f.versions(t), []string{testLatest, testNext}; !slices.Equal(got, want) {
			t.Fatalf("installed = %v, want %v", got, want)
		}
	})

	t.Run("Should keep the version of a process that outlived its daemon", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		first := newFixture(t, root, &fakeNPM{})
		lease := first.acquire(t, Request{})
		if err := lease.Bind(os.Getpid()); err != nil {
			t.Fatalf("Bind() error = %v", err)
		}
		second := newFixture(t, root, &fakeNPM{})
		for _, version := range []string{testNext, testLatest} {
			second.publish(version, 48*time.Hour)
			second.check()
		}
		if got := second.versions(t); !slices.Contains(got, first.baseline) {
			t.Fatalf("installed = %v, want the leased version %s", got, first.baseline)
		}
		lease.Release()
		third := newFixture(t, root, &fakeNPM{})
		third.maintain(third.unit)
		if got := third.versions(t); slices.Contains(got, first.baseline) {
			t.Fatalf("installed = %v, want no unused version", got)
		}
	})

	t.Run("Should read the registry at most once in an interval", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		f.check()
		f.advance(checkInterval - time.Minute)
		f.maintain(f.unit)
		if f.npm.reads != 1 {
			t.Fatalf("registry reads = %d, want 1", f.npm.reads)
		}
	})

	t.Run("Should report a release and install nothing when updates are off", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		f.SetAutoUpdate(false)
		f.publish(testNext, 48*time.Hour)
		f.check()
		status := f.status(t)
		if status.State != StateUpdateAvailable || status.Available != testNext || !status.CanUpdate {
			t.Fatalf("Status() = %+v, want an available update", status)
		}
		f.start(t, f.baseline)
	})

	t.Run("Should skip a deprecated release", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{unlisted: map[string]bool{testLatest: true}})
		f.publish(testNext, 48*time.Hour)
		f.publish(testLatest, 48*time.Hour)
		f.check()
		f.start(t, testNext)
	})

	t.Run("Should follow an author who withdraws the active version", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		f.publish(testNext, 48*time.Hour)
		f.publish(testLatest, 48*time.Hour)
		f.check()
		f.start(t, testLatest)
		f.npm.latest = testNext
		f.check()
		f.start(t, testNext)
		f.check()
		f.start(t, testNext)
	})

	t.Run("Should keep a short failure without credentials", func(t *testing.T) {
		t.Parallel()
		secret := "ghp_" + strings.Repeat("a1B2", 9)
		cause := errors.New(strings.Repeat("output ", 100) + "token=" + secret + " code ETARGET")
		f := newFixture(t, t.TempDir(), &fakeNPM{})
		f.npm.failures = map[string]error{f.baseline: cause}
		if _, err := f.Acquire(t.Context(), testAdapter, Request{}); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Acquire() error = %v, want ErrUnavailable", err)
		}
		failure := f.status(t).LastError
		if failure == nil || strings.Contains(failure.Message, secret) ||
			!strings.HasSuffix(failure.Message, "code ETARGET") || len(failure.Message) > failureTextLimit+len("…") {
			t.Fatalf("LastError = %+v, want the redacted end of the output", failure)
		}
	})

	t.Run("Should show the reason of npm without its advice", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, t.TempDir(), &fakeNPM{})
		f.npm.failures = map[string]error{f.baseline: errors.New("exit status 1: stderr=npm error code ETARGET\n" +
			"npm error notarget No matching version found for pi-acp@1.0.0 with a date before 12/14/2026.\n" +
			"npm error notarget In most cases you or one of your dependencies are requesting\n" +
			"npm error notarget a package version that doesn't exist.\n" +
			"npm error A complete log of this run can be found in: /home/user/.npm/_logs/debug-0.log\n")}
		if _, err := f.Acquire(t.Context(), testAdapter, Request{}); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Acquire() error = %v, want ErrUnavailable", err)
		}
		if failure := f.status(t).LastError; failure == nil ||
			!strings.HasSuffix(failure.Message, "pi-acp@1.0.0 with a date before 12/14/2026.") {
			t.Fatalf("LastError = %+v, want the reason last", failure)
		}
	})

	t.Run("Should try a release again after npm could not install it", func(t *testing.T) {
		t.Parallel()
		for name, cause := range map[string]error{
			"Should survive an offline registry": errOffline,
			"Should survive a timeout":           context.DeadlineExceeded,
			"Should surface a missing version":   errors.New("npm error code ETARGET No matching version found"),
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				f := installed(t, &fakeNPM{failures: map[string]error{testNext: cause}})
				f.publish(testNext, 48*time.Hour)
				const checks = maxAttempts + 1
				for range checks {
					f.check()
					f.start(t, f.baseline)
				}
				if got := f.installs(t); got != 1+checks {
					t.Fatalf("installs = %d, want the baseline and one for each check", got)
				}
				status := f.status(t)
				if status.State != StateFailed || status.LastError == nil || status.LastError.Version != testNext ||
					status.LastError.Message != cause.Error() {
					t.Fatalf("Status() = %+v, want the reason of npm for %s", status, testNext)
				}
				f.npm.failures = nil
				f.check()
				f.start(t, testNext)
			})
		}
	})

	t.Run("Should stop after two installs of a release without its entry point", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		f.npm.omitEntry = true
		f.publish(testNext, 48*time.Hour)
		for range maxAttempts + 2 {
			f.check()
			f.start(t, f.baseline)
		}
		if got := f.installs(t); got != 1+maxAttempts {
			t.Fatalf("installs = %d, want the baseline and two attempts", got)
		}
	})

	t.Run("Should keep the active version when the registry is offline", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{offline: true})
		if err := f.Check(t.Context(), testAdapter); !errors.Is(err, ErrRegistry) {
			t.Fatalf("Check() error = %v, want ErrRegistry", err)
		}
		if state := f.status(t).State; state != StateFailed {
			t.Fatalf("State = %q, want %q", state, StateFailed)
		}
		f.start(t, f.baseline)
	})

	t.Run("Should block a version after two failed handshakes that the active version passes", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		f.breakVersion(testNext, true)
		f.publish(testNext, 48*time.Hour)
		for range 4 {
			f.check()
			f.start(t, f.baseline)
		}
		if state := f.status(t).State; state != StateBlocked {
			t.Fatalf("State = %q, want %q", state, StateBlocked)
		}
		if got := f.installs(t); got != 3 {
			t.Fatalf("installs = %d, want the baseline and two attempts", got)
		}
		f.publish(testLatest, 48*time.Hour)
		f.check()
		f.start(t, testLatest)
	})

	t.Run("Should not block a version when the active version fails too", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		f.breakVersion(testNext, true)
		f.breakVersion(f.baseline, true)
		f.publish(testNext, 48*time.Hour)
		f.check()
		f.check()
		if state := f.status(t).State; state != StateFailed {
			t.Fatalf("State = %q, want %q", state, StateFailed)
		}
		f.breakVersion(testNext, false)
		f.update(t)
		f.start(t, testNext)
	})

	t.Run("Should activate a release after the host failed more handshakes than the limit", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		f.breakVersion(testNext, true)
		f.breakVersion(f.baseline, true)
		f.publish(testNext, 48*time.Hour)
		for range maxAttempts + 1 {
			f.check()
			f.start(t, f.baseline)
		}
		if state := f.status(t).State; state != StateFailed {
			t.Fatalf("State = %q, want %q", state, StateFailed)
		}
		f.breakVersion(testNext, false)
		f.breakVersion(f.baseline, false)
		f.check()
		f.start(t, testNext)
	})

	t.Run("Should block an active version that a replacement survives", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		f.publish(testNext, 48*time.Hour)
		f.check()
		broken := f.acquire(t, Request{})
		if err := broken.Block(f.baseline, errors.New("no initialize answer")); err != nil {
			t.Fatalf("Block() error = %v", err)
		}
		broken.Release()
		f.check()
		f.start(t, f.baseline)
	})

	t.Run("Should hold a rolled back version until the user updates", func(t *testing.T) {
		t.Parallel()
		f := installed(t, &fakeNPM{})
		if err := f.Rollback(testAdapter); !errors.Is(err, ErrNoPrevious) {
			t.Fatalf("Rollback() error = %v, want ErrNoPrevious", err)
		}
		f.publish(testNext, 48*time.Hour)
		f.check()
		if err := f.Rollback(testAdapter); err != nil {
			t.Fatalf("Rollback() error = %v", err)
		}
		f.check()
		f.start(t, f.baseline)
		if status := f.status(t); !status.Held || status.Available != testNext {
			t.Fatalf("Status() = %+v, want a held version", status)
		}
		f.update(t)
		f.start(t, testNext)
	})

	t.Run("Should cancel and join an install when the daemon stops", func(t *testing.T) {
		t.Parallel()
		npm := &fakeNPM{gate: make(chan struct{}), installing: make(chan struct{}, 1)}
		f := newFixture(t, t.TempDir(), npm)
		if err := f.Update(testAdapter); err != nil {
			t.Fatalf("Update() error = %v", err)
		}
		<-npm.installing
		if err := f.Update(testAdapter); !errors.Is(err, ErrBusy) {
			t.Fatalf("Update() error = %v, want ErrBusy", err)
		}
		if err := f.Shutdown(t.Context()); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		entries, err := os.ReadDir(f.unit.dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("a canceled install left %v", entries)
		}
	})
}

// update runs the update that a user asks for, to its end.
func (f *fixture) update(t *testing.T) {
	t.Helper()
	if err := f.Update(testAdapter); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	f.unit.mu.Lock()
	op := f.unit.run
	f.unit.mu.Unlock()
	if op != nil {
		if err := op.wait(t.Context()); err != nil {
			t.Fatalf("update error = %v", err)
		}
	}
}
