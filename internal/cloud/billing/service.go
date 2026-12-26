// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/email"
	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	UpgradePath       = "/billing/upgrade"
	SuccessPath       = UpgradePath + "/success"
	CheckoutCancelled = "cancelled" //nolint:misspell // Public purchase return URL.

	intervalMonth = "month"
	intervalYear  = "year"
	schemeHTTPS   = "https"
)

type Config struct {
	Metrics                   *observe.Metrics
	Stripe                    *Stripe
	RevenueCat                *RevenueCat
	Mailer                    Mailer
	Logger                    *slog.Logger
	Issuer, HostedDomain      string
	MonthlyPrice, AnnualPrice string
	Now                       func() time.Time
}

// Mailer sends one owner email per idempotency key. *email.Resend implements it.
type Mailer interface {
	Send(ctx context.Context, key string, message email.Message) error
}

type Service struct {
	db  *store.Store
	cfg Config
}

func New(db *store.Store, cfg Config) *Service {
	cfg.Logger = cmp.Or(cfg.Logger, slog.Default())
	return &Service{db: db, cfg: cfg}
}

type Failure struct {
	Status        int
	Code, Message string
	// Source names the Pro source of an already_pro refusal: stripe, complimentary, apple,
	// google_play, or store_pending while a store purchase intent is open.
	Source string
}

func newFailure(status int, code, message string) *Failure {
	return &Failure{Status: status, Code: code, Message: message}
}

func (f *Failure) Error() string { return f.Code }

// Is matches failures by status and code, so a refusal that carries a source still matches
// the shared sentinel, for example ErrAlreadyPro.
func (f *Failure) Is(target error) bool {
	t, ok := target.(*Failure)
	return ok && t.Status == f.Status && t.Code == f.Code
}

var (
	ErrInvalidRequest = newFailure(http.StatusBadRequest, "invalid_request", "Choose a monthly or annual checkout.")
	ErrAlreadyPro     = newFailure(http.StatusConflict, "already_pro", "You're already on Pro.")
	ErrUnavailable    = newFailure(http.StatusServiceUnavailable, "cloud_unavailable",
		"Compozy Cloud is temporarily unavailable.")
	ErrUnauthorized     = newFailure(http.StatusUnauthorized, "unauthorized", "Sign in to manage billing.")
	ErrPaymentPending   = newFailure(http.StatusAccepted, "checkout_pending", "We're confirming your payment.")
	errComputerNotOwned = newFailure(
		http.StatusForbidden,
		"computer_not_owned",
		"This computer belongs to another account.",
	)
	errNoSubscription = newFailure(
		http.StatusConflict,
		"billing_subscription_missing",
		"There is no Stripe subscription to manage.",
	)
	errSuspended = newFailure(http.StatusForbidden, "account_suspended",
		"This account is suspended. Contact support@compozy.com.")
	errDeleting = newFailure(http.StatusConflict, "account_deleting",
		"Your account is being deleted. Try again in a few minutes.")
)

const (
	stripeSource         = "stripe"
	stripeStatusPaid     = "paid"
	stripeStatusCanceled = "canceled"
	stripeLimitParam     = "limit"
	stripeStatusParam    = "status"
	stripeStatusActive   = "active"
)

type Target struct {
	Interval string
	Hostname string
}

func (t Target) URL() string {
	q := url.Values{"interval": {t.Interval}}
	if t.Hostname != "" {
		q.Set("hostname", t.Hostname)
	}
	return UpgradePath + "?" + q.Encode()
}

func (s *Service) Target(form url.Values) (Target, error) {
	target := Target{Interval: form.Get("interval"), Hostname: form.Get("hostname")}
	if target.Interval == "" {
		target.Interval = intervalYear
	}
	if !s.validTarget(target) {
		return Target{}, ErrInvalidRequest
	}
	return target, nil
}

func (s *Service) validTarget(target Target) bool {
	if target.Interval != intervalMonth && target.Interval != intervalYear {
		return false
	}
	if target.Hostname == "" {
		return true
	}
	label, ok := strings.CutSuffix(target.Hostname, "."+s.cfg.HostedDomain)
	return ok && s.cfg.HostedDomain != "" && label != "" && len(label) <= 63 &&
		label[0] != '-' && label[len(label)-1] != '-' &&
		!strings.ContainsFunc(label, func(r rune) bool {
			return r != '-' && (r < 'a' || r > 'z') && (r < '0' || r > '9')
		})
}

// Authorize rechecks the credential while the account row is locked.
type Authorize func(context.Context, *store.Queries) error

type Overview struct {
	Email, ComputerName string
	HostedURL           string
	Billing             plan.Billing
	HostedUsed          int64
	HostedLimit         int32
}

