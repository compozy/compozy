// SPDX-License-Identifier: FSL-1.1-MIT

package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/compozy/compozy/internal/cloud/store/sqlcgen"
)

type OperationalMail struct {
	AccountID, Kind, Email, ComputerName, Key, Locale string
	DeleteAt                                          time.Time
}

func (q *Queries) DueOperationalMail(ctx context.Context, asOf time.Time, account string) ([]OperationalMail, error) {
	rows, err := q.generated.DueOperationalMail(ctx, sqlcgen.DueOperationalMailParams{
		AsOf: timestamp(asOf), ForAccount: account,
	})
	if err != nil {
		return nil, err
	}
	result := make([]OperationalMail, len(rows))
	for i, row := range rows {
		result[i] = OperationalMail{
			AccountID: row.AccountID, Kind: row.Kind, Email: row.Email, ComputerName: row.ComputerName,
			Key: row.DeliveryKey, DeleteAt: row.DeleteAt.Time, Locale: row.Locale.String,
		}
	}
	return result, nil
}

// operationalMailLease is longer than one provider call. A process that stops while it sends leaves the
// claim, and the next attempt repeats the message with the same idempotency key.
const operationalMailLease = 2 * time.Minute

// DeliverOperationalMail claims a due message, sends it with no open transaction, and records the delivery.
func (s *Store) DeliverOperationalMail(
	ctx context.Context, asOf time.Time, candidate OperationalMail, send func(OperationalMail) error,
) error {
	message, claimed, err := s.claimOperationalMail(ctx, asOf, candidate)
	if err != nil || !claimed {
		return err
	}
	sendErr := send(message)
	// The result of the provider call must reach the database after the send used its time.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return errors.Join(sendErr, s.Transaction(save, func(q *Queries) error {
		if sendErr == nil {
			if _, err := q.generated.CompleteOperationalMail(save, sqlcgen.CompleteOperationalMailParams{
				AccountID: message.AccountID, DeliveryKey: message.Key,
			}); err != nil {
				return err
			}
		}
		return q.generated.ReleaseOperationalMail(save, sqlcgen.ReleaseOperationalMailParams{
			AccountID: message.AccountID, DeliveryKey: message.Key,
		})
	}))
}

// claimOperationalMail reads the message again under the account lock, so a renewal that committed first
// stops it. It reports false when the message is not due or when another replica sends it.
func (s *Store) claimOperationalMail(
	ctx context.Context, asOf time.Time, candidate OperationalMail,
) (message OperationalMail, claimed bool, err error) {
	err = s.Transaction(ctx, func(q *Queries) error {
		_, err := q.generated.LockOperationalMailAccount(ctx, candidate.AccountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		due, err := q.DueOperationalMail(ctx, asOf, candidate.AccountID)
		if err != nil {
			return err
		}
		index := slices.IndexFunc(due, func(item OperationalMail) bool { return item.Key == candidate.Key })
		if index < 0 {
			return nil
		}
		message = due[index]
		count, err := q.generated.ClaimOperationalMail(ctx, sqlcgen.ClaimOperationalMailParams{
			AccountID: message.AccountID, DeliveryKey: message.Key,
			ClaimedUntil: timestamp(asOf.Add(operationalMailLease)), AsOf: timestamp(asOf),
		})
		claimed = count == 1
		return err
	})
	return message, claimed && err == nil, err
}
