package terminal

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/redact"
)

// ValidateRestartable also runs before the approval bridge can display the request.
func (r ExecRequest) ValidateRestartable() error {
	if !r.Restartable && r.Ready == nil {
		return nil
	}
	if check := r.Ready; check != nil {
		if redact.String(check.Pattern) != check.Pattern || redact.ContainsRegisteredSecret(check.Pattern) {
			return restartSecret()
		}
		if !r.Restartable || (check.Port != 0) == (check.Pattern != "") || check.Port < 0 || check.Port > 65535 {
			return unavailableRun("invalid_ready_check")
		}
		if _, err := regexp.Compile(check.Pattern); err != nil {
			return unavailableRun("invalid_ready_check")
		}
	}
	for _, field := range r.Credentials {
		if field.Stdin {
			return &Error{
				Code:    ErrorCodeRestartableStdin,
				Message: "A restartable command cannot read a credential from stdin.",
			}
		}
	}
	record := Record{WorktreeID: r.Worktree, Cwd: r.Cwd}
	record.setLaunch(
		launchRequest{
			Argv:        append([]string{strings.TrimSpace(r.Command)}, r.Args...),
			Env:         r.Env,
			Credentials: r.Credentials,
		},
		nil,
	)
	if record.NotRunnableReason != "" {
		return restartSecret()
	}
	return nil
}

func restartSecret() error {
	return &Error{
		Code:    ErrorCodeRestartableSecret,
		Message: "The command contains a secret. Use `credentials` with `env`.",
	}
}

func (m *Service) checkRestartable(ctx context.Context, r Record) error {
	if r.NotRunnableReason == secretLaunchReason {
		return restartSecret()
	}
	if r.NotRunnableReason != "" {
		return unavailableRun(r.NotRunnableReason)
	}
	raw, err := m.records.GetTerminalLaunch(ctx, r.RunRef)
	if err != nil {
		return err
	}
	var launch launchRequest
	if json.Unmarshal([]byte(raw), &launch) != nil || len(launch.Argv) == 0 || launch.Shell {
		return unavailableRun(notCommandReason)
	}
	return ExecRequest{Command: launch.Argv[0], Args: launch.Argv[1:], Env: launch.Env, Credentials: launch.Credentials,
		Worktree: r.WorktreeID, Cwd: r.Cwd, Restartable: true, Ready: r.Ready}.ValidateRestartable()
}

func (m *Service) SetRestartable(ctx context.Context, ref RunRef, actor Actor, on bool) (Info, error) {
	if actor.Kind != ActorKindHuman {
		return Info{}, ErrPolicyDenied
	}
	if ref.ProfileID != actor.ProfileID {
		return Info{}, recordMissing()
	}
	if m.stopping.Load() {
		return Info{}, ErrShuttingDown
	}
	r, err := m.lookupRecord(ctx, ref, true)
	if err != nil {
		return Info{}, err
	}
	if err := r.info().CheckRun(ref.Run); err != nil {
		return Info{}, err
	}
	if on {
		if err := m.checkRestartable(ctx, r); err != nil {
			return Info{}, err
		}
	}
	if err := m.records.MarkTerminalRestartable(ctx, r.RunRef, on); err != nil {
		return Info{}, err
	}
	r.RestartableSet = r.RestartableSet || r.Restartable || on
	r.Restartable = on
	if !on {
		r.Relaunch = nil
	}
	info := r.info()
	if item, err := m.lookup(terminalKey{workspaceID: r.WorkspaceID, profileID: r.ProfileID, id: r.ID}); err == nil {
		item.mu.Lock()
		if item.info.Run == ref.Run {
			item.info.RestartableSet = r.RestartableSet
			item.info.Restartable = on
			if !on {
				item.info.Relaunch = nil
			}
		}
		info = item.infoSnapshotLocked()
		item.mu.Unlock()
		if err := info.CheckRun(ref.Run); err != nil {
			return Info{}, err
		}
	}
	m.notifyRelaunch(ctx, info)
	return info, nil
}

func (m *Service) notifyRelaunch(ctx context.Context, info Info) {
	m.events.Notify(ctx, Event{Kind: EventKindActivityChanged, WorkspaceID: info.WS, ProfileID: info.ProfileID,
		ProfileName: m.eventProfileName(ctx, info.ProfileID), TerminalID: info.ID, Info: &info, At: m.now()})
}
