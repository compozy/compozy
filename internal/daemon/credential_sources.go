package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/credential/onepassword"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func configureCredentialSources(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
	opts *credential.Options,
) error {
	db, ok := state.registry.(*globaldb.GlobalDB)
	if !ok || state.providerVault == nil {
		return nil
	}
	fixture, seed := credentialFixtureFactory()
	sources := onepassword.NewManager(db, state.providerVault, fixture)
	cleanup.add(func(context.Context) error { sources.Close(); return nil })
	state.runtimeWorkers.closeCredentialSources = sources.Close
	state.deps.CredentialSources = sources
	opts.Acquire = sources.Acquire
	if seed != nil {
		return seed(ctx, sources)
	}
	return nil
}
