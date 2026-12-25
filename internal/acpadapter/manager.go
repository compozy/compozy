package acpadapter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/subprocess"
)

const (
	installTimeout      = 10 * time.Minute
	registryTimeout     = 30 * time.Second
	handshakeTimeout    = 2 * time.Minute
	firstInstallBackoff = 5 * time.Minute
	backgroundNiceness  = 10
	failureTextLimit    = 300
)

var (
	// ErrUnavailable means that no managed version can start. The caller uses npx.
	ErrUnavailable = errors.New("acpadapter: no managed adapter version is available")
	// ErrBusy means that another operation changes the same adapter.
	ErrBusy = errors.New("acpadapter: an adapter operation is in progress")
	// ErrNoPrevious means that no verified previous version exists.
	ErrNoPrevious = errors.New("acpadapter: no previous adapter version is installed")
	// ErrRegistry means that the npm registry did not answer a check.
	ErrRegistry = errors.New("acpadapter: the npm registry check failed")
)

// Launch describes one adapter process without a provider account.
type Launch struct {
	Package string
	Node    string
	Entry   string
	Args    []string
	Env     []string
}

// Handshake starts an adapter, completes ACP initialize, and stops it.
type Handshake func(ctx context.Context, launch Launch) error

// Options configures a Manager.
type Options struct {
	Root       string
	Handshake  Handshake
	AutoUpdate bool
	Logger     *slog.Logger
	// Environment returns the base environment of npm and of the handshake.
	Environment func() []string
	// Wanted returns the adapter that a session probably starts next. The background
	// pass installs it, so that the session does not wait for a first install.
	Wanted func() string
	// Configured reports whether any enabled provider uses this adapter.
	Configured func(string) bool
}

// Manager owns the installed adapters of one CompozyOS home.
type Manager struct {
	npm         npmClient
	handshake   Handshake
	environment func() []string
	wanted      func() string
	configured  func(string) bool
	logger      *slog.Logger
	now         func() time.Time
	autoUpdate  atomic.Bool
	units       map[string]*unit
	order       []string
	wake        chan struct{}

	lifetime context.Context
	stop     context.CancelFunc
	tasksMu  sync.Mutex
	tasks    sync.WaitGroup
}

type unit struct {
	store
	mu      sync.Mutex
	rec     record
	leases  map[string]int
	run     *operation
	retryAt time.Time
	stale   bool
}

// operation is the only change in progress for one adapter.
type operation struct {
	done       chan struct{}
	installing bool
	err        error
}

// New opens the adapter store. It removes partial installs and deletes no version.
func New(options Options) (*Manager, error) {
	adapters, err := Adapters()
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(options.Root) || options.Handshake == nil {
		return nil, errors.New("acpadapter: an absolute root and a handshake are required")
	}
	// The guarded file reads reject a symbolic link in the path.
	if err := os.MkdirAll(options.Root, 0o700); err != nil {
		return nil, fmt.Errorf("acpadapter: create the adapter root: %w", err)
	}
	root, err := fileutil.CanonicalExistingDirectory(options.Root)
	if err != nil {
		return nil, fmt.Errorf("acpadapter: resolve the adapter root: %w", err)
	}
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	if options.Environment == nil {
		options.Environment = func() []string { return procutil.FilteredDaemonEnv(os.Environ()) }
	}
	if options.Wanted == nil {
		options.Wanted = func() string { return "" }
	}
	lifetime, stop := context.WithCancel(context.Background())
	m := &Manager{
		npm:         npmCLI{environment: options.Environment, niceness: backgroundNiceness, logger: options.Logger},
		handshake:   options.Handshake,
		environment: options.Environment,
		wanted:      options.Wanted,
		configured:  options.Configured,
		logger:      options.Logger,
		now:         time.Now,
		units:       make(map[string]*unit),
		wake:        make(chan struct{}, 1),
		lifetime:    lifetime,
		stop:        stop,
	}
	m.autoUpdate.Store(options.AutoUpdate)
	for _, adapter := range adapters {
		u := &unit{
			adapter: adapter, dir: filepath.Join(root, adapter.ID),
			leases: make(map[string]int), stale: true,
		}
		if err := u.open(); err != nil {
			m.logger.Warn("acpadapter: open adapter state", "adapter", adapter.ID, "error", err)
		}
		m.units[adapter.ID] = u
		m.order = append(m.order, adapter.ID)
	}
	return m, nil
}

