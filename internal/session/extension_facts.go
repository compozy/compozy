package session

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// ExtensionSessionTurn describes the latest actual prompt turn of a session.
type ExtensionSessionTurn struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

const (
	extensionTurnRunning       = "running"
	extensionTurnCompleted     = "completed"
	extensionTurnFailed        = "failed"
	extensionTurnCacheMaxEntry = 4096
)

type cachedExtensionTurn struct {
	metaFile metaFileIdentity
	dbFile   metaFileIdentity
	hasWAL   bool
	walFile  metaFileIdentity
	hasTurn  bool
	turn     ExtensionSessionTurn
	elem     *list.Element
}

type extensionSessionEventReader interface {
	Events(context.Context, string, store.EventQuery) ([]store.SessionEvent, error)
}

type extensionSessionTurnReader interface {
	ExtensionSessionTurn(context.Context, *Info) (*ExtensionSessionTurn, error)
}

// ReadExtensionSessionTurn derives the turn from canonical input and terminal events.
func ReadExtensionSessionTurn(
	ctx context.Context, reader extensionSessionEventReader, info *Info,
) (*ExtensionSessionTurn, error) {
	if info.ActiveTurnID != "" && info.State == StateActive {
		return &ExtensionSessionTurn{ID: info.ActiveTurnID, State: extensionTurnRunning}, nil
	}
	if fast, ok := reader.(extensionSessionTurnReader); ok {
		return fast.ExtensionSessionTurn(ctx, info)
	}
	input, err := reader.Events(ctx, info.ID, store.EventQuery{
		Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry}, Limit: 1,
	})
	if err != nil || len(input) == 0 || input[0].TurnID == "" {
		return nil, err
	}
	return resolveExtensionTurnTerminal(
		ctx,
		info.ID,
		input[0].TurnID,
		func(q store.EventQuery) ([]store.SessionEvent, error) {
			return reader.Events(ctx, info.ID, q)
		},
	)
}

