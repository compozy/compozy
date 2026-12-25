package cli

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	bootstrapMaximumAttempts = 5
	bootstrapInitialBackoff  = 500 * time.Millisecond
	bootstrapMaximumBackoff  = 10 * time.Second
)

type bootstrapResolution string

const (
	bootstrapResolutionAttach    bootstrapResolution = "attach"
	bootstrapResolutionStart     bootstrapResolution = "start"
	bootstrapResolutionProvision bootstrapResolution = "provision"
)

type bootstrapProbeClass string

const (
	bootstrapProbeHealthy            bootstrapProbeClass = "healthy"
	bootstrapProbeListeningUnhealthy bootstrapProbeClass = "listening-unhealthy"
	bootstrapProbeStaleRecord        bootstrapProbeClass = "stale-record"
	bootstrapProbePortConflict       bootstrapProbeClass = "port-conflict"
	bootstrapProbeUnavailable        bootstrapProbeClass = "unavailable"
	// bootstrapProbeConfigInvalid marks a config load failure in this process; no daemon answered.
	bootstrapProbeConfigInvalid bootstrapProbeClass = "config-invalid"
	// bootstrapProbeMutationBusy marks a wait on, or a failure behind, another process's runtime mutation.
	bootstrapProbeMutationBusy bootstrapProbeClass = "mutation-in-progress"
	// bootstrapProbeUnlaunchable marks a runtime binary that cannot be executed; no retry changes it.
	bootstrapProbeUnlaunchable bootstrapProbeClass = "runtime-unlaunchable"
)

type bootstrapProbe struct {
	Healthy       bool
	Listening     bool
	RecordPresent bool
	RecordMatches bool
	PortOccupied  bool
	Installed     bool
}

func classifyBootstrapProbe(probe bootstrapProbe) bootstrapProbeClass {
	switch {
	case probe.Healthy:
		return bootstrapProbeHealthy
	case probe.Listening:
		return bootstrapProbeListeningUnhealthy
	case probe.RecordPresent && !probe.RecordMatches:
		return bootstrapProbeStaleRecord
	case probe.PortOccupied:
		return bootstrapProbePortConflict
	default:
		return bootstrapProbeUnavailable
	}
}

func resolveBootstrapAction(probe bootstrapProbe) bootstrapResolution {
	if probe.Healthy {
		return bootstrapResolutionAttach
	}
	if probe.Installed {
		return bootstrapResolutionStart
	}
	return bootstrapResolutionProvision
}

func bootstrapBackoff(attempt int) time.Duration {
	if attempt < 1 {
		return 0
	}
	delay := bootstrapInitialBackoff
	for current := 1; current < attempt; current++ {
		delay *= 2
		if delay >= bootstrapMaximumBackoff {
			return bootstrapMaximumBackoff
		}
	}
	return delay
}

func bootstrapShouldGiveUp(unreadiedStarts int) bool {
	return unreadiedStarts >= bootstrapMaximumAttempts
}

type bootstrapAttemptGate struct {
	mu       sync.Mutex
	inFlight bool
}

var errBootstrapAttemptInFlight = cliErrorf("cli: daemon bootstrap attempt already in flight")

func (g *bootstrapAttemptGate) Begin() (func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.inFlight {
		return nil, errBootstrapAttemptInFlight
	}
	g.inFlight = true
	return sync.OnceFunc(func() {
		g.mu.Lock()
		g.inFlight = false
		g.mu.Unlock()
	}), nil
}

func bootstrapAppVersionError(cause error, runtimeVersion, minimum, installed string) error {
	return &cliContextError{cause: cause, render: func(format OutputFormat) string {
		message := cause.Error()
		if format == OutputHuman && usePortuguese() {
			const compare = "update: compare installed app against runtime requirement: "
			const pattern = "update: runtime %s requires CompozyOS app %s or newer; installed app is %s"
			installedVersion := strings.TrimSpace(installed)
			if message == fmt.Sprintf(pattern, runtimeVersion, minimum, installedVersion) {
				message = fmt.Sprintf(format.label(pattern), runtimeVersion, minimum, installedVersion)
			} else if detail, ok := strings.CutPrefix(message, compare); ok {
				message = format.label(compare) + detail
			}
		}
		return fmt.Sprintf(format.label("cli: %s; update or repair the desktop app before attaching"), message)
	}}
}
