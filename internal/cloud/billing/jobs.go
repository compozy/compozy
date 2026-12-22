// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/store"
)

// BillingJobsInterval is how often the billing job runner polls for due jobs.
const BillingJobsInterval = time.Minute

const (
	billingJobBatch = 20
	// A job attempt ends before its lease, so two workers never run the same job.
	billingJobTimeout  = 90 * time.Second
	billingJobLease    = 2 * time.Minute
	billingJobMaxDelay = time.Hour
)

// Billing job states. A stripe_overlap_cancel job moves pending → canceling → canceled → refunded or
// unrefunded → done. The canceling state commits before the Stripe call, so a retry after a crash
// knows that a canceled subscription is its own work. The refunded and unrefunded states keep the
// refund result for the owner email. Notice jobs move pending → done. A job whose overlap ended
// before it ran becomes skipped, and a later overlap of the same pair starts it again.
const (
	jobPending    = "pending"
	jobCanceling  = "canceling"
	jobCanceled   = "canceled"
	jobRefunded   = "refunded"
	jobUnrefunded = "unrefunded"
	jobDone       = "done"
	jobSkipped    = "skipped"
)

// RunBillingJobs runs every due billing job once. A failed job is retried with backoff until done.
func (s *Service) RunBillingJobs(ctx context.Context) error {
	jobs, err := s.db.DueBillingJobs(ctx, s.cfg.Now(), billingJobBatch)
	if err != nil {
		return err
	}
	var failures []error
	for _, due := range jobs {
		if ctx.Err() != nil {
			break
		}
		now := s.cfg.Now()
		job, claimed, err := s.db.ClaimBillingJob(ctx, due.ID, now, now.Add(billingJobLease))
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if !claimed {
			continue
		}
		if err := s.runBillingJob(ctx, job); err != nil {
			s.cfg.Logger.WarnContext(ctx, "billing.job_failed", "job_id", job.ID, "kind", job.Kind,
				"attempts", job.Attempts, "error", err)
			retry := s.db.RetryBillingJob(ctx, job.ID, s.cfg.Now().Add(billingJobDelay(job.Attempts)), jobError(err))
			failures = append(failures, errors.Join(err, retry))
		}
	}
	return errors.Join(failures...)
}

func billingJobDelay(attempts int32) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	if attempts > 7 {
		return billingJobMaxDelay
	}
	return min(time.Minute<<(attempts-1), billingJobMaxDelay)
}

// jobError keeps a short reason. Provider errors never carry secrets, but long bodies stay out.
func jobError(err error) string {
	text := err.Error()
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

func (s *Service) runBillingJob(ctx context.Context, job store.BillingJob) error {
	ctx, cancel := context.WithTimeout(ctx, billingJobTimeout)
	defer cancel()
	for job.State != jobDone && job.State != jobSkipped {
		next, err := s.billingJobStep(ctx, job)
		if err != nil || next == "" {
			// An empty state means that another worker moved the job.
			return err
		}
		job.State = next
	}
	return nil
}

// billingJobStep runs the step of the current state, saves the next state, and returns it.
func (s *Service) billingJobStep(ctx context.Context, job store.BillingJob) (string, error) {
	first, second, ok := overlapJobPair(job)
	if !ok {
		return s.advanceJob(ctx, job, jobSkipped)
	}
	switch job.Kind {
	case jobStripeOverlapCancel:
		return s.stripeOverlapStep(ctx, job, first, second)
	case jobStoreOverlapNotice:
		return s.storeNoticeStep(ctx, job, first, second)
	default:
		return s.advanceJob(ctx, job, jobSkipped)
	}
}

// overlapJobPair returns the two subscription rows of a job key "account:first:second".
func overlapJobPair(job store.BillingJob) (first, second string, ok bool) {
	parts := strings.Split(job.Key, ":")
	if len(parts) != 3 || parts[0] == "" || parts[0] != job.AccountID {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func (s *Service) advanceJob(ctx context.Context, job store.BillingJob, next string) (string, error) {
	moved, err := s.db.AdvanceBillingJob(ctx, job.ID, job.State, next)
	if err != nil || !moved {
		return "", err
	}
	return next, nil
}
