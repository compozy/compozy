//go:build !integration

package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/credential"
)

func configureCredentialFixture(context.Context, *bootState, *credential.Options) error { return nil }
