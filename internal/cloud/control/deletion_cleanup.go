// SPDX-License-Identifier: FSL-1.1-MIT

package control

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/cloud/store"
)

// unreadableCredentialGrace bounds the retries of a credential that no replica can open. It starts at the
// first attempt that cannot open the credential, because earlier deletion steps can take days. It is longer
// than a rollout that changes the encryption key.
const unreadableCredentialGrace = 24 * time.Hour

// ProviderRevoker revokes a stored identity-provider credential at account deletion.
type ProviderRevoker interface {
	RevokeProviderCredential(ctx context.Context, credential store.ProviderCredential) error
}

// StoreCleanup ends the app store side of a deleting account: it deletes the RevenueCat
// subscriber and turns store subscription rows into tombstones. Billing owns it.
type StoreCleanup func(ctx context.Context, accountID string) error

// UseProviderRevoker sets the revoker of stored provider credentials. The auth service is built
// after the control service, so the composition root sets it once at startup.
func (s *Service) UseProviderRevoker(revoker ProviderRevoker) {
	s.config.ProviderRevoker = revoker
}

// cleanupStoreAndProviders runs the deletionStoreAndProviderCleanup step. The app store cleanup
// runs once per job, and its success is recorded at once. A failure of one side does not stop the
// other. Every failure keeps the job at its step, so the next sweep retries it.
func (s *Service) cleanupStoreAndProviders(ctx context.Context, accountID string, storeDone bool) error {
	var storeErr error
	if !storeDone {
		storeErr = s.cleanupStore(ctx, accountID)
	}
	return errors.Join(storeErr, s.revokeProviderCredentials(ctx, accountID))
}

func (s *Service) cleanupStore(ctx context.Context, accountID string) error {
	if s.config.StoreCleanup != nil {
		if err := s.config.StoreCleanup(ctx, accountID); err != nil {
			return fmt.Errorf("store cleanup: %w", err)
		}
	}
	return s.db.MarkAccountStoreCleanupDone(ctx, accountID)
}

func (s *Service) revokeProviderCredentials(ctx context.Context, accountID string) error {
	credentials, err := s.db.AccountProviderCredentials(ctx, accountID)
	if err != nil {
		return err
	}
	var failures []error
	for _, credential := range credentials {
		if s.config.ProviderRevoker == nil {
			failures = append(failures, fmt.Errorf("revoke %s credential: no revoker configured", credential.Provider))
			continue
		}
		err := s.config.ProviderRevoker.RevokeProviderCredential(ctx, credential)
		if errors.Is(err, store.ErrProviderCredentialUnreadable) {
			err = s.giveUpUnreadableCredential(ctx, credential, err)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("revoke %s credential: %w", credential.Provider, err))
			continue
		}
		if err := s.db.DeleteProviderCredential(ctx, credential); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// giveUpUnreadableCredential returns nil when the grace of an unreadable credential ended, so the caller
// deletes it. A credential that no key opens must not block the account deletion forever.
func (s *Service) giveUpUnreadableCredential(
	ctx context.Context, credential store.ProviderCredential, unreadable error,
) error {
	now := s.config.Now()
	since, err := s.db.MarkProviderCredentialUnreadable(ctx, credential, now)
	if err != nil {
		return err
	}
	if now.Before(since.Add(unreadableCredentialGrace)) {
		return unreadable
	}
	s.config.Logger.ErrorContext(ctx, "Unreadable provider credential was dropped and not revoked",
		"provider", credential.Provider, "account_id", credential.AccountID)
	return nil
}
