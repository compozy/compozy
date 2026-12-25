package speccycle

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	queued    = "queued"
	waiting   = "waiting"
	running   = "running"
	attention = "attention"
	done      = "done"
	failed    = "failed"
)

const (
	reviewerComplete  = "complete"
	sessionEventLimit = 24
	conductorLabel    = "Conductor"
)

const (
	eventStart    = "user_message"
	eventDone     = "done"
	eventError    = "error"
	eventStop     = "session_stopped"
	eventQuiesced = "session.turn_quiesced"
)

type sessionFacts struct {
	ID, Role, Label, Model string
	CreatedAt              time.Time
	Events                 []contracts.SessionEvent
	Tokens                 *int64
	Cost                   *float64
	Currency               string
	Available, Working     bool
}

type snapshot struct {
	Attachment         attachment
	Title              string
	Plan               []partPlan
	Run                checkpoint
	Git                integrationFacts
	PR                 forgePR
	ForgeUntil         time.Time
	ForgeStaleSince    time.Time
	ReadAt             time.Time
	Sessions           map[string]sessionFacts
	Findings           []locatedFinding
	ReviewerHasFile    map[string]bool
	Partial            []string
	Attached           bool
	PlanComplete       bool
	FindingsIncomplete bool
}

func snapshotFromCheckpoints(ctx context.Context, binding attachment) snapshot {
	view := snapshot{Attachment: binding}
	if binding.SpecDir != "" {
		view.Attached = true
		view.Title = clip(strings.ReplaceAll(filepath.Base(binding.SpecDir), "-", " "))
		view.readCheckpoints(ctx)
	}
	return view
}

func (p *provider) loadSnapshot(ctx context.Context, host hostAPI, key runKey, cache *snapshotCache) snapshot {
	binding, err := p.loadAttachment(ctx, key.workspace, key.session)
	if err != nil {
		return snapshot{Partial: []string{"Spec attachment"}}
	}
	return p.readSnapshot(ctx, host, binding, cache)
}

func (p *provider) readSnapshot(ctx context.Context, host hostAPI, binding attachment, cache *snapshotCache) snapshot {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	view := snapshotFromCheckpoints(ctx, binding)
	if !view.Attached {
		return view
	}
	if cache == nil {
		cache = &snapshotCache{}
	}
	if cache.binding != binding {
		*cache = snapshotCache{binding: binding, run: cache.run}
	}
	p.beginDiscovery(cache.run, binding)
	view.readSpecAndFindings(ctx)
	if view.Run.Worktree != "" && view.Run.Branch != "" {
		view.Git = cache.git.read(ctx, binding.Root, binding.SpecDir, &view.Run)
		if !view.Git.Available {
			view.Partial = append(view.Partial, integrationHistoryLabel)
		}
	}
	if view.Run.PR > 0 {
		entry := p.forge.read(ctx, view.forgeKey(), cmp.Or(view.Git.Path, binding.Root))
		view.setForge(entry)
	}
	p.readSessions(ctx, host, &view, cache)
	view.ReadAt = time.Now()
	return view
}

func (s *snapshot) setForge(entry forgeEntry) {
	s.PR, s.ForgeUntil = entry.pr, entry.until
	s.ForgeStaleSince = time.Time{}
	if entry.failures > 0 {
		s.ForgeStaleSince = entry.readAt
	}
}

func (s *snapshot) forgeKey() forgeKey {
	return forgeKey{s.Attachment.Root, s.Run.PR}
}

func (s *snapshot) readFile(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.Attachment.SpecDir, path)
	}
	relative, err := filepath.Rel(s.Attachment.Root, path)
	if err != nil || !filepath.IsLocal(relative) {
		return "", fs.ErrPermission
	}
	const maxSpecFileBytes = 256 * 1024
	data, _, err := fileutil.ReadRegularFile(filepath.Join(s.Attachment.Root, relative), maxSpecFileBytes)
	return string(data), err
}

