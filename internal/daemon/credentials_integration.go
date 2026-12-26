//go:build integration

package daemon

import (
	"context"
	"os"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Only an integration daemon with an isolated home can opt into this synthetic source.
func configureCredentialFixture(ctx context.Context, s *bootState, opts *credential.Options) error {
	if os.Getenv("COMPOZY_TEST_CREDENTIAL_SOURCE") != "1" {
		return nil
	}
	db, ok := s.registry.(*globaldb.GlobalDB)
	if !ok {
		return credential.ErrSourceMissing
	}
	source, generation, err := db.CredentialSource(ctx, store.DefaultProfileID)
	if err != nil {
		return err
	}
	if source.SourceID == "" {
		now := time.Now()
		_, err = db.ChangeCredentialSource(
			ctx,
			globaldb.CredentialSourceChange{
				ProfileID:   store.DefaultProfileID,
				Generation:  generation,
				AuthorityID: "cau_00000000000000000000000001",
				Source: &globaldb.CredentialSource{
					ProfileID:   store.DefaultProfileID,
					SourceID:    "csr_fixture",
					VaultsJSON:  `[{"id":"agents","name":"Agents","items":1}]`,
					ConnectedAt: now,
					CheckedAt:   now,
				},
			},
		)
		if err != nil {
			return err
		}
	}
	opts.Acquire = func(_ context.Context, profile, id string) (credential.Source, func(), error) {
		if profile != store.DefaultProfileID || id != "csr_fixture" {
			return nil, nil, credential.ErrSourceMissing
		}
		return credentialFixture{}, func() {}, nil
	}
	return nil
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
