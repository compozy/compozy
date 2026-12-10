package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (r *nativeToolPolicyResolver) applySessionToolGrants(
	ctx context.Context, inputs *toolspkg.PolicyInputs, info *session.Info,
) error {
	if r.toolGrants == nil || info == nil {
		return nil
	}
	grants, err := r.toolGrants.ListSessionToolGrants(ctx, info.ID, true)
	for _, grant := range grants {
		inputs.SessionToolGrants = append(inputs.SessionToolGrants, toolspkg.SessionToolGrant{
			Publisher: grant.Publisher, Pattern: grant.Pattern,
		})
	}
	return err
}
