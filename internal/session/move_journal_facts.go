package session

import (
	"context"
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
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
		if saved, err := moveTargetManifest(&row); err == nil {
			manifest = saved
		}
	} else {
		var snapshot moveSourceSnapshot
		if err := json.Unmarshal([]byte(row.SnapshotJSON), &snapshot); err == nil &&
			row.Attempt > 0 && row.Attempt <= int64(len(snapshot.Attempts)) {
			manifest = snapshot.Attempts[row.Attempt-1].Manifest
		}
		var writers moveWriters
		if err := json.Unmarshal([]byte(row.WritersJSON), &writers); err == nil {
			facts.StoppedWriters = writers.Stopped
			facts.CurrentWriters = writers.Current
			facts.ConfirmedWriters = writers.Confirmed
		}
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
	var rows []store.SessionMove
	var err error
	if journal, ok := s.journal.(interface {
		ListPeerSessionMoves(context.Context, time.Time) ([]store.SessionMove, error)
	}); ok {
		rows, err = journal.ListPeerSessionMoves(ctx, s.manager.now().Add(-24*time.Hour))
	} else {
		rows, err = s.ListOpen(ctx)
	}
	return slices.DeleteFunc(rows, func(row store.SessionMove) bool {
		_, err := remoteproto.MoveProtocol(row.Protocol)
		return err != nil
	}), err
}
