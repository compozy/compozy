package session

import (
	"context"
	"encoding/json/v2"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type MoveJournalFacts struct {
	Git               MoveGit
	Runtime           MoveRuntime
	StoppedWriters    []MoveWriter
	CurrentWriters    []MoveWriter
	ConfirmedWriters  []MoveWriter
	SetupState        string
	MonitorsRecreated []string
	MonitorsCancelled []string
	Bytes             int64
}

func ReadMoveJournalFacts(row store.SessionMove) MoveJournalFacts {
	var facts MoveJournalFacts
	var manifest MoveManifest
	if row.Role == store.MoveRoleTarget {
		manifest, _ = moveTargetManifest(&row)
	} else {
		var snapshot moveSourceSnapshot
		_ = json.Unmarshal([]byte(row.SnapshotJSON), &snapshot)
		if row.Attempt > 0 && row.Attempt <= int64(len(snapshot.Attempts)) {
			manifest = snapshot.Attempts[row.Attempt-1].Manifest
		}
		var writers moveWriters
		_ = json.Unmarshal([]byte(row.WritersJSON), &writers)
		facts.StoppedWriters, facts.CurrentWriters, facts.ConfirmedWriters = writers.Stopped, writers.Current, writers.Confirmed
	}
	facts.Git, facts.Runtime = manifest.Git, manifest.Session.Runtime
	if row.Role == store.MoveRoleTarget {
		facts.StoppedWriters = manifest.StoppedWriters
		if resources, err := readMoveTargetResources(&row); err == nil {
			facts.SetupState = string(resources.SetupState)
			facts.MonitorsRecreated, facts.MonitorsCancelled = resources.MonitorsRecreated, resources.MonitorsCancelled
		}
	}
	for _, part := range manifest.Parts {
		facts.Bytes += part.Bytes
	}
	return facts
}

func (s *MoveService) ListPeerMoves(ctx context.Context) ([]store.SessionMove, error) {
	if journal, ok := s.journal.(interface {
		ListPeerSessionMoves(context.Context, time.Time) ([]store.SessionMove, error)
	}); ok {
		return journal.ListPeerSessionMoves(ctx, s.manager.now().Add(-24*time.Hour))
	}
	return s.ListOpen(ctx)
}
