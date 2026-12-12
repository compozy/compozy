package speccycle

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// OfflineFacts are the live facts of one recorded run: the integration branch, the pull
// request and the sessions. The panel reads them from git, gh and the host in a live run.
type OfflineFacts struct {
	// Session is the attached conductor session. It must match the Owner line of _run.md.
	Session string    `json:"session"`
	ReadAt  time.Time `json:"read_at,omitzero"`
	// Head is the integration head commit. Landed lists the parts from oldest to newest.
	Head      string          `json:"head,omitempty"`
	Landed    []OfflineCommit `json:"landed,omitempty"`
	Conflicts []string        `json:"conflicts,omitempty"`
	// PR is the output of `gh pr view --json url,state,headRefOid,...`. Empty means no forge.
	PR       json.RawMessage  `json:"pr,omitempty"`
	Sessions []OfflineSession `json:"sessions,omitempty"`
}

// OfflineCommit is one landed part on the integration branch.
type OfflineCommit struct {
	Part, SHA, Title, Author string
	At                       time.Time
}

// OfflineSession is one session of the run with its usage and its turn events.
type OfflineSession struct {
	ID        string                   `json:"id"`
	Model     string                   `json:"model,omitempty"`
	CreatedAt time.Time                `json:"created_at"`
	Tokens    *int64                   `json:"tokens,omitempty"`
	Cost      *float64                 `json:"cost,omitempty"`
	Currency  string                   `json:"currency,omitempty"`
	Working   bool                     `json:"working,omitempty"`
	Events    []contracts.SessionEvent `json:"events,omitempty"`
}

// RenderPanelOffline builds the panel tree of the spec folder specDir inside root from its
// files and the recorded facts, without a host, git or gh. Fixture tools use it to show what a
// live run draws.
func RenderPanelOffline(ctx context.Context, root, specDir string, facts OfflineFacts) (contracts.Panel, error) {
	source := snapshotFromCheckpoints(ctx, attachment{Session: facts.Session, Root: root, SpecDir: specDir})
	if !source.Attached {
		return contracts.Panel{}, fmt.Errorf("spec folder %q is not attached", specDir)
	}
	source.readSpecAndFindings(ctx)
	if err := ctx.Err(); err != nil {
		return contracts.Panel{}, fmt.Errorf("read offline panel files: %w", err)
	}
	source.ReadAt = facts.ReadAt
	source.Git = integrationFacts{Head: facts.Head, Conflicts: facts.Conflicts, Available: facts.Head != ""}
	for _, commit := range facts.Landed {
		source.Git.Landed = append(source.Git.Landed, landedPart{
			ID: commit.Part, SHA: commit.SHA, Title: commit.Title, Author: commit.Author, At: commit.At,
		})
	}
	if len(facts.PR) > 0 {
		if err := json.Unmarshal(facts.PR, &source.PR); err != nil {
			return contracts.Panel{}, fmt.Errorf("decode pull request facts: %w", err)
		}
	}
	source.Sessions = source.sessionRoles()
	for _, recorded := range facts.Sessions {
		item, ok := source.Sessions[recorded.ID]
		if !ok {
			continue
		}
		item.Available, item.Model, item.CreatedAt = true, recorded.Model, recorded.CreatedAt
		item.Tokens, item.Cost, item.Currency = recorded.Tokens, recorded.Cost, recorded.Currency
		item.Events, item.Working = recorded.Events, recorded.Working
		source.Sessions[item.ID] = item
	}
	if slices.ContainsFunc(slices.Collect(maps.Values(source.Sessions)), func(f sessionFacts) bool {
		return !f.Available
	}) {
		source.Partial = append(source.Partial, "Session activity")
	}
	// Recorded runs use a workspace-relative path so the fixture is independent of its temporary directory.
	displayDir, err := filepath.Rel(root, specDir)
	if err != nil {
		return contracts.Panel{}, fmt.Errorf("resolve spec folder relative to workspace: %w", err)
	}
	source.Attachment.SpecDir = displayDir
	tree, _ := buildPanel(&source, "", 0)
	return tree, nil
}

// sessionRoles registers every session that the run names, as readSessions does in a live run.
func (s *snapshot) sessionRoles() map[string]sessionFacts {
	roles := make(map[string]sessionFacts)
	add := func(item sessionFacts) {
		if _, exists := roles[item.ID]; !exists && item.ID != "" {
			roles[item.ID] = item
		}
	}
	add(sessionFacts{ID: s.Attachment.Session, Role: conductorRole, Label: conductorLabel})
	for _, part := range s.Plan {
		add(sessionFacts{ID: s.Run.Parts[part.ID].Session, Role: builderRole, Label: part.Title})
	}
	for _, reviewer := range s.Run.Reviewers {
		add(sessionFacts{ID: reviewer.Session, Role: reviewerRole, Label: reviewerLabel})
	}
	return roles
}