// open recovers the selection from the verified versions when the state is
// missing or damaged.
func (u *unit) open() error {
	err := u.removeScratch()
	rec, readErr := u.readRecord()
	if readErr == nil && rec.Active != "" {
		u.rec = rec
		return err
	}
	// A crash between the first rename and the first state write also ends here.
	u.rec = rec
	installed, listErr := u.installed()
	if len(installed) > 0 {
		u.rec.Active = installed[0].Version
	}
	if len(installed) > 1 {
		u.rec.Previous = installed[1].Version
	}
	return errors.Join(err, readErr, listErr)
}

// SetAutoUpdate applies a configuration change without a restart.
func (m *Manager) SetAutoUpdate(enabled bool) {
	if m.autoUpdate.Swap(enabled) != enabled {
		m.poke()
	}
}

func (m *Manager) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// Shutdown cancels and joins every install, check, and handshake.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.tasksMu.Lock()
	m.stop()
	m.tasksMu.Unlock()
	done := make(chan struct{})
	go func() {
		m.tasks.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("acpadapter: wait for adapter operations: %w", ctx.Err())
	}
}

func (m *Manager) spawn(task func()) bool {
	m.tasksMu.Lock()
	defer m.tasksMu.Unlock()
	if m.lifetime.Err() != nil {
		return false
	}
	m.tasks.Go(task)
	return true
}

// beginLocked starts the operation of a unit. The caller holds u.mu and has
// checked that no other operation runs.
func (m *Manager) beginLocked(u *unit, installing bool, task func(context.Context) error) *operation {
	op := &operation{done: make(chan struct{}), installing: installing}
	started := m.spawn(func() {
		ctx, cancel := context.WithTimeout(m.lifetime, installTimeout)
		defer cancel()
		err := task(ctx)
		u.mu.Lock()
		op.err = err
		u.run = nil
		u.mu.Unlock()
		close(op.done)
	})
	if !started {
		return nil
	}
	u.run = op
	return op
}

func (op *operation) wait(ctx context.Context) error {
	select {
	case <-op.done:
		return op.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// updateRecord changes the durable state under the selection lock.
func (m *Manager) updateRecord(u *unit, change func(*record)) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	change(&u.rec)
	u.stale = true
	return u.writeRecord(u.rec)
}

func (m *Manager) fail(u *unit, version string, cause error) error {
	if m.lifetime.Err() != nil {
		return cause
	}
	m.logger.Warn("acpadapter: adapter operation failed", "adapter", u.adapter.ID, "version", version, "error", cause)
	return errors.Join(cause, m.updateRecord(u, func(r *record) {
		r.LastError = &Failure{Version: version, Message: failureMessage(cause), At: m.now().UTC()}
	}))
}

// npmAdvice matches the last lines of npm, which hide the reason of a failure.
var npmAdvice = regexp.MustCompile(
	`(?m)^npm (?:error|ERR!) (?:A complete log of this run|notarget In most cases|notarget a package version that).*$`,
)

// failureMessage makes the public text of a failure. The cause can include the
// output of npm, of an install script, or of the adapter. The end has the reason.
func failureMessage(err error) string {
	text := strings.Join(strings.Fields(npmAdvice.ReplaceAllString(redact.String(err.Error()), "")), " ")
	if cut := len(text) - failureTextLimit; cut > 0 {
		text = "…" + strings.ToValidUTF8(text[cut:], "")
	}
	return text
}

func (m *Manager) launchOf(u *unit, r receipt) (Launch, error) {
	env := m.environment()
	node, err := subprocess.ResolveExecutable("node", env, u.dir)
	if err != nil {
		return Launch{}, fmt.Errorf("acpadapter: resolve node: %w", err)
	}
	return Launch{Package: u.adapter.Package, Node: node, Entry: u.entryPath(r), Args: u.adapter.args, Env: env}, nil
}

func (m *Manager) verifyHandshake(ctx context.Context, u *unit, version string) error {
	r, err := u.receipt(version)
	if err != nil {
		return err
	}
	launch, err := m.launchOf(u, r)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	if err := m.handshake(ctx, launch); err != nil {
		return fmt.Errorf("acpadapter: adapter %s %s did not initialize: %w", u.adapter.ID, version, err)
	}
	return nil
}
