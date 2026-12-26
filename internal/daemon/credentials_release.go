//go:build !integration

package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/credential/onepassword"
)

func credentialFixtureFactory() (onepassword.OpenClient, func(context.Context, *onepassword.Manager) error) {
	return nil, nil
}
