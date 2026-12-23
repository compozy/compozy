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

func terminalInfoFromDomain(info terminalpkg.Info, profileName string) terminalInfoPayload {
	return contract.TerminalInfoPayloadFromDomain(info, profileName)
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

func terminalInfoForClient(
	info terminalpkg.Info,
	profileName string,
	withContext bool,
) terminalInfoPayload {
	payload := terminalInfoFromDomain(info, profileName)
	if withContext {
		return payload
	}
	return payload.WithoutContext()
}

func terminalExitFromDomain(exit *terminalpkg.Exit) *terminalExitPayload {
	if exit == nil {
		return nil
	}
	var signal *contract.TerminalSignal
	if exit.Signal != nil {
		signal = new(contract.TerminalSignal(*exit.Signal))
	}
	return &terminalExitPayload{
		Cause: contract.TerminalExitCause(exit.Cause), Code: exit.Code, Signal: signal, At: exit.At,
	}
}
