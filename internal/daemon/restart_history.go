package daemon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/version"
)

const (
	restartHistoryKey = "daemon.restart_history"
	operatorExit      = "operator"
	plannedExit       = "planned"
	systemExit        = "system"
)

// The singleton lock serializes updates. Only a boot with no recorded exit
// counts as unclean. Retain at most the last three such boots.
type restartHistory struct {
	StoppedAt      time.Time   `json:"stopped_at,omitzero"`
	Version        string      `json:"version,omitempty"`
	Cause          string      `json:"cause,omitempty"`
	PID            int         `json:"pid"`
	StartedAt      time.Time   `json:"started_at"`
	StoppedThrough time.Time   `json:"stopped_through,omitzero"`
	Exit           string      `json:"exit,omitempty"`
	Paused         bool        `json:"paused,omitempty"`
	Unclean        []time.Time `json:"unclean,omitempty"`
}

func (h *restartHistory) begin(now time.Time, target Info, planned bool) bool {
	unclean := h.PID != 0 && h.Exit == "" && !planned
	recent := h.Unclean[:0]
	for _, at := range h.Unclean {
		if !at.After(now) && now.Sub(at) < 5*time.Minute {
			recent = append(recent, at)
		}
	}
	if unclean {
		recent = append(recent, now)
	}
	if h.Exit == operatorExit {
		h.StoppedThrough = now
	}
	*h = restartHistory{
		StoppedThrough: h.StoppedThrough,
		PID:            target.PID,
		StartedAt:      target.StartedAt,
		Version:        version.Current().Version,
		Unclean:        recent[max(0, len(recent)-3):],
	}
	h.Paused = unclean && len(h.Unclean) == 3
	return h.Paused
}

func (h restartHistory) save(ctx context.Context, registry Registry, exit string) error {
	db, ok := registry.(*globaldb.GlobalDB)
	if !ok || h.PID == 0 {
		return nil
	}
	h.Exit = exit
	if exit != "" {
		h.StoppedAt = time.Now().UTC()
	}
	raw, err := json.Marshal(h)
	if err != nil {
		return fmt.Errorf("daemon: encode restart history: %w", err)
	}
	return db.SetAppMetadata(ctx, restartHistoryKey, string(raw))
}

func (d *Daemon) recordBoot(ctx context.Context, state *bootState, db *globaldb.GlobalDB) error {
	raw, found, err := db.GetAppMetadata(ctx, restartHistoryKey)
	if err != nil {
		return err
	}
	h := &state.restartHistory
	if found {
		// Resetting unreadable history could resume work covered by an operator stop.
		if err := json.Unmarshal([]byte(raw), h); err != nil {
			return fmt.Errorf("daemon: decode restart history: %w", err)
		}
	}
	previous := Info{PID: h.PID, StartedAt: h.StartedAt}
	if err := h.readOperatorStop(ctx, d.homePaths.DaemonInfo, previous); err != nil {
		return err
	}

	now := d.currentTime().UTC()
	planned := d.bootRestartOperationID() != ""
	restart := h.previousRestart(now, planned)
	if restart.Kind == "crash" {
		state.restartInterruptedAt, err = db.LastRestartHeartbeat(ctx)
		if err != nil {
			return fmt.Errorf("daemon: read the previous heartbeat: %w", err)
		}
		restart.StoppedAt = state.restartInterruptedAt
	}
	state.restartBootAt = now
	if err := state.recoverRestartDecision(ctx, db, previous.StartedAt, now); err != nil {
		return err
	}
	state.restartPaused = h.begin(now, Info{PID: d.pid(), StartedAt: state.startedAt}, planned)
	if restart.Kind == store.RestartOperatorStop {
		// A forced stop can leave both turns and terminals without a shutdown checkpoint.
		state.restartInterruptedAt = h.StoppedThrough
	}
	if err := h.save(ctx, db, ""); err != nil {
		return err
	}
	if err := state.openRestartLedger(ctx, db, &restart); err != nil {
		return err
	}
	if err := db.CaptureRestartResources(
		ctx,
		state.restartID,
		previous.StartedAt,
		now,
		state.restartPaused,
	); err != nil {
		return err
	}
	if previous.PID > 0 {
		name := stopIntentPath(d.homePaths.DaemonInfo, previous)
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("daemon: remove retired stop intent", "path", name, "error", err)
		}
		if err := RemoveInfo(StopReceiptPath(d.homePaths.DaemonInfo, previous)); err != nil {
			slog.WarnContext(ctx, "daemon: remove consumed stop receipt", "error", err)
		}
	}
	return nil
}

func (h *restartHistory) previousRestart(now time.Time, planned bool) store.DaemonRestart {
	restart := store.DaemonRestart{
		Kind: systemExit, LastSeenAt: now, StoppedAt: h.StoppedAt,
		FromVersion: h.Version, ToVersion: version.Current().Version,
	}
	switch {
	case h.Exit == operatorExit:
		restart.Kind, restart.Cause = store.RestartOperatorStop, "cli"
	case h.Exit == plannedExit || planned:
		restart.Kind, restart.Cause = plannedExit, h.Cause
	case h.PID != 0 && h.Exit == "":
		restart.Kind = "crash"
	case h.Exit == systemExit:
		restart.Cause = "signal"
	}
	return restart
}

func (state *bootState) openRestartLedger(
	ctx context.Context,
	db *globaldb.GlobalDB,
	restart *store.DaemonRestart,
) error {
	var err error
	state.restartID, err = store.NewID("rst")
	if err != nil {
		return err
	}
	restart.ID = state.restartID
	if err := db.OpenRestart(ctx, *restart); err != nil {
		return err
	}
	pause := ""
	if state.restartPaused {
		pause = "crash_loop"
	}
	if restart.Kind == store.RestartOperatorStop {
		pause = store.RestartOperatorStop
	}
	return db.AttachRestartInterruptions(ctx, state.restartID, pause)
}

func (h *restartHistory) readOperatorStop(ctx context.Context, infoPath string, previous Info) error {
	if previous.PID <= 0 {
		return nil
	}
	// Windows and a service timeout can force exit before the daemon handles the signal.
	// The CLI holds its lease until it publishes the receipt. Check in that order
	// so an immediate service restart cannot miss both records.
	if hasStopIntent(ctx, infoPath, previous) {
		h.Exit = operatorExit
	}
	path := StopReceiptPath(infoPath, previous)
	stopped, err := ReadInfo(path)
	if err == nil && stopped.PID == h.PID && stopped.StartedAt.Equal(h.StartedAt) {
		h.Exit = operatorExit
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
