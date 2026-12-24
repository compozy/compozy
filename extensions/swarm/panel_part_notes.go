package swarm

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// notesPart answers the messages of a fold row. Ref: notes:<swarm>:<first>:<last>.
func notesPart(context.Context, call, *panelPartRequest) (contracts.PanelPart, error) {
	return contracts.PanelPart{}, unknownPart()
}
