// SPDX-License-Identifier: FSL-1.1-MIT

package cloud

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/cloud/email"
	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/uilocale"
)

func (a *App) RunOperationalMail(ctx context.Context) error {
	now := a.now()
	messages, err := a.Store.DueOperationalMail(ctx, now, "")
	if err != nil {
		return err
	}
	var failures error
	for _, candidate := range messages {
		if ctx.Err() != nil {
			return errors.Join(failures, ctx.Err())
		}
		err := a.Store.DeliverOperationalMail(ctx, now, candidate, func(message store.OperationalMail) error {
			key := fmt.Sprintf("cloud-ops/%x", sha256.Sum256([]byte(message.AccountID+"/"+message.Key)))
			return a.mailer.Send(ctx, key, operationalMail(message))
		})
		failures = errors.Join(failures, err)
	}
	return failures
}

func operationalMail(message store.OperationalMail) email.Message {
	locale := uilocale.Locale(message.Locale)
	mail := email.Message{To: message.Email}
	date := message.DeleteAt.UTC().Format("January 2, 2006")
	if locale == uilocale.Portuguese {
		date = message.DeleteAt.UTC().Format("02/01/2006")
	}
	values := map[string]string{"date": date, "computer": message.ComputerName}
	switch message.Kind {
	case "pro_ended":
		mail.Subject = locale.Text("native_cloud_mail_pro_ended_subject")
		mail.Text = locale.Format("native_cloud_mail_pro_ended_body", values)
	case "pro_reminder":
		mail.Subject = locale.Text("native_cloud_mail_pro_reminder_subject")
		mail.Text = locale.Format("native_cloud_mail_pro_reminder_body", values)
	case "offline":
		mail.Subject = locale.Text("native_cloud_mail_offline_subject")
		mail.Text = locale.Format("native_cloud_mail_offline_body", values)
	}
	return mail
}

func (a *App) runOperations(ctx context.Context) {
	ticks := time.Tick(time.Minute)
	for {
		a.reportOperation(ctx, "transactional_mail", a.runMailBatch)
		a.reportOperation(ctx, "metrics_export", a.publishMetrics)
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
	}
}

func (a *App) runMailBatch(ctx context.Context) error {
	if a.mailer == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return a.RunOperationalMail(ctx)
}

func (a *App) publishMetrics(ctx context.Context) error {
	if a.publisher == nil {
		return nil
	}
	now := a.now()
	read, cancel := context.WithTimeout(ctx, 10*time.Second)
	samples, err := a.operationalSamples(read, now)
	cancel()
	if err != nil {
		// The process samples show why the database gauges are missing.
		samples = a.processSamples()
	}
	send, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return errors.Join(err, a.publisher.Publish(send, now, samples))
}

// processSamples needs no database connection.
func (a *App) processSamples() []observe.Sample {
	samples := append(a.Metrics.Samples(), a.Store.PoolSamples()...)
	return append(samples, observe.Sample{
		Name: "cloud_control_links", Value: float64(a.Control.ComputersConnected()),
	})
}

func (a *App) operationalSamples(ctx context.Context, now time.Time) ([]observe.Sample, error) {
	gauges, err := a.Store.OperationalGauges(ctx, now, a.monthly, a.annual)
	if err != nil {
		return nil, err
	}
	if a.Push != nil {
		depth, err := a.Push.Depth(ctx)
		if err != nil {
			return nil, err
		}
		gauges = append(gauges, depth)
	}
	return append(a.processSamples(), gauges...), nil
}

func (a *App) reportOperation(ctx context.Context, operation string, fn func(context.Context) error) {
	if err := fn(ctx); err != nil && ctx.Err() == nil {
		a.logger.WarnContext(ctx, "Cloud operation failed",
			"operation", operation, "cause", observe.ErrorClass(err))
		a.reporter.Capture(ctx, operation, observe.Client{})
	}
}
