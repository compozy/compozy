package sessionsearch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/store/searchdb"
)

const (
	buildPause       = 20 * time.Millisecond
	retryDelay       = time.Minute
	removeTimeout    = time.Second
	transcriptWait   = 30 * time.Second
	maintenanceLimit = 5 * time.Second

	// liveReads is the number of changed sessions that are read at the same time, so that one slow
	// session does not hold the next one. The build has one more read.
	liveReads = 3
)

var (
	errSessionChanged   = errors.New("sessionsearch: session text was removed during its read")
	errIndexUnavailable = errors.New("sessionsearch: search database is not open")
)

// timing holds the delays, so that a test does not wait for the production values.
type timing struct {
	join          time.Duration
	running       time.Duration
	pause         time.Duration
	retry         time.Duration
	removeTimeout time.Duration
}

// Option changes an Indexer before it starts.
type Option func(*Indexer)

// WithLogger selects the logger. Log lines have session IDs and codes, and never text.
func WithLogger(logger *slog.Logger) Option {
	return func(x *Indexer) {
		if logger != nil {
			x.logger = logger
		}
	}
}

// WithMemoryRebuild restores memory from Markdown each time the search database opens.
func WithMemoryRebuild(rebuild func(context.Context) error) Option {
	return func(x *Indexer) { x.rebuildMemory = rebuild }
}

// Indexer owns the session search tables. One worker writes the pages that a small number
// of goroutines read. The other methods record work for it, because session code calls them while it
// holds its own locks.
type Indexer struct {
	rebuildMemory func(context.Context) error
	path          string
	catalog       Catalog
	transcripts   Transcripts
	events        Events
	logger        *slog.Logger
	timing        timing
	wake          chan struct{}
	// pages has the finished reads.
	pages chan *activeRead

	lifecycle sync.Mutex
	cancel    context.CancelFunc
	done      chan struct{}

	// journal orders the writes of the hidden session file.
	journal sync.Mutex

	// mu protects the fields below. No holder waits for a file, a database or a session.
	mu    sync.Mutex
	store *searchdb.Store
	marks schedule
	// held sessions lost their text and wait for the change that removed it. A deleted session stays
	// here until the process ends, which costs less than a check against each deletion path.
	held map[string]struct{}
	// hidden sessions still have removed text in the database.
	hidden map[string]struct{}
	// unverified sessions changed while no indexer watched them.
	unverified map[string]struct{}
	// revision counts the removals, and removals has the last one of each session.
	revision uint64
	removals map[string]uint64
	attempts map[string]int
	// reading has one entry for each read that runs or waits in pages. Only the worker changes it.
	reading   map[string]*activeRead
	compared  bool
	build     *build
	reset     string
	lastReset time.Time
	retryAt   time.Time
	scrubAt   time.Time
	failing   bool
	lastError string
}

// New prepares an indexer for the database at path. It reads the hidden session file, so that Remove
// and Serves are correct before Start.
func New(path string, catalog Catalog, transcripts Transcripts, events Events, options ...Option) *Indexer {
	x := &Indexer{
		path: path, catalog: catalog, transcripts: transcripts, events: events, logger: slog.Default(),
		timing: timing{
			join: markJoinDelay, running: runningTurnInterval, pause: buildPause,
			retry: retryDelay, removeTimeout: removeTimeout,
		},
		wake: make(chan struct{}, 1), pages: make(chan *activeRead, liveReads+1), held: make(map[string]struct{}),
		unverified: make(map[string]struct{}), removals: make(map[string]uint64), attempts: make(map[string]int),
		reading: make(map[string]*activeRead),
	}
	for _, option := range options {
		if option != nil {
			option(x)
		}
	}
	x.marks = newSchedule(x.timing.join, x.timing.running)
	hidden, err := readHidden(path)
	if err != nil {
		// The file does not tell which sessions have removed text, so no row is safe to serve.
		x.logger.Warn("session search: hidden session file is not readable", "error", err)
		x.reset = searchdb.ResetDamaged
	}
	x.hidden = hidden
	return x
}

// Start runs the worker until Close. It never waits for the database.
func (x *Indexer) Start(ctx context.Context) {
	x.lifecycle.Lock()
	defer x.lifecycle.Unlock()
	if x.done != nil {
		return
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	x.cancel, x.done = cancel, make(chan struct{})
	go x.run(runCtx, x.done)
}

// Close stops the worker and waits until it saved the marks and closed the database.
func (x *Indexer) Close(ctx context.Context) error {
	x.lifecycle.Lock()
	cancel, done := x.cancel, x.done
	x.lifecycle.Unlock()
	if done == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("sessionsearch: stop indexer: %w", ctx.Err())
	}
}

