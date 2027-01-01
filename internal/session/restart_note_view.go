package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
)

type restartNoteView struct {
	repo      restartNoteStore
	sessionID string
	admitted  func(context.Context, string, string) (bool, error)
	processes *sessionprocess.Service
	byPID     map[int]*sessionprocess.Process
}

func (v *restartNoteView) resolve(ctx context.Context, item RestartNoteItem) (string, error) {
	switch item.Kind {
	case RestartTerminal:
		for _, monitorID := range item.Monitors {
			committed, err := v.admitted(ctx, v.sessionID, "monitor:"+monitorID)
			if committed || err != nil {
				return "", err
			}
		}
		current, err := v.repo.RestartNoteTerminal(ctx, v.sessionID, item.ID)
		if err != nil {
			return "", err
		}
		return restartTerminalLine(item, current), nil
	case RestartPermission:
		title, err := v.repo.RestartNotePermission(ctx, v.sessionID, item.ID)
		if err != nil {
			return "", err
		}
		line := "A permission request was canceled"
		if title = restartNoteField(title); title != "" {
			line += ": " + title
		}
		return line + ". Request it again if you still need it.", nil
	case RestartProcess:
		return v.processLine(ctx, item.Process)
	}
	return "", nil
}

func (v *restartNoteView) processLine(ctx context.Context, id *sessionprocess.Survivor) (string, error) {
	if v.processes == nil || id == nil {
		return "", nil
	}
	if v.byPID == nil {
		snap, err := v.processes.Refresh(ctx)
		if err != nil {
			return "", err
		}
		v.byPID = make(map[int]*sessionprocess.Process)
		for i := range snap.Processes {
			p := &snap.Processes[i]
			if p.Owner.SessionID == v.sessionID {
				v.byPID[p.PID] = p
			}
		}
	}
	return restartProcessLine(id, v.byPID[id.PID]), nil
}

func restartTerminalLine(item RestartNoteItem, current store.RestartNoteTerminal) string {
	name := "Terminal " + restartNoteField(item.ID)
	if current.Run >= item.Run {
		switch current.Relaunch {
		case "pending", "starting":
			return name + " starts again now. Check it with terminal_list."
		case "ready":
			var ready struct {
				Port int `json:"port"`
			}
			if json.Unmarshal([]byte(current.ReadyJSON), &ready) == nil && ready.Port > 0 && ready.Port <= 65535 {
				return fmt.Sprintf("%s runs again, ready on port %d.", name, ready.Port)
			}
			return name + " runs again, ready."
		case "unconfirmed":
			return name + " runs again, not confirmed ready."
		case "stopped":
			return fmt.Sprintf(
				"%s did not start again (%s). Check it with terminal_list.",
				name,
				restartNoteField(current.RelaunchReason),
			)
		}
	}
	if current.Run > item.Run && current.State != "ended" {
		return fmt.Sprintf("%s started again as run %d. Check it with terminal_list.", name, current.Run)
	}
	if current.Run != item.Run {
		return fmt.Sprintf("%s run %d ended. No exit code.", name, item.Run)
	}
	line := name + " ended"
	if command := restartNoteField(
		strings.Join(diagnostics.RedactArgs(strings.Fields(current.Command)), " "),
	); command != "" {
		line += ": " + command
	}
	if cwd := restartNoteField(current.Cwd); cwd != "" {
		line += " (cwd " + cwd + ")"
	}
	line += ". No exit code."
	if current.OutputState == "saved" {
		line += " Read the saved output with terminal_read."
	}
	if current.NotRunnableReason == "" {
		line += " Run it again with terminal_run_again only if it is safe to repeat."
	}
	return line
}
