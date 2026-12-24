package swarm

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// textPart answers the rest of a cut text. Ref: text:<swarm>:<source>:<id>.
func textPart(context.Context, call, *panelPartRequest) (contracts.PanelPart, error) {
	return contracts.PanelPart{}, unknownPart()
}
