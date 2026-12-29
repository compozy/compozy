//go:build integration

package daemon

import (
	"context"
	"os"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/credential/onepassword"
	"github.com/compozy/compozy/internal/store"
)

// Only an integration daemon with an isolated home can opt into this synthetic source.
func credentialFixtureFactory() (onepassword.OpenClient, func(context.Context, *onepassword.Manager) error) {
	if os.Getenv("COMPOZY_TEST_CREDENTIAL_SOURCE") != "1" {
		return nil, nil
	}
	const sample = "synthetic-e2e-service-account-token"
	open := func(_ context.Context, token credential.Secret) (onepassword.Client, error) {
		if token.Reveal() != sample {
			return nil, credential.ErrSourceRejected
		}
		return credentialFixture{}, nil
	}
	return open, func(ctx context.Context, sources *onepassword.Manager) error {
		status, err := sources.Status(ctx, store.DefaultProfileID)
		if err != nil || status.Revision != "" {
			return err
		}
		_, _, err = sources.Connect(ctx, store.DefaultProfileID, credential.NewSecret(sample), false)
		return err
	}
}

func (credentialFixture) Pin() (credential.Source, func(), error) {
	return credentialFixture{}, func() {}, nil
}
func (credentialFixture) Close() {}
func (f credentialFixture) Fields(ctx context.Context, ref credential.Ref) ([]credential.Field, error) {
	field, err := f.Describe(ctx, ref+"/password")
	if err != nil {
		return nil, err
	}
	return []credential.Field{field}, nil
}

type credentialFixture struct{}

func (credentialFixture) Check(context.Context) (credential.SourceInfo, error) {
	return credential.SourceInfo{Vaults: []credential.Vault{{ID: "agents", Name: "Agents", Items: 1}}}, nil
}
func (credentialFixture) Items(context.Context) ([]credential.Item, error) {
	return []credential.Item{
		{VaultID: "agents", Vault: "Agents", ItemID: "demo", Item: "Demo", Ref: "op://Agents/Demo"},
	}, nil
}
func (credentialFixture) Describe(_ context.Context, ref credential.Ref) (credential.Field, error) {
	if ref != "op://Agents/Demo/password" && ref != "op://agents/demo/password" {
		return credential.Field{}, credential.ErrFieldNotFound
	}
	return credential.Field{
		ID:    credential.FieldID{VaultID: "agents", ItemID: "demo", FieldID: "password"},
		Vault: "Agents",
		Item:  "Demo",
		Label: "password",
		Kind:  "concealed",
	}, nil
}
func (credentialFixture) Read(_ context.Context, id credential.FieldID) (credential.Secret, error) {
	if id != (credential.FieldID{VaultID: "agents", ItemID: "demo", FieldID: "password"}) {
		return credential.Secret{}, credential.ErrFieldNotFound
	}
	return credential.NewSecret("synthetic-credential-fixture"), nil
}
