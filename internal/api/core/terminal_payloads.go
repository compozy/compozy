package core

import (
	"github.com/compozy/compozy/internal/api/contract"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/gin-gonic/gin"
)

const (
	terminalPayloadKey   = "terminal"
	terminalIDPayloadKey = "terminal_id"
	terminalModeWrite    = "write"
)

type terminalExitPayload = contract.TerminalExitPayload
type terminalInfoPayload = contract.TerminalInfoPayload

// Some released clients request context but reject unknown exit fields.
// Treat the two projections independently on every response and replay.
type terminalProjection struct {
	withContext bool
	withCleanup bool
	withRun     bool
}

func requestedTerminalProjection(c *gin.Context) (terminalProjection, error) {
	withContext, err := terminalContextRequested(c)
	if err != nil {
		return terminalProjection{}, err
	}
	withCleanup, err := terminalCleanupRequested(c)
	if err != nil {
		return terminalProjection{}, err
	}
	withRun, err := ParseOptionalBool(c.Query("include_run"))
	if err != nil {
		return terminalProjection{}, terminalRequestError(err)
	}
	return terminalProjection{withContext: withContext, withCleanup: withCleanup, withRun: withRun}, nil
}

func terminalCleanupRequested(c *gin.Context) (bool, error) {
	requested, err := ParseOptionalBool(c.Query("include_cleanup"))
	if err != nil {
		return false, terminalRequestError(err)
	}
	return requested, nil
}

// terminalContextRequested reports whether the client asked for the session and activity fields.
// Released clients reject unknown fields, so those fields are opt-in.
func terminalContextRequested(c *gin.Context) (bool, error) {
	requested, err := ParseOptionalBool(c.Query("include_context"))
	if err != nil {
		return false, terminalRequestError(err)
	}
	return requested, nil
}

func (p terminalProjection) info(info terminalpkg.Info, profileName string) terminalInfoPayload {
	payload := contract.TerminalInfoPayloadFromDomain(info, profileName)
	if !p.withRun {
		payload.Relaunch = nil
		payload.Run, payload.Ended, payload.Restartable = 0, nil, nil
	}
	payload.Exit = terminalExitForClient(payload.Exit, p.withCleanup)
	if !p.withContext {
		return payload.WithoutContext()
	}
	return payload
}

func (p terminalProjection) hides(event terminalpkg.Event) bool {
	return !p.withContext && terminalContextEvent(event.Kind) ||
		!p.withRun && (event.Cause == "restart" || event.Info != nil && event.Info.Ended != nil)
}

// The domain converter allocates an exit per response. Never change the shared event.
func terminalExitForClient(exit *terminalExitPayload, withCleanup bool) *terminalExitPayload {
	if exit != nil && !withCleanup {
		exit.BackgroundCleanupFailed = false
		exit.BackgroundProcessesStopped = false
	}
	return exit
}
