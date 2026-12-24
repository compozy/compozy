package sessionsearch

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/toolmeta"
)

// changedTargetScore is larger than any activity score, so a change always comes before a read.
const changedTargetScore = 1

// targetFilter selects the files or the commands that contain one of its needles.
type targetFilter struct {
	kind    searchdb.TargetKind
	needles []string
}

// query uses the full-text index only when it can find every needle. The other read takes the newest
// targets, and matches selects from them.
func (f *targetFilter) query(sessionIDs []string, period searchdb.Period) searchdb.TargetQuery {
	query := searchdb.TargetQuery{
		SessionIDs: sessionIDs, Kind: f.kind, Phrases: f.needles, Period: period, Limit: candidateLimit,
	}
	for _, needle := range f.needles {
		if utf8.RuneCountInString(needle) < phraseCharacters {
			query.Phrases, query.Limit = nil, newestLimit
		}
	}
	return query
}

func (f *targetFilter) matches(target string) bool {
	key := searchtext.MatchKey(target)
	return slices.ContainsFunc(f.needles, func(needle string) bool { return strings.Contains(key, needle) })
}

// withTargets keeps the sessions that used a file and a command of the filters in the period. It
// reports true when it did not read every target.
func (x *Indexer) withTargets(
	ctx context.Context, refs []SessionRef, filters []targetFilter, period searchdb.Period, result *Result,
) (kept []SessionRef, truncated bool, err error) {
	for index := range filters {
		sessions, more, err := x.targetSessions(ctx, refs, &filters[index], period)
		if err != nil {
			return nil, false, x.readFailed(ctx, result, err)
		}
		truncated = truncated || more
		refs = slices.DeleteFunc(refs, func(ref SessionRef) bool {
			_, used := sessions[ref.ID]
			return !used
		})
	}
	return refs, truncated, nil
}

func (x *Indexer) targetSessions(
	ctx context.Context, refs []SessionRef, filter *targetFilter, period searchdb.Period,
) (sessions map[string]struct{}, more bool, err error) {
	database, served := x.served(refs)
	if database == nil {
		return nil, false, nil
	}
	query := filter.query(served, period)
	if len(query.Phrases) > 0 {
		sessions, err = database.TargetSessions(ctx, query)
		return sessions, false, err
	}
	sessions = make(map[string]struct{})
	more, err = database.SearchTargets(ctx, query, func(found *searchdb.FoundTarget) {
		if filter.matches(found.Target) {
			sessions[found.SessionID] = struct{}{}
		}
	})
	return sessions, more, err
}

// searchTargets fills the group of files and commands. The dates select the uses.
func (x *Indexer) searchTargets(
	ctx context.Context, refs []SessionRef, filters *filterSet, limit int, result *Result, size *searchSize,
) error {
	// Only an agent uses a tool.
	if len(filters.authors) > 0 && !slices.Contains(filters.authors, searchdb.AuthorAgent) {
		return nil
	}
	truncated := false
	if len(filters.targets) > 1 {
		var err error
		if refs, truncated, err = x.withTargets(ctx, refs, filters.targets, filters.period, result); err != nil {
			return err
		}
	}
	database, served := x.served(refs)
	if database == nil {
		return nil
	}
	var targets []searchdb.FoundTarget
	for index := range filters.targets {
		filter := &filters.targets[index]
		more, err := database.SearchTargets(
			ctx, filter.query(served, filters.period), func(found *searchdb.FoundTarget) {
				size.candidates++
				if filter.matches(found.Target) {
					targets = append(targets, *found)
				}
			},
		)
		if err != nil {
			return x.readFailed(ctx, result, err)
		}
		truncated = truncated || more
	}
	// A clear or a rewind can hide a session while the query runs.
	hits := rankTargets(targets, x.servedRoots(refs), refsByID(refs))
	if len(hits) > limit {
		hits, truncated = hits[:limit], true
	}
	result.Targets, result.TargetsTruncated = hits, truncated
	return nil
}

// rankTargets makes one row for each top-level session, with its best file or command. roots has only
// the sessions that can appear.
func rankTargets(
	targets []searchdb.FoundTarget, roots map[string]string, refs map[string]*SessionRef,
) []TargetHit {
	type group struct {
		best  *searchdb.FoundTarget
		names map[string]struct{}
	}
	groups := make(map[string]*group)
	for index := range targets {
		target := &targets[index]
		root, ok := roots[target.SessionID]
		if !ok {
			continue
		}
		found := groups[root]
		if found == nil {
			found = &group{best: target, names: make(map[string]struct{})}
			groups[root] = found
		}
		found.names[target.Target] = struct{}{}
		if compareTargets(target, found.best) < 0 {
			found.best = target
		}
	}
	hits := make([]TargetHit, 0, len(groups))
	for rootID, found := range groups {
		ref := refs[found.best.SessionID]
		hits = append(hits, TargetHit{
			SessionID: rootID, Title: ref.RootTitle, Match: newTargetMatch(found.best, ref),
			MatchCount: len(found.names), Score: targetScore(found.best),
		})
	}
	slices.SortFunc(hits, func(a, b TargetHit) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(b.SessionID, a.SessionID))
	})
	return hits
}

func compareTargets(a, b *searchdb.FoundTarget) int {
	return cmp.Or(cmp.Compare(targetScore(b), targetScore(a)), cmp.Compare(b.ID, a.ID))
}

func targetScore(target *searchdb.FoundTarget) float64 {
	score := activityScore(time.UnixMilli(target.LastAt))
	switch toolmeta.ToolCategory(target.Action) {
	case toolmeta.CategoryRead, toolmeta.CategoryExecute:
		return score
	default:
		return score + changedTargetScore
	}
}

func newTargetMatch(target *searchdb.FoundTarget, ref *SessionRef) TargetMatch {
	match := TargetMatch{
		SessionID: target.SessionID, Kind: target.Kind, Action: target.Action, Target: target.Target,
		Uses: target.Uses, Sequence: target.LastSequence, At: time.UnixMilli(target.LastAt).UTC(),
	}
	if ref.ID != ref.RootID {
		match.SessionTitle, match.AgentName = ref.Title, ref.AgentName
	}
	return match
}
