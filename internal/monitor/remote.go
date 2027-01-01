package monitor

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/redact"
)

var ErrTerminalRunChanged = errors.New("terminal run changed")

const remoteInterval = 5 * time.Second

// RemoteReader uses the approved link for the initial read and the current link for later reads.
type RemoteReader interface {
	SessionStates(ctx context.Context, computer string, ids []string, initial bool) (map[string]SessionState, error)
	TerminalStates(
		ctx context.Context,
		computer string,
		targets []TerminalCondition,
		initial bool,
	) (map[TerminalCondition]TerminalState, error)
}

// SessionState carries the settlement fields that a public monitor result omits.
type SessionState struct {
	State           string `json:"state"`
	SettledRevision int64  `json:"settled_revision"`
	TurnFailed      bool   `json:"turn_failed"`
}

type TerminalCondition struct {
	Run         int    `json:"run,omitzero"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	ProfileID   string `json:"profile_id,omitempty"`
	ID          string `json:"id"`
	Pattern     string `json:"pattern,omitempty"`
}

type TerminalState struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	ProfileID   string `json:"profile_id,omitempty"`
	Reason      string `json:"reason"`
	ExitCode    *int   `json:"exit_code,omitempty"`
	Output      string `json:"output,omitempty"`
}

type remoteSnapshot struct {
	sessions  map[string]SessionState
	terminals map[TerminalCondition]TerminalState
}

type remoteWatches struct {
	read RemoteReader
	// Service.mu protects the subscriptions. A read never holds that lock.
	subscriptions map[chan remoteSnapshot]Spec
	busy          map[remoteGroup]bool
}

func WithRemoteReader(reader RemoteReader) Option {
	return func(s *Service) {
		s.remote = remoteWatches{
			read:          reader,
			busy:          make(map[remoteGroup]bool),
			subscriptions: make(map[chan remoteSnapshot]Spec),
		}
	}
}

func (spec Spec) condition() TerminalCondition {
	target := TerminalCondition{Run: int(spec.Run), ID: spec.TerminalID, Pattern: spec.Pattern}
	if len(spec.TargetScopes) == 1 {
		target.WorkspaceID = spec.TargetScopes[0].WorkspaceID
		target.ProfileID = spec.TargetScopes[0].ProfileID
	}
	return target
}

func (s *Service) prepareRemote(ctx context.Context, spec *Spec) (Watch, error) {
	if s.remote.read == nil {
		return nil, errors.New("monitor: remote reads are unavailable")
	}
	readCtx, cancel := context.WithTimeout(ctx, remoteInterval)
	defer cancel()
	var first remoteSnapshot
	var err error
	if spec.Kind == KindTerminal {
		spec.TargetScopes = nil
		first.terminals, err = s.remote.read.TerminalStates(
			readCtx,
			spec.ComputerID,
			[]TerminalCondition{spec.condition()},
			true,
		)
		if err != nil {
			return nil, err
		}
		state := first.terminals[spec.condition()]
		if state.Reason == "terminal_run_changed" {
			return nil, ErrTerminalRunChanged
		}
		if state.Reason == ReasonTerminalFailed {
			return nil, ErrNotFound
		}
		if state.Reason == "" || state.Reason == TargetStateUnknown || state.ProfileID == "" {
			return nil, errors.New("monitor: cannot read the terminal")
		}
		spec.TargetScopes = []TargetScope{{WorkspaceID: state.WorkspaceID, ProfileID: state.ProfileID}}
		first.terminals = map[TerminalCondition]TerminalState{spec.condition(): state}
	} else {
		first.sessions, err = s.remote.read.SessionStates(readCtx, spec.ComputerID, spec.Targets, true)
		if err != nil {
			return nil, err
		}
		spec.TargetScopes = nil
		for _, id := range spec.Targets {
			state := first.sessions[id]
			switch state.State {
			case TargetStateGone:
				if len(spec.Targets) > 1 {
					return nil, invalid("One monitor watches one computer.")
				}
				return nil, ErrNotFound
			case "", TargetStateUnknown:
				return nil, errors.New("monitor: cannot read the session")
			}
			spec.TargetScopes = append(
				spec.TargetScopes,
				TargetScope{SessionID: id, SettledRevision: state.SettledRevision},
			)
		}
	}
	if err := readCtx.Err(); err != nil {
		return nil, err
	}
	return s.remoteWatch(*spec, first), nil
}

func (r remoteSnapshot) evaluate(spec Spec) (Outcome, bool) {
	if spec.Kind == KindTerminal {
		state := r.terminals[spec.condition()]
		switch state.Reason {
		case "terminal_run_changed":
			return Outcome{Reason: ReasonDaemonRestarted}, true
		case ReasonExit, ReasonTerminalFailed, ReasonStalled:
		case ReasonMatch:
			if spec.Until != UntilMatch {
				return Outcome{}, false
			}
		default:
			return Outcome{}, false
		}
		return Outcome{
			Reason: state.Reason, ExitCode: state.ExitCode, Output: redact.CrossScopeString(state.Output),
		}, true
	}
	statuses := unknownTargets(spec)
	for i, id := range spec.Targets {
		if state := r.sessions[id]; state.State != "" {
			statuses[i].State = state.State
			statuses[i].TurnFailed = state.TurnFailed
			statuses[i].SettledRevision = state.SettledRevision
		}
	}
	marked, held := evaluateTargets(spec, statuses)
	return Outcome{Reason: ReasonConditionMet, Targets: marked}, held
}

func (s *Service) remoteWatch(spec Spec, initial remoteSnapshot) Watch {
	return func(ctx context.Context) (Outcome, error) {
		timeout := time.NewTimer(spec.Timeout)
		defer timeout.Stop()
		updates := make(chan remoteSnapshot, 1)
		s.mu.Lock()
		if s.remote.subscriptions == nil {
			s.remote.subscriptions = make(map[chan remoteSnapshot]Spec)
		}
		s.remote.subscriptions[updates] = spec
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.remote.subscriptions, updates)
			s.mu.Unlock()
		}()
		latest := initial
		for {
			outcome, held := latest.evaluate(spec)
			if held {
				return outcome, nil
			}
			select {
			case <-ctx.Done():
				return Outcome{}, ctx.Err()
			case <-s.quiesced:
				return Outcome{}, errWatchQuiesced
			case <-timeout.C:
				outcome.Reason = ReasonTimeout
				return outcome, nil
			case latest = <-updates:
			}
		}
	}
}

type remoteGroup struct {
	computer string
	kind     Kind
}

// pollRemote shares a single read per kind and computer. Each watch owns its deadline,
// including while a tunnel stalls or the target daemon restarts.
func (s *Service) pollRemote() {
	select {
	case <-s.ctx.Done():
		return
	case <-s.quiesced:
		return
	case <-s.watchGate:
	}
	ticker := time.NewTicker(remoteInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.quiesced:
			return
		case <-ticker.C:
			for group, subs := range s.remoteGroups() {
				s.wg.Go(func() { s.readGroup(group, subs) })
			}
		}
	}
}

func (s *Service) remoteGroups() map[remoteGroup]map[chan remoteSnapshot]Spec {
	s.mu.Lock()
	defer s.mu.Unlock()
	groups := make(map[remoteGroup]map[chan remoteSnapshot]Spec)
	for ch, spec := range s.remote.subscriptions {
		group := remoteGroup{spec.ComputerID, spec.Kind}
		if s.remote.busy[group] {
			continue
		}
		if groups[group] == nil {
			groups[group] = make(map[chan remoteSnapshot]Spec)
		}
		groups[group][ch] = spec
	}
	for group := range groups {
		s.remote.busy[group] = true
	}
	return groups
}

func (s *Service) readGroup(group remoteGroup, subs map[chan remoteSnapshot]Spec) {
	defer func() {
		s.mu.Lock()
		delete(s.remote.busy, group)
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(s.ctx, remoteInterval)
	defer cancel()
	var snapshot remoteSnapshot
	var err error
	if group.kind == KindSession {
		var ids []string
		for _, spec := range subs {
			ids = append(ids, spec.Targets...)
		}
		slices.Sort(ids)
		snapshot.sessions, err = s.remote.read.SessionStates(ctx, group.computer, slices.Compact(ids), false)
	} else {
		var conditions []TerminalCondition
		for _, spec := range subs {
			if target := spec.condition(); !slices.Contains(conditions, target) {
				conditions = append(conditions, target)
			}
		}
		snapshot.terminals, err = s.remote.read.TerminalStates(ctx, group.computer, conditions, false)
	}
	if err != nil || ctx.Err() != nil {
		snapshot = remoteSnapshot{}
	}
	for ch := range subs {
		select {
		case ch <- snapshot:
		default:
		}
	}
}