func (s *snapshot) readCheckpoints(ctx context.Context) {
	if plan, err := s.readFile(ctx, "_slices.md"); err == nil {
		s.Plan, s.PlanComplete = parsePlan(plan)
		if !s.PlanComplete {
			s.Partial = append(s.Partial, "Build plan")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.Partial = append(s.Partial, "Build plan")
	}
	if run, err := s.readFile(ctx, "_run.md"); err == nil {
		s.Run = parseCheckpoint(run)
		// A previous conductor observes its own session after a takeover.
		switch {
		case s.Run.Owner == "":
			s.Partial = append(s.Partial, "Run ownership")
		case s.Run.Owner != s.Attachment.Session:
			s.Run = checkpoint{}
			s.Partial = append(s.Partial, "Run ownership changed")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.Partial = append(s.Partial, "Run checkpoint")
	}
}

func (s *snapshot) readSpecAndFindings(ctx context.Context) {
	s.ReviewerHasFile = make(map[string]bool)
	if spec, err := s.readFile(ctx, "_spec.md"); err == nil {
		for line := range strings.SplitSeq(spec, "\n") {
			if title, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok && title != "" {
				s.Title = clip(title)
				break
			}
		}
	}
	for _, reviewer := range s.Run.Reviewers {
		if reviewer.Path == "" {
			continue
		}
		data, err := s.readFile(ctx, reviewer.Path)
		if err != nil {
			s.FindingsIncomplete = s.FindingsIncomplete ||
				!errors.Is(err, fs.ErrNotExist) || reviewer.State == reviewerComplete
			continue
		}
		s.ReviewerHasFile[reviewer.Session] = true
		findings, truncated := parseFindings(data, reviewer.Session)
		remaining := maxPanelWindow - len(s.Findings)
		s.FindingsIncomplete = s.FindingsIncomplete || truncated || len(findings) > remaining
		s.Findings = append(s.Findings, findings[:min(remaining, len(findings))]...)
	}
	if s.FindingsIncomplete {
		s.Partial = append(s.Partial, "Reviewer findings")
	}
	markAgreement(s.Findings)
}

func (p *provider) readSessions(ctx context.Context, host hostAPI, s *snapshot, cache *snapshotCache) {
	s.Sessions = make(map[string]sessionFacts)
	add := func(item sessionFacts) {
		if _, exists := s.Sessions[item.ID]; exists {
			return
		}
		if ctx.Err() != nil {
			// Keep a skipped session as unavailable, so its usage stays incomplete.
			s.Sessions[item.ID] = item
			return
		}
		cacheable := true
		if item.Role != conductorRole {
			p.watchDiscoveredSession(cache.run, item.ID)
			binding, err := p.loadAttachment(ctx, s.Attachment.Workspace, item.ID)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				// Unattached sessions do not receive change notifications.
				cacheable = false
			case err != nil || binding.SpecDir != s.Attachment.SpecDir || binding.Root != s.Attachment.Root:
				return
			}
		}
		if cached := cache.facts[item.ID]; cacheable && cached.Available && !cache.dirty[item.ID] {
			cached.Label = item.Label
			item = cached
		} else {
			item = readSession(ctx, host, s.Attachment.Workspace, item)
		}
		s.Sessions[item.ID] = item
	}
	add(sessionFacts{ID: s.Attachment.Session, Role: conductorRole, Label: conductorLabel})
	for _, part := range s.Plan {
		if id := s.Run.Parts[part.ID].Session; id != "" {
			add(sessionFacts{ID: id, Role: builderRole, Label: part.Title})
		}
	}
	for _, reviewer := range s.Run.Reviewers {
		add(sessionFacts{ID: reviewer.Session, Role: reviewerRole, Label: reviewerLabel})
	}
	if slices.ContainsFunc(slices.Collect(maps.Values(s.Sessions)), func(f sessionFacts) bool { return !f.Available }) {
		s.Partial = append(s.Partial, "Session activity")
	}
}

func readSession(ctx context.Context, host hostAPI, workspace string, item sessionFacts) sessionFacts {
	target := contracts.SessionTargetParams{WorkspaceID: workspace, SessionID: item.ID}
	eventParams := contracts.SessionEventsParams{
		WorkspaceID: target.WorkspaceID, SessionID: target.SessionID, Forward: true, Limit: 1,
		Types: []string{eventStart, eventDone, eventError, eventStop, eventQuiesced},
	}
	// Forward reads enforce the instance profile even when the child has no annotation.
	var events []contracts.SessionEvent
	if err := host.Request(ctx, sdk.HostAPIMethodSessionsEvents, eventParams, &events); err != nil {
		return item
	}
	var status contracts.SessionStatus
	if err := host.Request(ctx, sdk.HostAPIMethodSessionsStatus, target, &status); err != nil {
		return item
	}
	item.Available, item.CreatedAt = true, status.CreatedAt
	if runtime := status.Runtime.Effective; runtime != nil {
		item.Model = clip(runtime.Model)
	}
	var usage contracts.SessionUsage
	if err := host.Request(ctx, sdk.HostAPIMethodSessionsUsage, target, &usage); err == nil {
		item.Tokens, item.Cost, item.Currency = usage.TotalTokens, usage.TotalCost, usage.CostCurrency
	}

	eventParams.Limit = sessionEventLimit
	eventParams.Forward = false
	if err := host.Request(ctx, sdk.HostAPIMethodSessionsEvents, eventParams, &item.Events); err == nil {
		slices.SortFunc(
			item.Events,
			func(a, b contracts.SessionEvent) int { return cmp.Compare(a.Sequence, b.Sequence) },
		)
		for i := range item.Events {
			item.Events[i].Data = nil
		}
		item.Working = len(item.Events) > 0 && item.Events[len(item.Events)-1].Type == eventStart &&
			status.State == "active"
	} else {
		item.Events = nil
	}
	return item
}
