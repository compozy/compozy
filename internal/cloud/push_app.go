// SPDX-License-Identifier: FSL-1.1-MIT

package cloud

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/push"
	"github.com/compozy/compozy/internal/cloud/store"
)

// PushConfig holds the optional provider senders. A nil sender rejects that platform with not_configured.
type PushConfig struct {
	APNs *push.APNs
	FCM  *push.FCM
}

func (a *App) newPush(cfg PushConfig) *push.Service {
	config := push.Config{
		Metrics: a.Metrics, Logger: a.logger, Now: a.now,
		Entitled: func(ctx context.Context, q *store.Queries, accountID string, now time.Time) (bool, error) {
			subscriptions, err := q.Subscriptions(ctx, accountID)
			if err != nil {
				return false, err
			}
			return plan.Derive(subscriptions, a.monthly, a.annual, now) == plan.Pro, nil
		},
	}
	if cfg.APNs != nil {
		config.APNs = cfg.APNs
	}
	if cfg.FCM != nil {
		config.FCM = cfg.FCM
	}
	return push.New(a.Store, config)
}