func (s *Service) Overview(
	ctx context.Context,
	accountID string,
	target Target,
	authorize Authorize,
) (Overview, error) {
	var result Overview
	err := s.accountTransaction(ctx, accountID, authorize, func(q *store.Queries, account store.AuthAccount) error {
		result.Email = account.Email
		computer, err := s.ownedHostedComputer(ctx, q, accountID, target.Hostname)
		if err != nil {
			return err
		}
		if computer.ID != "" {
			result.ComputerName, result.HostedURL = computer.Name, "https://"+target.Hostname
		}
		subscriptions, err := q.Subscriptions(ctx, accountID)
		if err != nil {
			return err
		}
		result.Billing = s.status(subscriptions, s.cfg.Now())
		if result.Billing.Plan == plan.Pro {
			result.HostedLimit = account.CloudRoutesMax
			result.HostedUsed, err = q.AccountHostedRouteUsage(ctx, accountID)
		}
		return err
	})
	return result, err
}

func (s *Service) Portal(ctx context.Context, accountID string, authorize Authorize) (string, error) {
	if s.cfg.Stripe == nil {
		return "", ErrUnavailable
	}
	var customer string
	err := s.accountTransaction(ctx, accountID, authorize, func(q *store.Queries, _ store.AuthAccount) error {
		subscriptions, err := q.Subscriptions(ctx, accountID)
		if err != nil {
			return err
		}
		customer = billingCustomer(subscriptions)
		if customer == "" {
			return errNoSubscription
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	// A portal session changes no stored state, so Stripe needs no open transaction.
	return s.cfg.Stripe.portal(ctx, customer, s.cfg.Issuer+UpgradePath)
}

func (s *Service) CompleteCheckout(
	ctx context.Context, accountID, id string, authorize Authorize,
) (Overview, error) {
	var result Overview
	if s.cfg.Stripe == nil {
		return result, ErrUnavailable
	}
	if !validStripeID(id, "cs_") {
		return result, ErrInvalidRequest
	}
	record, err := s.db.AccountBillingCheckout(ctx, accountID, id)
	if errors.Is(err, store.ErrNotFound) {
		return result, ErrInvalidRequest
	}
	if err != nil {
		return result, err
	}
	target := Target{Hostname: record.Hostname, Interval: record.Interval}
	result, err = s.Overview(ctx, accountID, target, authorize)
	if err != nil {
		return result, err
	}
	current, err := s.cfg.Stripe.checkout(ctx, id)
	if err != nil {
		return result, err
	}
	if current.ClientReference != accountID {
		return result, ErrInvalidRequest
	}
	if current.Status != stripeCheckoutComplete ||
		(current.PaymentStatus != stripeStatusPaid && current.PaymentStatus != "no_payment_required") {
		return result, ErrPaymentPending
	}
	if err := s.refreshSubscription(ctx, current.Subscription, stripeEvent{}, accountID); err != nil {
		return result, err
	}
	result, err = s.Overview(ctx, accountID, target, authorize)
	if err == nil && result.Billing.Plan != plan.Pro {
		err = ErrPaymentPending
	}
	return result, err
}

func (s *Service) ownedHostedComputer(
	ctx context.Context, q *store.Queries, accountID, hostname string,
) (store.ControlComputer, error) {
	if hostname == "" {
		return store.ControlComputer{}, nil
	}
	id, owner, err := q.FindBrowserComputer(ctx, hostname)
	if errors.Is(err, store.ErrAuthNotFound) || (err == nil && owner != accountID) {
		return store.ControlComputer{}, errComputerNotOwned
	}
	if err != nil {
		return store.ControlComputer{}, err
	}
	return q.ControlComputer(ctx, remoteproto.ComputerID(id))
}

func (s *Service) accountTransaction(
	ctx context.Context, accountID string, authorize Authorize, run func(*store.Queries, store.AuthAccount) error,
) error {
	return s.db.Transaction(ctx, func(q *store.Queries) error {
		account, err := q.LockAuthAccount(ctx, accountID)
		if errors.Is(err, store.ErrAuthNotFound) {
			return ErrUnauthorized
		}
		if err != nil {
			return err
		}
		switch account.State {
		case "suspended":
			return errSuspended
		case "deleting":
			return errDeleting
		}
		if authorize != nil {
			if err := authorize(ctx, q); err != nil {
				return err
			}
		}
		return run(q, account)
	})
}

func (s *Service) status(subscriptions []plan.Subscription, now time.Time) plan.Billing {
	return plan.BillingStatus(subscriptions, s.cfg.MonthlyPrice, s.cfg.AnnualPrice, now)
}

func billingCustomer(subscriptions []plan.Subscription) string {
	for _, sub := range subscriptions {
		if sub.Source == stripeSource && sub.CustomerID != "" {
			return sub.CustomerID
		}
	}
	return ""
}
