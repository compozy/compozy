package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/transcript"
)

const sessionSearchEventTimeout = 5 * time.Second

// sessionSearchCatalog reads the session list from the global database.
type sessionSearchCatalog interface {
	SessionUpdateTimes(ctx context.Context) ([]store.SessionUpdateTime, error)
	SessionExists(ctx context.Context, sessionID string) (bool, error)
	CountSessions(ctx context.Context) (int64, error)
}

// sessionSearchManager is the part of the session manager that the text search needs.
type sessionSearchManager interface {
	SetSearchIndexNotifier(notifier session.SearchIndexNotifier)
	TranscriptFinished(
		ctx context.Context, id string, query transcript.FinishedQuery,
	) (transcript.FinishedPage, error)
	IsPrompting(id string) bool
}

var (
	_ session.SearchIndexNotifier     = (*sessionsearch.Indexer)(nil)
	_ core.SessionSearchIndexService  = (*sessionsearch.Indexer)(nil)
	_ sessionSearchManager            = (*session.Manager)(nil)
	_ sessionsearch.Catalog           = sessionSearchCatalogReader{}
	_ sessionsearch.Transcripts       = sessionSearchTranscripts{}
	_ sessionsearch.Events            = sessionSearchEvents{}
	_ sessionSearchEventSummaryWriter = Registry(nil)
)

// bootSessionSearch connects the index before a session can change, so that no removal is lost. The
// file opens later on the worker: a search failure never stops the daemon.
func (d *Daemon) bootSessionSearch(state *bootState, cleanup *bootCleanup) {
	manager, ok := state.sessions.(sessionSearchManager)
	if !ok {
		return
	}
	catalog, ok := state.registry.(sessionSearchCatalog)
	if !ok || d.homePaths.DatabaseFile == "" {
		return
	}
	state.sessionSearch = sessionsearch.New(
		searchdb.Path(d.homePaths.DatabaseFile),
		sessionSearchCatalogReader{catalog: catalog},
		sessionSearchTranscripts{manager: manager},
		sessionSearchEvents{writer: state.registry, logger: state.logger, now: d.now},
		sessionsearch.WithLogger(state.logger),
		sessionsearch.WithMemoryRebuild(func(ctx context.Context) error {
			if state.agentMemory == nil {
				return nil
			}
			return state.agentMemory.Sweep(ctx, time.Now())
		}),
	)
	if state.agentMemory != nil {
		state.agentMemory.BindIndex(state.sessionSearch.MemoryIndex)
	}
	manager.SetSearchIndexNotifier(state.sessionSearch)
	cleanup.add(state.sessionSearch.Close)
	state.deps.SessionSearchIndex = state.sessionSearch
}

func startSessionSearch(ctx context.Context, state *bootState) {
	if state.sessionSearch != nil {
		state.sessionSearch.Start(ctx)
	}
}

type sessionSearchCatalogReader struct {
	catalog sessionSearchCatalog
}

func (r sessionSearchCatalogReader) SearchIndexSessions(
	ctx context.Context,
) ([]sessionsearch.CatalogSession, error) {
	rows, err := r.catalog.SessionUpdateTimes(ctx)
	if err != nil {
		return nil, err
	}
	sessions := make([]sessionsearch.CatalogSession, len(rows))
	for index, row := range rows {
		sessions[index] = sessionsearch.CatalogSession{ID: row.ID, UpdatedAt: row.UpdatedAt}
	}
	return sessions, nil
}

func (r sessionSearchCatalogReader) SearchIndexSessionExists(ctx context.Context, sessionID string) (bool, error) {
	return r.catalog.SessionExists(ctx, sessionID)
}

func (r sessionSearchCatalogReader) CountSearchIndexSessions(ctx context.Context) (int64, error) {
	return r.catalog.CountSessions(ctx)
}

type sessionSearchTranscripts struct {
	manager sessionSearchManager
}

// TranscriptFinished translates a session without a database file, which is not a failure.
func (t sessionSearchTranscripts) TranscriptFinished(
	ctx context.Context, sessionID string, query transcript.FinishedQuery,
) (transcript.FinishedPage, error) {
	page, err := t.manager.TranscriptFinished(ctx, sessionID, query)
	if errors.Is(err, session.ErrSessionNotFound) {
		return transcript.FinishedPage{}, fmt.Errorf("%w: %s", sessionsearch.ErrNoTranscript, sessionID)
	}
	return page, err
}

func (t sessionSearchTranscripts) IsPrompting(sessionID string) bool {
	return t.manager.IsPrompting(sessionID)
}

type sessionSearchEventSummaryWriter interface {
	WriteEventSummary(ctx context.Context, summary store.EventSummary) error
}

// sessionSearchEvents stores index changes in the event ledger. A lost event only loses history.
type sessionSearchEvents struct {
	writer sessionSearchEventSummaryWriter
	logger *slog.Logger
	now    func() time.Time
}

type sessionSearchResetPayload struct {
	Reason string `json:"reason"`
}

type sessionSearchReadyPayload struct {
	Sessions   int64 `json:"sessions"`
	Failed     int64 `json:"failed"`
	DurationMS int64 `json:"duration_ms"`
}

func (e sessionSearchEvents) SearchIndexReset(ctx context.Context, reason string) {
	e.write(ctx, eventspkg.SessionSearchIndexReset, sessionSearchResetPayload{Reason: reason})
}

func (e sessionSearchEvents) SearchIndexReady(ctx context.Context, result sessionsearch.BuildResult) {
	e.write(ctx, eventspkg.SessionSearchIndexReady, sessionSearchReadyPayload{
		Sessions: result.Sessions, Failed: result.Failed, DurationMS: result.Duration.Milliseconds(),
	})
}

func (e sessionSearchEvents) write(ctx context.Context, name string, content any) {
	payload, err := json.Marshal(content)
	if err != nil {
		e.logger.Warn("session search: encode event", "event", name, "error", err)
		return
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sessionSearchEventTimeout)
	defer cancel()
	if err := e.writer.WriteEventSummary(writeCtx, daemonEventSummary(store.EventSummary{
		ProfileID: store.DefaultProfileID, Type: name, Outcome: string(eventspkg.OutcomeFor(name)),
		Summary: name, Timestamp: e.now(),
	}, payload)); err != nil {
		e.logger.Warn("session search: write event", "event", name, "error", err)
	}
}
