package sessionrows

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/compozy/compozy/internal/store"
)

type Loader interface {
	LoadSessionRows(ctx context.Context, pinned func() (Change, bool)) (Rows, error)
}

type Rows struct {
	Sessions      []store.SessionCatalogRow
	InstanceMains []store.SessionInstanceMain
	Replacements  []store.SessionReplacementEdge
	Receipts      []store.SessionDeletedDerivation
}

type Fallback interface {
	store.SessionCatalogPager
	store.SessionCatalogFacetReader
	store.SessionCatalogAncestorReader
}

type Store struct {
	tracker  *Tracker
	loader   Loader
	fallback Fallback
	now      func() time.Time
	current  atomic.Pointer[snapshot]
	started  atomic.Bool
	loading  chan struct{}
}

var _ Fallback = (*Store)(nil)

type snapshot struct {
	Sessions      []*store.SessionCatalogRow
	InstanceMains []store.SessionInstanceMain
	Replacements  []store.SessionReplacementEdge
	Receipts      []store.SessionDeletedDerivation
	byID          map[string]*store.SessionCatalogRow
	index         snapshotIndex
	revision      Revision
	bytes         int64
}

func New(tracker *Tracker, loader Loader, fallback Fallback, clock ...func() time.Time) *Store {
	s := &Store{tracker: tracker, loader: loader, fallback: fallback, now: time.Now, loading: make(chan struct{}, 1)}
	if len(clock) != 0 && clock[0] != nil {
		s.now = clock[0]
	}
	return s
}

func (s *Store) Supports(q store.SessionCatalogPageQuery) bool {
	return !q.Labels.Enabled() && strings.TrimSpace(q.Sort) != "label" &&
		q.AnnotationFilter == nil && strings.TrimSpace(q.Search) == ""
}

func (s *Store) SessionRowsMemory() (count, bytes int64) {
	if current := s.current.Load(); current != nil {
		return int64(len(current.Sessions)), current.bytes
	}
	return 0, 0
}

const loadFailed = "session_rows.load_failed"

func (s *Store) RunSessionRows(ctx context.Context, logger *slog.Logger) {
	defer s.started.Store(false)
	if err := s.Warm(ctx); err != nil && ctx.Err() == nil {
		logger.WarnContext(ctx, loadFailed, "error", err)
	}
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.refresh(ctx, true); err != nil && ctx.Err() == nil {
				logger.WarnContext(ctx, loadFailed, "error", err)
			}
		}
	}
}

func (s *Store) Warm(ctx context.Context) error {
	_, err := s.refresh(ctx, false)
	s.started.Store(true)
	return err
}

func (s *Store) snapshot(ctx context.Context) (*snapshot, bool) {
	if ctx == nil || ctx.Err() != nil || !s.started.Load() {
		return nil, false
	}
	saved := s.current.Load()
	if revision, stable := s.tracker.Stable(); stable && saved != nil && saved.revision == revision {
		return saved, true
	}
	result, err := s.refresh(ctx, false)
	if err != nil && ctx.Err() == nil && !errors.Is(err, errRevisionMoved) {
		slog.WarnContext(ctx, loadFailed, "error", err)
	}
	return result, err == nil
}

var errRevisionMoved = errors.New("sessionrows: commit changed the revision")