// ExtensionSessionTurn reads the latest prompt turn using one recorder open and an
// LRU-bounded file-stat-validated cache for settled stored sessions.
func (m *Manager) ExtensionSessionTurn(ctx context.Context, info *Info) (*ExtensionSessionTurn, error) {
	if info == nil {
		return nil, nil
	}
	if info.ActiveTurnID != "" && info.State == StateActive {
		return &ExtensionSessionTurn{ID: info.ActiveTurnID, State: extensionTurnRunning}, nil
	}
	if ctx == nil {
		return nil, errors.New("session: query context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(info.ID)
	canCache := !m.queryStoreExplicit && target != "" && !m.sessionLiveOrFinalizing(target)
	var preFiles sessionTurnFileStamp
	var hasPreFiles bool
	var generation uint64
	if canCache {
		if normID, idErr := normalizeStoredSessionID(target); idErr == nil {
			sessionDir := filepath.Join(m.homePaths.SessionsDir, normID)
			preFiles, hasPreFiles = statSessionTurnFiles(sessionDir)
			if hasPreFiles {
				turn, hit, gen := m.lookupExtensionTurnCache(normID, preFiles)
				if hit {
					return turn, nil
				}
				generation = gen
			}
		} else {
			canCache = false
		}
	}

	turn, settled, err := m.readExtensionTurn(ctx, target)
	if err != nil {
		return nil, err
	}
	if settled && canCache && hasPreFiles && !m.sessionLiveOrFinalizing(target) {
		if normID, idErr := normalizeStoredSessionID(target); idErr == nil {
			sessionDir := filepath.Join(m.homePaths.SessionsDir, normID)
			postFiles, hasPostFiles := statSessionTurnFiles(sessionDir)
			if hasPostFiles && preFiles.equal(postFiles) {
				m.storeExtensionTurnCache(normID, generation, preFiles, turn)
			}
		}
	}
	return turn, nil
}

// readExtensionTurn reports a refused turn as running while CompozyOS sends its input again. After the attempt
// limit or a paused reopen, only a person can continue, so the turn keeps its recorded state. settled is false
// while the session has a wait row, because that row changes without a change of the session files.
func (m *Manager) readExtensionTurn(
	ctx context.Context, target string,
) (turn *ExtensionSessionTurn, settled bool, err error) {
	turn, err = m.readExtensionTurnSingleOpen(ctx, target)
	if err != nil || turn == nil || m.inputQueue == nil {
		return turn, err == nil, err
	}
	// A dispatch that fails puts the wait row behind a turn that did not start, so follow the chain.
	answer, err := m.messageAnswerTurn(ctx, target, turn.ID, "", nil)
	if err != nil {
		return nil, false, err
	}
	if answer.waiting {
		turn.State = extensionTurnRunning
		return turn, false, nil
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, target)
	if err != nil {
		return nil, false, fmt.Errorf("session: read quota waits of turn %q: %w", turn.ID, err)
	}
	return turn, len(waits) == 0, nil
}

func (m *Manager) readExtensionTurnSingleOpen(ctx context.Context, target string) (*ExtensionSessionTurn, error) {
	var err error
	for attempt := range 2 {
		recorder, cleanup, openErr := m.openQueryRecorder(ctx, target)
		if openErr != nil {
			return nil, openErr
		}
		var turn *ExtensionSessionTurn
		turn, err = m.queryExtensionTurnFromRecorder(ctx, target, recorder)
		cleanupErr := cleanup()
		if err == nil {
			if cleanupErr != nil {
				return nil, cleanupErr
			}
			return turn, nil
		}
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
		if errors.Is(err, store.ErrClosed) && attempt == 0 {
			if _, waitErr := m.waitForSessionFinalization(ctx, target); waitErr != nil {
				return nil, fmt.Errorf(
					"session: wait for finalization for %q after closed recorder: %w",
					target,
					waitErr,
				)
			}
			continue
		}
		return nil, fmt.Errorf("session: query events for %q: %w", target, err)
	}
	return nil, fmt.Errorf("session: query events for %q: %w", target, err)
}

func (m *Manager) queryExtensionTurnFromRecorder(
	ctx context.Context, sessionID string, recorder EventReadCloser,
) (*ExtensionSessionTurn, error) {
	input, err := recorder.QueryEventMetadata(ctx, store.EventQuery{
		Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry}, Limit: 1,
	})
	if err != nil || len(input) == 0 || input[0].TurnID == "" {
		return nil, err
	}
	// A quota replay is an actual prompt turn, but it records no input event.
	terminal, err := recorder.QueryEventMetadata(ctx, store.EventQuery{
		Types:        []string{acp.EventTypeDone, acp.EventTypeError},
		TopLevelOnly: true, SequenceFloor: input[0].Sequence, Limit: 1,
	})
	if err != nil {
		return nil, err
	}
	terminalTurnID := ""
	if len(terminal) > 0 {
		terminalTurnID = terminal[0].TurnID
	}
	turnID, err := m.latestReplayTurn(ctx, sessionID, input[0].TurnID, terminalTurnID)
	if err != nil {
		return nil, err
	}
	query := func(q store.EventQuery) ([]store.SessionEvent, error) {
		return recorder.Query(ctx, q)
	}
	turn, err := resolveExtensionTurnTerminal(ctx, sessionID, turnID, query)
	if err != nil {
		return nil, err
	}
	if err := m.applyExtensionAttemptLimit(ctx, sessionID, turn, query); err != nil {
		return nil, err
	}
	return turn, nil
}

func resolveExtensionTurnTerminal(
	_ context.Context,
	_ string,
	turnID string,
	query func(store.EventQuery) ([]store.SessionEvent, error),
) (*ExtensionSessionTurn, error) {
	turn := &ExtensionSessionTurn{ID: turnID, State: extensionTurnFailed}
	rows, err := query(store.EventQuery{
		TurnID: turn.ID, Types: []string{acp.EventTypeDone, acp.EventTypeError}, TopLevelOnly: true, Limit: 1,
	})
	if err != nil || len(rows) == 0 || rows[0].Type == acp.EventTypeError {
		return turn, err
	}
	event, err := transcript.UnmarshalAgentEvent(rows[0].Content)
	if err != nil {
		return nil, err
	}
	turn.State = extensionTurnCompleted
	if event.PromptStopReason == acp.PromptStopReasonCancelled {
		turn.State = "canceled"
	}
	return turn, nil
}

type sessionTurnFileStamp struct {
	metaFile metaFileIdentity
	dbFile   metaFileIdentity
	hasWAL   bool
	walFile  metaFileIdentity
}

func (s sessionTurnFileStamp) equal(other sessionTurnFileStamp) bool {
	return s.metaFile.equal(other.metaFile) &&
		s.dbFile.equal(other.dbFile) &&
		s.hasWAL == other.hasWAL &&
		(!s.hasWAL || s.walFile.equal(other.walFile))
}

func statSessionTurnFiles(sessionDir string) (sessionTurnFileStamp, bool) {
	metaFile, err := statMetaFileIdentity(store.SessionMetaFile(sessionDir))
	if err != nil {
		return sessionTurnFileStamp{}, false
	}
	dbPath := store.SessionDBFile(sessionDir)
	dbFile, err := statMetaFileIdentity(dbPath)
	if err != nil {
		return sessionTurnFileStamp{}, false
	}
	stamp := sessionTurnFileStamp{
		metaFile: metaFile,
		dbFile:   dbFile,
	}
	if walFile, walErr := statMetaFileIdentity(dbPath + "-wal"); walErr == nil && walFile.size > 0 {
		stamp.walFile = walFile
		stamp.hasWAL = true
	}
	return stamp, true
}

func (m *Manager) sessionLiveOrFinalizing(id string) bool {
	m.mu.RLock()
	_, active := m.sessions[id]
	_, pending := m.pending[id]
	_, finalizing := m.finalizing[id]
	m.mu.RUnlock()
	return active || pending || finalizing
}

func (m *Manager) lookupExtensionTurnCache(
	id string, files sessionTurnFileStamp,
) (*ExtensionSessionTurn, bool, uint64) {
	m.extensionTurnCacheMu.Lock()
	defer m.extensionTurnCacheMu.Unlock()
	gen := m.extensionTurnCacheGen
	cached, found := m.extensionTurnCache[id]
	if !found {
		return nil, false, gen
	}
	cachedStamp := sessionTurnFileStamp{
		metaFile: cached.metaFile,
		dbFile:   cached.dbFile,
		hasWAL:   cached.hasWAL,
		walFile:  cached.walFile,
	}
	if cachedStamp.equal(files) {
		if cached.elem != nil && m.extensionTurnCacheOrder != nil {
			m.extensionTurnCacheOrder.MoveToFront(cached.elem)
		}
		if !cached.hasTurn {
			return nil, true, gen
		}
		copyTurn := cached.turn
		return &copyTurn, true, gen
	}
	m.deleteExtensionTurnLocked(id)
	return nil, false, gen
}

func (m *Manager) storeExtensionTurnCache(
	id string, generation uint64, files sessionTurnFileStamp, turn *ExtensionSessionTurn,
) {
	m.extensionTurnCacheMu.Lock()
	defer m.extensionTurnCacheMu.Unlock()
	if m.extensionTurnCacheGen != generation {
		return
	}
	if m.extensionTurnCache == nil {
		m.extensionTurnCache = make(map[string]cachedExtensionTurn)
	}
	if m.extensionTurnCacheOrder == nil {
		m.extensionTurnCacheOrder = list.New()
	}
	entry := cachedExtensionTurn{
		metaFile: files.metaFile,
		dbFile:   files.dbFile,
		hasWAL:   files.hasWAL,
		walFile:  files.walFile,
	}
	if turn != nil {
		entry.hasTurn = true
		entry.turn = *turn
	}
	if existing, ok := m.extensionTurnCache[id]; ok {
		entry.elem = existing.elem
		if entry.elem != nil {
			m.extensionTurnCacheOrder.MoveToFront(entry.elem)
		} else {
			entry.elem = m.extensionTurnCacheOrder.PushFront(id)
		}
		m.extensionTurnCache[id] = entry
		return
	}
	entry.elem = m.extensionTurnCacheOrder.PushFront(id)
	m.extensionTurnCache[id] = entry
	for len(m.extensionTurnCache) > extensionTurnCacheMaxEntry {
		oldest := m.extensionTurnCacheOrder.Back()
		if oldest == nil {
			break
		}
		m.extensionTurnCacheOrder.Remove(oldest)
		if key, ok := oldest.Value.(string); ok {
			delete(m.extensionTurnCache, key)
		}
	}
}

func (m *Manager) deleteExtensionTurnLocked(id string) {
	if cached, ok := m.extensionTurnCache[id]; ok {
		if cached.elem != nil && m.extensionTurnCacheOrder != nil {
			m.extensionTurnCacheOrder.Remove(cached.elem)
		}
		delete(m.extensionTurnCache, id)
	}
}

func (m *Manager) forgetExtensionTurn(id string) {
	m.extensionTurnCacheMu.Lock()
	m.extensionTurnCacheGen++
	m.deleteExtensionTurnLocked(id)
	m.extensionTurnCacheMu.Unlock()
}

// SetExtensionSessionCatalogObserver installs the daemon-owned observer for provider notices.
func (m *Manager) SetExtensionSessionCatalogObserver(observe func(CatalogEvent)) {
	m.catalogEventsMu.Lock()
	defer m.catalogEventsMu.Unlock()
	observers := make([]catalogObserver, 0, len(m.catalogObservers)+1)
	for _, observer := range m.catalogObservers {
		if !observer.extension {
			observers = append(observers, observer)
		}
	}
	if observe != nil {
		observers = append(observers, catalogObserver{extension: true, notify: observe})
	}
	m.catalogObservers = observers
}

// ExtensionSessionInfo reads a session snapshot with annotation ownership and archive state.
func (m *Manager) ExtensionSessionInfo(ctx context.Context, id string) (*Info, error) {
	info, err := m.StoredStatusWithoutInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := m.overlaySessionAnnotations(ctx, []*Info{info}); err != nil {
		return nil, err
	}
	return info, nil
}

func (m *Manager) deletedExtensionSessionInfo(ctx context.Context, info *Info) *Info {
	m.catalogEventsMu.Lock()
	configured := false
	for _, observer := range m.catalogObservers {
		if observer.extension {
			configured = true
			break
		}
	}
	m.catalogEventsMu.Unlock()
	if !configured {
		return info
	}
	snapshot := *info
	if err := m.overlaySessionAnnotations(ctx, []*Info{&snapshot}); err != nil || snapshot.Annotation == nil {
		return info
	}
	turn, err := ReadExtensionSessionTurn(ctx, m, &snapshot)
	if err != nil {
		m.logger.DebugContext(ctx, "session: read latest turn for extension deletion notice", "error", err)
	}
	snapshot.DeletedTurn = turn
	return &snapshot
}
