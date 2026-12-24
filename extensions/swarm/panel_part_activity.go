package swarm

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// activityPart answers an older page of the activity entries. Ref: activity:<swarm>.
func activityPart(context.Context, call, *panelPartRequest) (contracts.PanelPart, error) {
	return contracts.PanelPart{}, unknownPart()
}