func (s *Store) refresh(ctx context.Context, compare bool) (*snapshot, error) {
	select {
	case s.loading <- struct{}{}:
		defer func() { <-s.loading }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	for range 3 {
		saved := s.current.Load()
		revision, stable := s.tracker.Stable()
		if !stable {
			continue
		}
		matches := saved != nil && saved.revision == revision
		if matches && !compare {
			return saved, nil
		}
		next, err := s.load(ctx, saved, revision, matches && compare)
		if errors.Is(err, errRevisionMoved) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if compare && matches {
			if count := drift(saved, next); count > 0 {
				slog.WarnContext(ctx, "session_rows.drift", "count", count)
			}
		}
		s.current.Store(next)
		// Keep a complete pinned state as the base of the next delta, even if a later commit finished.
		if current, ok := s.tracker.Stable(); ok && current == revision && (!compare || matches || saved == nil) {
			return next, nil
		}
	}
	return nil, errRevisionMoved
}

func (s *Store) load(ctx context.Context, saved *snapshot, revision Revision, compare bool) (*snapshot, error) {
	var change Change
	var pinned bool
	var from Revision
	if saved != nil {
		from = saved.revision
	}
	rows, err := s.loader.LoadSessionRows(ctx, func() (Change, bool) {
		change, pinned = s.tracker.takeSince(revision, from)
		if saved == nil || compare {
			change.All = true
		}
		return change, pinned
	})
	if err != nil {
		if pinned {
			s.tracker.restore(change, revision, from)
		}
		return nil, err
	}
	if !pinned {
		return nil, errRevisionMoved
	}
	return assemble(saved, rows, change, revision), nil
}

func assemble(saved *snapshot, rows Rows, change Change, revision Revision) *snapshot {
	next := &snapshot{
		InstanceMains: rows.InstanceMains,
		Replacements:  rows.Replacements,
		Receipts:      rows.Receipts,
		revision:      revision,
	}
	if change.All {
		next.byID = make(map[string]*store.SessionCatalogRow, len(rows.Sessions))
	} else {
		next.byID = maps.Clone(saved.byID)
		for _, id := range change.SessionIDs {
			delete(next.byID, id)
		}
		if len(change.WorktreeIDs) > 0 {
			changed := make(map[string]bool, len(change.WorktreeIDs))
			for _, id := range change.WorktreeIDs {
				changed[id] = true
			}
			for id, row := range next.byID {
				if changed[row.WorktreeID] {
					delete(next.byID, id)
				}
			}
		}
	}
	for i := range rows.Sessions {
		// Each row owns its allocation, so one unchanged row never retains an old result set.
		row := new(rows.Sessions[i])
		next.byID[row.ID] = row
	}
	next.Sessions = make([]*store.SessionCatalogRow, 0, len(next.byID))
	for _, row := range next.byID {
		next.Sessions = append(next.Sessions, row)
		next.bytes += estimateBytes(row)
	}
	next.bytes += int64(len(next.InstanceMains))*int64(unsafe.Sizeof(store.SessionInstanceMain{})) +
		int64(len(next.Replacements))*int64(unsafe.Sizeof(store.SessionReplacementEdge{})) +
		int64(len(next.Receipts))*int64(unsafe.Sizeof(store.SessionDeletedDerivation{}))
	next.index = buildIndex(next)
	return next
}

// Count the inline rows, string payloads and repository lists without serializing a snapshot on each refresh.
func estimateBytes(r *store.SessionCatalogRow) int64 {
	const rowSize = int64(unsafe.Sizeof(store.SessionCatalogRow{}))
	size := len(r.ID) + len(r.ProfileID) + len(r.WorkspaceID) + len(r.Name) + len(r.WorktreeID)
	size += len(r.AgentName) + len(r.Provider) + len(r.Model) + len(r.ReasoningEffort) + len(r.State)
	size += len(r.StopDetail) + len(r.RuntimeFailure) + len(r.InitiatorID) + len(r.InitiatorKind)
	size += len(r.ParentID) + len(r.RootID) + len(r.Branch) + len(r.Badge) + len(r.FolderID)
	if r.Lineage != nil {
		size += int(unsafe.Sizeof(*r.Lineage))
		if raw, err := r.Lineage.PermissionPolicy.Encoded(); err == nil {
			size += len(raw)
		}
	}
	if r.Attention != nil {
		size += int(unsafe.Sizeof(*r.Attention))
	}
	if r.Failure != nil {
		size += int(unsafe.Sizeof(*r.Failure)) + len(r.Failure.Summary) + len(r.Failure.CrashBundlePath)
	}
	if r.Liveness != nil {
		size += int(unsafe.Sizeof(*r.Liveness))
	}
	for _, repos := range [][]string{r.OpenPRRepos, r.OpenLinkRepos} {
		for _, repo := range repos {
			size += len(repo) + int(unsafe.Sizeof(repo))
		}
	}
	return rowSize + int64(size)
}

func drift(a, b *snapshot) int {
	n := 0
	for id, row := range a.byID {
		// The ten-minute audit compares nested optional values. Keep reflection outside the read path.
		if !reflect.DeepEqual(row, b.byID[id]) {
			n++
		}
	}
	for id := range b.byID {
		if a.byID[id] == nil {
			n++
		}
	}
	if !slices.Equal(a.InstanceMains, b.InstanceMains) {
		n++
	}
	if !slices.Equal(a.Replacements, b.Replacements) {
		n++
	}
	if !slices.Equal(a.Receipts, b.Receipts) {
		n++
	}
	return n
}
