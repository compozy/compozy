package globaldb

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/vault"
)

type CredentialConnection struct {
	ProfileID, SourceID, VaultsJSON string
	ConnectedAt                     int64
}

// SaveCredentialConnection runs after the caller checks the source ID and generation in tx.
func (g *VaultRepo) SaveCredentialConnection(
	ctx context.Context, tx *store.WriteTx, source CredentialConnection, token string,
) error {
	if tx == nil {
		return errors.New("store: vault transaction is required")
	}
	service, err := g.vaultServiceForStore(transactionVaultStore{owner: g, exec: tx})
	if err != nil {
		return err
	}
	ref, err := service.PutCredentialToken(ctx, source.ProfileID, token)
	if err != nil {
		return err
	}
	return sqlcgen.New(tx).SaveCredentialSource(ctx, sqlcgen.SaveCredentialSourceParams{
		ProfileID:   source.ProfileID,
		SourceID:    source.SourceID,
		TokenRef:    ref,
		VaultsJson:  source.VaultsJSON,
		ConnectedAt: source.ConnectedAt,
		CheckedAt:   source.ConnectedAt,
		LastReadAt:  sql.NullInt64{Int64: source.ConnectedAt, Valid: true},
	})
}

func (g *VaultRepo) RemoveCredentialConnection(ctx context.Context, tx *store.WriteTx, profileID string) error {
	if tx == nil {
		return errors.New("store: vault transaction is required")
	}
	ref, err := vault.CredentialTokenRef(profileID)
	if err != nil {
		return err
	}
	secrets := transactionVaultStore{owner: g, exec: tx}
	if err := secrets.DeleteVaultSecret(ctx, ref); err != nil && !errors.Is(err, vault.ErrSecretNotFound) {
		return err
	}
	return sqlcgen.New(tx).RemoveCredentialSource(ctx, profileID)
}
