package daemon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/compozy/compozy/internal/notifications"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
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
	PID            int         `json:"pid"`
	StartedAt      time.Time   `json:"started_at"`
	StoppedThrough time.Time   `json:"stopped_through,omitzero"`
	Exit           string      `json:"exit,omitempty"`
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
		Unclean:        recent[max(0, len(recent)-3):],
	}
	return unclean && len(h.Unclean) == 3
}

func (h restartHistory) save(ctx context.Context, registry Registry, exit string) error {
	db, ok := registry.(*globaldb.GlobalDB)
	if !ok || h.PID == 0 {
		return nil
	}
	h.Exit = exit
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
		if err := json.Unmarshal([]byte(raw), h); err != nil {
			return fmt.Errorf("daemon: decode restart history: %w", err)
		}
	}
	// Windows and a service timeout can force exit before the daemon handles the signal.
	path := d.homePaths.DaemonInfo + ".stopped"
	stopped, err := ReadInfo(path)
	if err == nil && stopped.PID == h.PID && stopped.StartedAt.Equal(h.StartedAt) {
		h.Exit = operatorExit
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	now := d.currentTime().UTC()
	kind := systemExit
	switch {
	case h.Exit == operatorExit:
		kind = store.RestartOperatorStop
	case h.Exit == plannedExit || d.bootRestartOperationID() != "":
		kind = plannedExit
	case h.PID != 0 && h.Exit == "":
		kind = "crash"
		state.restartCrashAt, err = db.LastRestartHeartbeat(ctx)
		if err != nil {
			return fmt.Errorf("daemon: read the previous heartbeat: %w", err)
		}
	}
	state.restartBootAt = now
	state.restartPaused = h.begin(now, Info{PID: d.pid(), StartedAt: state.startedAt}, d.bootRestartOperationID() != "")
	if err := h.save(ctx, db, ""); err != nil {
		return err
	}
	if err := state.openRestartLedger(ctx, db, kind, now); err != nil {
		return err
	}
	if err := RemoveInfo(path); err != nil {
		return err
	}
	if !state.restartPaused {
		return nil
	}
	return enqueueRestartPauseNotice(ctx, db, now)
}

func (state *bootState) openRestartLedger(
	ctx context.Context,
	db *globaldb.GlobalDB,
	kind string,
	now time.Time,
) error {
	var err error
	state.restartID, err = store.NewID("rst")
	if err != nil {
		return err
	}
	restart := store.DaemonRestart{ID: state.restartID, Kind: kind, LastSeenAt: now, StoppedAt: state.restartCrashAt}
	if err := db.OpenRestart(ctx, restart); err != nil {
		return err
	}
	pause := ""
	if state.restartPaused {
		pause = "crash_loop"
	}
	if kind == store.RestartOperatorStop {
		pause = store.RestartOperatorStop
	}
	return db.AttachRestartInterruptions(ctx, state.restartID, pause)
}

func enqueueRestartPauseNotice(ctx context.Context, db *globaldb.GlobalDB, now time.Time) error {
	id, err := store.NewID("onot") //nolint:misspell // Existing notice ID prefix.
	if err != nil {
		return err
	}
	return db.EnqueueOperatorNotice(ctx, notifications.OperatorNotice{
		NotificationID: id,
		ProfileID:      store.DefaultProfileID,
		At:             now,
		Kind:           "warning",
		Action:         "restart_paused",
		Resource:       "daemon",
		Title:          "Automatic continuation paused",
		Body: "CompozyOS exited unexpectedly three times in five minutes. " +
			"You can resume interrupted sessions manually.",
	})
}
