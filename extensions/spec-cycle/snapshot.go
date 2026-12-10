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

const sessionEventLimit = 24
const conductorLabel = "Conductor"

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
	Attachment      attachment
	Title           string
	Plan            []partPlan
	Run             checkpoint
	Git             integrationFacts
	PR              forgePR
	Sessions        map[string]sessionFacts
	Findings        []locatedFinding
	ReviewerHasFile map[string]bool
	Partial         []string
	Attached        bool
	PlanComplete    bool
}

func snapshotFromFiles(binding attachment) snapshot {
	view := snapshot{
		Attachment: binding, Title: panelTitle,
		Sessions: make(map[string]sessionFacts), ReviewerHasFile: make(map[string]bool),
	}
	if binding.SpecDir == "" {
		return view
	}
	view.Attached = true
	view.Title = strings.ReplaceAll(filepath.Base(binding.SpecDir), "-", " ")
	view.readFiles()
	return view
}

func (p *provider) readSnapshot(ctx context.Context, host hostAPI, binding attachment) snapshot {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	view := snapshotFromFiles(binding)
	if !view.Attached {
		return view
	}
	if view.Run.Worktree != "" && view.Run.Branch != "" {
		view.Git = readIntegration(ctx, binding, view.Run)
		if !view.Git.Available {
			view.Partial = append(view.Partial, integrationHistoryLabel)
		}
	}
	if view.Run.PR > 0 {
		view.PR = p.forge.read(ctx, cmp.Or(view.Git.Path, binding.Root), view.Run.PR)
	}
	view.readSessions(ctx, host)
	return view
}

func (s *snapshot) readFiles() {
	dir := s.Attachment.SpecDir
	read := func(path string) (string, error) {
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		relative, err := filepath.Rel(s.Attachment.Root, path)
		if err != nil || !filepath.IsLocal(relative) {
			return "", fs.ErrPermission
		}
		const maxSpecFileBytes = 256 * 1024
		data, _, err := fileutil.ReadRegularFile(filepath.Join(s.Attachment.Root, relative), maxSpecFileBytes)
		return string(data), err
	}
	if spec, err := read("_spec.md"); err == nil {
		for line := range strings.SplitSeq(spec, "\n") {
			if title, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok && title != "" {
				s.Title = clip(title)
				break
			}
		}
	}
	if plan, err := read("_slices.md"); err == nil {
		s.Plan, s.PlanComplete = parsePlan(plan)
		if !s.PlanComplete {
			s.Partial = append(s.Partial, "Build plan")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.Partial = append(s.Partial, "Build plan")
	}
	if run, err := read("_run.md"); err == nil {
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
	for _, reviewer := range s.Run.Reviewers {
		if reviewer.Path == "" {
			continue
		}
		data, err := read(reviewer.Path)
		if err != nil {
			s.Partial = append(s.Partial, "Reviewer findings")
			continue
		}
		s.ReviewerHasFile[reviewer.Session] = true
		s.Findings = append(s.Findings, parseFindings(data, reviewer.Session)...)
	}
	if len(s.Findings) > 120 {
		s.Findings = s.Findings[:120]
		s.Partial = append(s.Partial, "Additional findings")
	}
	markAgreement(s.Findings)
}

func (s *snapshot) readSessions(ctx context.Context, host hostAPI) {
	s.addSession(ctx, host, sessionFacts{ID: s.Attachment.Session, Role: conductorRole, Label: conductorLabel})
	for _, part := range s.Plan {
		if id := s.Run.Parts[part.ID].Session; id != "" {
			s.addSession(ctx, host, sessionFacts{ID: id, Role: builderRole, Label: part.Title})
		}
	}
	for _, reviewer := range s.Run.Reviewers {
		s.addSession(ctx, host, sessionFacts{ID: reviewer.Session, Role: reviewerRole, Label: "Reviewer"})
	}
	if slices.ContainsFunc(slices.Collect(maps.Values(s.Sessions)), func(f sessionFacts) bool { return !f.Available }) {
		s.Partial = append(s.Partial, "Session activity")
	}
}

func (s *snapshot) addSession(ctx context.Context, host hostAPI, item sessionFacts) {
	if _, exists := s.Sessions[item.ID]; exists {
		return
	}
	s.Sessions[item.ID] = item
	target := contracts.SessionTargetParams{WorkspaceID: s.Attachment.Workspace, SessionID: item.ID}
	eventParams := contracts.SessionEventsParams{
		WorkspaceID: target.WorkspaceID, SessionID: target.SessionID, Forward: true, Limit: 1,
		Types: []string{eventStart, eventDone, eventError, eventStop, eventQuiesced},
	}
	// Forward reads enforce the instance profile even when the child has no annotation.
	var events []contracts.SessionEvent
	if err := host.Request(ctx, sdk.HostAPIMethodSessionsEvents, eventParams, &events); err != nil {
		return
	}
	var status contracts.SessionStatus
	if err := host.Request(ctx, sdk.HostAPIMethodSessionsStatus, target, &status); err != nil {
		return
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
		item.Working = len(item.Events) > 0 && item.Events[len(item.Events)-1].Type == eventStart &&
			status.State == "active"
	} else {
		item.Events = nil
	}
	s.Sessions[item.ID] = item
}
