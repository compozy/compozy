package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
)

const (
	defaultWriteBufferSize = 256
	defaultDrainTimeout    = 5 * time.Second
)

const (
	sessionStateOpen int32 = iota
	sessionStateClosing
	sessionStateClosed
)

type sessionWriteRequest struct {
	ctx        context.Context
	kind       sessionWriteKind
	event      store.SessionEvent
	events     []store.SessionEvent
	usage      *store.TokenUsage
	hook       hookspkg.HookRunRecord
	archive    store.EventArchiveRequest
	rewind     *store.ConversationRewindRequest
	finalize   *rewindFinalization
	checkpoint *store.SessionCheckpoint
	prune      *checkpointPruneRequest
	baseline   *conversationRewindBaselineRefresh
	result     chan sessionWriteResult

	component *store.ComponentRecord
}

type sessionWriteResult struct {
	inserted bool
	event    store.SessionEvent
	events   []store.SessionEvent
	archive  store.EventArchiveResult
	rewind   store.ConversationRewindResult
	pruned   []store.SessionCheckpoint
	err      error

	component store.ComponentRecord
}

type sessionShutdownRequest struct {
	ctx    context.Context
	result chan error
}

// SessionDB owns a per-session SQLite database and its dedicated writer loop.
type SessionDB struct {
	db             *sql.DB
	readDB         *sql.DB
	checkpointDB   *sql.DB
	checkpointWake chan struct{}
	checkpointDone chan struct{}
	path           string
	owner          store.SessionDBOwner
	writeCh        chan sessionWriteRequest
	shutdownCh     chan sessionShutdownRequest
	writerDone     chan struct{}
	closeDone      chan struct{}
	closeErr       error // Published before closeDone closes.
	writerCtx      context.Context
	cancel         context.CancelFunc

	acceptMu sync.RWMutex
	state    atomic.Int32

	drainTimeout time.Duration
	now          func() time.Time

	// outlinePreviews is safe for concurrent outline readers.
	outlinePreviews outlinePreviewCache

	// transcriptFolds is touched only by the writer goroutine.
	transcriptFolds transcriptFoldCache
	// projectionEncoder is touched only by the writer goroutine.
	projectionEncoder projectionMessageEncoder
	// walTruncateBytes overrides the live WAL truncation bound when positive.
	walTruncateBytes atomic.Int64
	// walMaintenanceDelayOverride overrides the idle WAL maintenance delay, in nanoseconds, when positive.
	walMaintenanceDelayOverride atomic.Int64
}

var _ store.CheckpointRepository = (*SessionDB)(nil)
var _ store.EventRecorder = (*SessionDB)(nil)
var _ store.EventArchiver = (*SessionDB)(nil)
var _ store.ConversationRewinder = (*SessionDB)(nil)
var _ store.ConversationRewindBaselineRefresher = (*SessionDB)(nil)
var _ store.ConversationRewindReader = (*SessionDB)(nil)

// OpenSessionDB opens or creates the per-session events database at path.
func OpenSessionDB(ctx context.Context, owner store.SessionDBOwner, path string) (*SessionDB, error) {
	return OpenSessionDBWithComponentRecovery(ctx, owner, path, "")
}

// OpenSessionDBWithComponentRecovery finalizes claims left by an earlier daemon before opening for use.
func OpenSessionDBWithComponentRecovery(
	ctx context.Context, owner store.SessionDBOwner, path, lifetimeID string,
) (*SessionDB, error) {
	if ctx == nil {
		return nil, errors.New("store: open session database context is required")
	}
	normalizedOwner, err := owner.Normalize()
	if err != nil {
		return nil, err
	}

	db, err := openOwnedSessionSQLite(ctx, normalizedOwner, path)
	if err != nil {
		return nil, err
	}
	readDB, err := openGuardedSessionSQLite(ctx, normalizedOwner, path, true)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	readDB.SetMaxOpenConns(4)
	// A burst can use four readers. Keep at most one warm page cache after the burst.
	readDB.SetMaxIdleConns(1)
	readDB.SetConnMaxIdleTime(time.Minute)
	checkpointDB, err := openGuardedSessionSQLite(ctx, normalizedOwner, path, false)
	if err != nil {
		return nil, errors.Join(err, readDB.Close(), db.Close())
	}
	checkpointDB.SetMaxOpenConns(1)
	checkpointDB.SetMaxIdleConns(1)
	checkpointDB.SetConnMaxIdleTime(time.Minute)

	sessionDB := &SessionDB{
		db:             db,
		readDB:         readDB,
		checkpointDB:   checkpointDB,
		checkpointWake: make(chan struct{}, 1),
		checkpointDone: make(chan struct{}),
		path:           strings.TrimSpace(path),
		owner:          normalizedOwner,
		writeCh:        make(chan sessionWriteRequest, defaultWriteBufferSize),
		shutdownCh:     make(chan sessionShutdownRequest, 1),
		writerDone:     make(chan struct{}),
		closeDone:      make(chan struct{}),
		drainTimeout:   defaultDrainTimeout,
		now: func() time.Time {
			return time.Now().UTC()
		},
	}
	if lifetimeID != "" {
		if err := sessionDB.recoverComponentBlocks(ctx, lifetimeID); err != nil {
			return nil, errors.Join(err, checkpointDB.Close(), readDB.Close(), db.Close())
		}
	}
	sessionDB.writerCtx, sessionDB.cancel = context.WithCancel(context.Background())
	sessionDB.state.Store(sessionStateOpen)
	idle, stopIdle := store.WatchSQLiteIdle(sessionCacheIdle, db, readDB)
	go sessionDB.passiveCheckpointLoop(idle, stopIdle)

	go func() {
		defer close(sessionDB.writerDone)
		sessionDB.writerLoop()
	}()

	return sessionDB, nil
}

// Path reports the on-disk path for the database file.
func (s *SessionDB) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// SessionID reports the owning session identifier for the database.
func (s *SessionDB) SessionID() string {
	if s == nil {
		return ""
	}
	return s.owner.SessionID
}

// WorkspaceID reports the owning workspace identifier for the database.
func (s *SessionDB) WorkspaceID() string {
	if s == nil {
		return ""
	}
	return s.owner.WorkspaceID
}
