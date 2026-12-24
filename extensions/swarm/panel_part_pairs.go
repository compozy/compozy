package swarm

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// pairsPart answers the next page of the pair table. Ref: pairs:<swarm>.
func pairsPart(context.Context, call, *panelPartRequest) (contracts.PanelPart, error) {
	return contracts.PanelPart{}, unknownPart()
}