// MarkPending plans a read of a changed session. It only records the work, so callers can hold
// session locks.
func (x *Indexer) MarkPending(_ context.Context, sessionID string) {
	if sessionID == "" {
		return
	}
	x.mu.Lock()
	if _, held := x.held[sessionID]; held {
		// The source text went away between the removal and this mark.
		delete(x.held, sessionID)
		x.removedLocked(sessionID)
	}
	x.marks.mark(sessionID, time.Now())
	x.mu.Unlock()
	x.signal()
}

// Remove deletes the indexed text of a session before its source text goes away. The worker does not
// read the session again before the next MarkPending. When the database refuses the removal in a short
// time, Remove hides the session until the worker repairs it. An error tells that this mark is only
// in memory.
func (x *Indexer) Remove(_ context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	store, direct := x.hold(sessionID)
	err := errIndexUnavailable
	if direct {
		// The context of the caller can be canceled, and it carries write fences of another database.
		removeCtx, cancel := context.WithTimeout(context.Background(), x.timing.removeTimeout)
		err = store.Remove(removeCtx, sessionID)
		cancel()
	}
	if err == nil {
		x.removed(sessionID)
		x.scrubRemoval(store)
		return nil
	}
	hideErr := x.hide(sessionID)
	x.removed(sessionID)
	x.noteDamage(err)
	x.signal()
	x.logger.Warn("session search: removal waits for repair", "session_id", sessionID, "error", err)
	if hideErr != nil {
		return errors.Join(err, hideErr)
	}
	return nil
}

// hold stops reads of the session, and tells if a direct removal is useful. While one session waits
// for repair, a direct removal would only make each caller wait for the same fault.
func (x *Indexer) hold(sessionID string) (*searchdb.Store, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.held[sessionID] = struct{}{}
	x.marks.forget(sessionID)
	delete(x.attempts, sessionID)
	if x.build != nil {
		// The session can stay with other text, so the build must see it again.
		x.build.open[sessionID] = struct{}{}
	}
	if read := x.reading[sessionID]; read != nil {
		read.stale = true
	}
	return x.store, x.store != nil && len(x.hidden) == 0
}

func (x *Indexer) hide(sessionID string) error {
	return x.updateHidden(func() { x.hidden[sessionID] = struct{}{} })
}

// updateHidden changes the memory first, so that Serves is correct also when the file write fails.
func (x *Indexer) updateHidden(change func()) error {
	x.journal.Lock()
	defer x.journal.Unlock()
	x.mu.Lock()
	change()
	sessionIDs := slices.Sorted(maps.Keys(x.hidden))
	x.mu.Unlock()
	return writeHidden(x.path, sessionIDs)
}

// Serves reports whether search can show the rows of a session.
func (x *Indexer) Serves(sessionID string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.servesLocked(sessionID)
}

func (x *Indexer) servesLocked(sessionID string) bool {
	if x.store == nil || !x.compared || x.reset != "" {
		return false
	}
	_, hidden := x.hidden[sessionID]
	_, unverified := x.unverified[sessionID]
	return !hidden && !unverified
}

// scrubRemoval cleans the WAL before the removal reports success. A reader can block it, and then the
// worker cleans later. The other removals of the same time leave their request to the worker, so
// that each one does not wait for the same reader.
func (x *Indexer) scrubRemoval(store *searchdb.Store) {
	x.mu.Lock()
	blocked := x.scrubAt.After(time.Now())
	x.mu.Unlock()
	if !blocked {
		x.tryScrub(context.Background(), store)
	}
	x.signal()
}

func (x *Indexer) requestScrub() {
	x.mu.Lock()
	if x.scrubAt.IsZero() {
		x.scrubAt = time.Now()
	}
	x.mu.Unlock()
	x.signal()
}

// noteDamage asks for a new file when err shows that this one cannot serve.
func (x *Indexer) noteDamage(err error) {
	reason := searchdb.ResetReason(err)
	if reason == "" {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.reset == "" {
		x.reset = reason
	}
}

func (x *Indexer) signal() {
	select {
	case x.wake <- struct{}{}:
	default:
	}
}

// MemoryIndex returns the current derived store. A reset can retire it at any time.
func (x *Indexer) MemoryIndex() *searchdb.Store {
	if x == nil {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.reset != "" || x.failing {
		return nil
	}
	return x.store
}
