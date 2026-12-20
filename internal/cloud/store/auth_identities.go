// SPDX-License-Identifier: FSL-1.1-MIT

package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/compozy/compozy/internal/cloud/store/sqlcgen"
)

var (
	ErrIdentityConflict = errors.New("cloud account email is already in use")
	ErrIdentityRace     = errors.New("cloud identity resolution must retry")
)

type AuthAccount struct {
	ID, Email, Name, State, Locale string
	MarketingOptIn                 bool
	CloudRoutesMax                 int32
}

func mapAuthAccount(a sqlcgen.Account) AuthAccount {
	return AuthAccount{ID: a.ID, Email: a.Email, Name: a.Name, State: a.State, Locale: a.Locale.String,
		MarketingOptIn: a.MarketingOptIn, CloudRoutesMax: a.CloudRoutesMax}
}

func (q *Queries) LockAuthAccount(ctx context.Context, id string) (AuthAccount, error) {
	a, err := q.generated.LockAuthAccount(ctx, id)
	return mapAuthAccount(a), authLookupError(err)
}

func (q *Queries) AuthAccountDeleted(ctx context.Context, id string) (bool, error) {
	return q.generated.HasDeletedAuthAccount(ctx, id)
}

type VerifiedIdentity struct {
	Provider, Subject, Email, Name string
	Locale                         string // The Cloud sign-in page supplies the language, independent of provider claims.
}

// LockIdentityAccount resolves the provider subject before considering an email match.
func (q *Queries) LockIdentityAccount(
	ctx context.Context, identity VerifiedIdentity, newID string, now time.Time,
) (AuthAccount, bool, error) {
	id, err := q.generated.FindIdentityAccount(ctx, sqlcgen.FindIdentityAccountParams{
		Provider: identity.Provider, Subject: identity.Subject,
	})
	switch err = authLookupError(err); {
	case err == nil:
		account, err := q.LockAuthAccount(ctx, id)
		if err != nil {
			return AuthAccount{}, false, err
		}
		// Identity detachment and deletion both hold the same account lock.
		currentID, err := q.generated.FindIdentityAccount(ctx, sqlcgen.FindIdentityAccountParams{
			Provider: identity.Provider, Subject: identity.Subject,
		})
		if errors.Is(authLookupError(err), ErrAuthNotFound) || err == nil && currentID != account.ID {
			return AuthAccount{}, false, ErrIdentityRace
		}
		return account, false, err
	case !errors.Is(err, ErrAuthNotFound):
		return AuthAccount{}, false, err
	}

	account, err := q.generated.LockAuthAccountByEmail(ctx, identity.Email)
	if !errors.Is(authLookupError(err), ErrAuthNotFound) {
		return mapAuthAccount(account), false, err
	}
	account, err = q.generated.InsertAuthAccount(ctx, sqlcgen.InsertAuthAccountParams{
		ID: newID, Email: identity.Email, Name: identity.Name,
		FirstSignInProvider: identity.Provider, CreatedAt: timestamp(now),
	})
	if errors.Is(authLookupError(err), ErrAuthNotFound) {
		return AuthAccount{}, false, ErrIdentityRace
	}
	return mapAuthAccount(account), err == nil, err
}

func (q *Queries) SaveIdentity(
	ctx context.Context, account AuthAccount, identity VerifiedIdentity, now time.Time,
) error {
	_, err := q.generated.RecordSignInIdentity(ctx, sqlcgen.RecordSignInIdentityParams{
		Provider: identity.Provider, Subject: identity.Subject, AccountID: account.ID,
		Email: identity.Email, CreatedAt: timestamp(now),
	})
	if errors.Is(authLookupError(err), ErrAuthNotFound) {
		return ErrIdentityRace
	}
	if err != nil || (account.Email == identity.Email && account.Locale == identity.Locale) {
		return err
	}
	if account.MarketingOptIn && account.Email != identity.Email {
		for _, address := range []string{account.Email, identity.Email} {
			if err := q.generated.TrackMarketingAddress(ctx, sqlcgen.TrackMarketingAddressParams{
				AccountID: account.ID, Email: address,
			}); err != nil {
				return err
			}
		}
	}
	err = q.generated.UpdateAuthAccountProfile(
		ctx,
		sqlcgen.UpdateAuthAccountProfileParams{
			ID: account.ID, Email: identity.Email, Locale: authText(identity.Locale), AsOf: timestamp(now),
		},
	)
	if constraint, ok := errors.AsType[*pgconn.PgError](err); ok && constraint.Code == "23505" {
		return ErrIdentityConflict
	}
	return err
}

func (q *Queries) AdvanceAccountActivity(ctx context.Context, id string, now time.Time) error {
	return q.generated.AdvanceAuthAccountActivity(ctx, sqlcgen.AdvanceAuthAccountActivityParams{
		ID: id, AsOf: timestamp(now),
	})
}
