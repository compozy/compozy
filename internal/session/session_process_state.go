package session

import (
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

const sessionModelConfigKey = "model"

func (s *Session) processHandle() *AgentProcess {
	if s == nil {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.process
}

// A rollback configures the observed speed, while the session keeps its prior intent.
// Resolve that intent against the live options instead of persisting the rollback's request.
func (s *Session) speedResolutionForCapsLocked(caps acp.Caps) *speedpkg.Resolution {
	resolution := caps.SpeedResolution
	if resolution != nil && s.Speed != "" && resolution.Requested != s.Speed {
		return acp.ResolveCurrentSpeed(s.Speed, caps.ConfigOptions)
	}
	return speedpkg.CloneResolution(resolution)
}

// reportedSpeedResolutionLocked prefers the capabilities of the live process over the stored resolution.
func (s *Session) reportedSpeedResolutionLocked(caps acp.Caps) *speedpkg.Resolution {
	if caps.SpeedResolution != nil {
		return s.speedResolutionForCapsLocked(caps)
	}
	return speedpkg.CloneResolution(s.SpeedResolution)
}

func (s *Session) captureProcessCapabilitiesLocked() {
	if s.process == nil {
		return
	}
	s.ACPCaps = s.process.CapsSnapshot()
	s.ACPCapsKnown = true
	s.SpeedResolution = s.speedResolutionForCapsLocked(s.ACPCaps)
}

func (s *Session) retainStoppingProcess(proc *AgentProcess, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.State != StateStopping || (s.process != nil && s.process != proc) {
		return fmt.Errorf("%w: cannot retain process while %s", ErrInvalidStateTransition, s.State)
	}
	s.updateFromProcessLocked(proc, now, false)
	return nil
}

// updateFromProcessLocked retains observed tool support only while the same provider process remains bound.
func (s *Session) updateFromProcessLocked(proc *AgentProcess, now time.Time, adoptCurrentModel bool) {
	if s.process != proc {
		s.toolEventsObserved = false
		s.AdvertisedCommands = nil
		s.advertisedCommandsGen++
	}
	s.process = proc
	s.attachCommandsHandlerLocked()
	if proc != nil {
		s.providerProxyRouteID = proc.ProviderRouteIdentity()
		s.providerRouteKnown = true
		if commands, exists := proc.LatestAdvertisedCommands(); exists {
			s.AdvertisedCommands = normalizeAdvertisedCommands(commands)
			s.advertisedCommandsGen++
		}
		caps := proc.CapsSnapshot()
		s.ACPSessionID = strings.TrimSpace(proc.SessionID)
		s.ACPCaps = cloneCaps(caps)
		s.ACPCapsKnown = true
		s.SpeedResolution = s.speedResolutionForCapsLocked(caps)
		if currentModel := currentACPModel(caps.ConfigOptions); adoptCurrentModel && currentModel != "" {
			s.Model = currentModel
		}
		if s.Liveness == nil {
			s.Liveness = &store.SessionLivenessMeta{}
		}
		s.Liveness.SubprocessPID = proc.PID
		if !proc.StartedAt.IsZero() {
			startedAt := proc.StartedAt.UTC()
			s.Liveness.SubprocessStartedAt = &startedAt
		}
		if !now.IsZero() {
			lastUpdateAt := now.UTC()
			s.Liveness.LastUpdateAt = &lastUpdateAt
		}
		s.Liveness.StallState = ""
		s.Liveness.StallReason = ""
	}
	if !now.IsZero() {
		s.UpdatedAt = now
	}
}

func (s *Session) activateWithProcess(
	proc *AgentProcess,
	now time.Time,
	adoptCurrentModel bool,
	preserveStopReason bool,
) error {
	if s == nil {
		return ErrSessionNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !canTransition(s.State, StateActive) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidStateTransition, s.State, StateActive)
	}
	if s.State == StateStarting {
		s.agentStart.activatedAt = now
	}
	s.State = StateActive
	if proc == nil {
		s.RuntimeStatus = RuntimeStatusUnbound
	} else {
		s.RuntimeStatus = RuntimeStatusReady
		if s.RuntimeGeneration == 0 {
			s.RuntimeGeneration = 1
		}
		if s.RuntimeTransition == RuntimeTransitionNone {
			s.RuntimeTransition = RuntimeTransitionInitialBind
		}
	}
	s.RuntimeFailure = ""
	s.RuntimeRecovery = nil
	if !preserveStopReason {
		s.stopCause = CauseNone
		if s.stopReason != store.StopAgentCrashed {
			s.stopReason = ""
			s.stopDetail = ""
			s.failure = nil
		}
	}
	if proc != nil {
		// A bound runtime supersedes every retained failure. A preserved crash
		// classification keeps its stop reason and detail, not the stale failure.
		s.failure = nil
	}
	s.updateFromProcessLocked(proc, now, adoptCurrentModel)
	return nil
}

func currentACPModel(options []acp.SessionConfigOption) string {
	for _, option := range options {
		if strings.TrimSpace(option.ID) == sessionModelConfigKey ||
			strings.TrimSpace(option.Category) == sessionModelConfigKey {
			return strings.TrimSpace(option.CurrentValueID)
		}
	}
	return ""
}

// SetEffectivePermissions updates the mode read by session policy.
func (s *Session) SetEffectivePermissions(value string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.EffectivePermissions = strings.TrimSpace(value)
	s.mu.Unlock()
}

func (s *Session) effectivePermissions() string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return strings.TrimSpace(s.EffectivePermissions)
}
