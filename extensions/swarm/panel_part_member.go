package swarm

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// memberPart answers the view of one member. Ref: member:<swarm>:<name>.
func memberPart(context.Context, call, *panelPartRequest) (contracts.PanelPart, error) {
	return contracts.PanelPart{}, unknownPart()
}
