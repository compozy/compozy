//go:build integration

package daemon

import (
	"time"

	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/worktree"
)

// WithMoveFixtureClocks lets move deadlines advance independently of Cloud and tunnel authentication.
func WithMoveFixtureClocks(moveNow, authNow func() time.Time) Option {
	return func(d *Daemon) {
		d.now = moveNow
		d.remoteAuthNow = authNow
	}
}

// WithMoveLoopbackHTTP permits an integration fixture's local Git origin.
func WithMoveLoopbackHTTP() Option {
	return func(d *Daemon) {
		d.worktreeOptions = append(d.worktreeOptions, worktree.WithMoveLoopbackHTTPForTests())
	}
}

// WithMoveFixtureRuntime supplies a fixture forge and access to the real terminal service.
func WithMoveFixtureRuntime(
	forge monitor.PullRequestSource, observe func(terminal.Manager), options ...monitor.Option,
) Option {
	return func(d *Daemon) {
		d.sessionMonitorOptions = append(d.sessionMonitorOptions, monitor.WithPullRequests(forge))
		d.sessionMonitorOptions = append(d.sessionMonitorOptions, options...)
		d.observeTerminal = observe
	}
}

// MoveFixturePromptIdle checks prompt admission after a monitor wake.
// The final transcript and badge can appear before the prompt pump releases its slot.
func (d *Daemon) MoveFixturePromptIdle(sessionID string) bool {
	d.mu.Lock()
	reader, ok := d.sessions.(sessionPromptStateReader)
	d.mu.Unlock()
	return ok && !reader.IsPrompting(sessionID)
}

// StopAsRestart makes the next stop an interruption by a restart. A plain stop is the decision of the
// operator, and it keeps sessions stopped. The fixture starts the replacement itself.
func (d *Daemon) StopAsRestart() {
	d.claimRestart("")
}
