package daemon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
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
	wasPaused := h.Paused
	state.restartPaused = h.begin(now, Info{PID: d.pid(), StartedAt: state.startedAt}, d.bootRestartOperationID() != "")
	if err := h.saveBoot(ctx, db, now, wasPaused); err != nil {
		return err
	}
	if err := state.openRestartLedger(ctx, db, kind, now); err != nil {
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

func (h restartHistory) saveBoot(ctx context.Context, db *globaldb.GlobalDB, now time.Time, wasPaused bool) error {
	if !h.Paused || wasPaused {
		return h.save(ctx, db, "")
	}
	raw, err := json.Marshal(h)
	if err != nil {
		return fmt.Errorf("daemon: encode restart history: %w", err)
	}
	return enqueueRestartPauseNotice(ctx, db, now, string(raw))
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

func enqueueRestartPauseNotice(ctx context.Context, db *globaldb.GlobalDB, now time.Time, history string) error {
	id, err := store.NewID("onot") //nolint:misspell // Existing notice ID prefix.
	if err != nil {
		return err
	}
	return db.SetAppMetadataWithNotice(ctx, restartHistoryKey, history, notifications.OperatorNotice{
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
