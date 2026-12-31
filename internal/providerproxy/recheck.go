package providerproxy

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"time"
)

const (
	defaultRecheckUsageInterval   = 15 * time.Minute
	defaultRecheckFailureCooldown = 30 * time.Minute
	defaultUsageRateLimitFloor    = 5 * time.Minute
	defaultUsageRateLimitCap      = time.Hour

	recheckModeAuto   = "auto"
	recheckModeManual = "manual"

	recheckResultSuccess             = "success"
	recheckResultFailed              = "failed"
	recheckResultNotReady            = "not_ready"
	recheckResultRateLimited         = "rate_limited"
	recheckResultEndpointUnavailable = "endpoint_unavailable"
	recheckResultManagementRefused   = "management_key_refused"
	recheckResultCanceled            = "canceled"
	recheckResultStaleRoute          = "stale_route"
)

type accountRecheckState struct {
	firstBlockedAt     time.Time
	lastUsageCheckAt   time.Time
	checkedReturnAt    *time.Time
	lastVerifyFailedAt time.Time
	usageCooldownUntil time.Time
	usageStrikes       int
}

func (s *Service) ReadUsage(ctx context.Context, a Account) (UpstreamResponse, error) {
	return s.readAccountUsage(ctx, a, false)
}

// ReadAgyModels gets the model windows separately from the account quota summary.
func (s *Service) ReadAgyModels(ctx context.Context, a Account) (UpstreamResponse, error) {
	return s.readAccountUsage(ctx, a, true)
}

func (s *Service) readAccountUsage(ctx context.Context, a Account, models bool) (UpstreamResponse, error) {
	cl, current, gen, err := s.account(a.ID)
	if err != nil {
		return UpstreamResponse{}, err
	}
	if models && current.Family != ProviderAgy {
		return UpstreamResponse{}, ProblemForState(ReasonProviderUnsupported, "")
	}
	resp, err := cl.usage(ctx, current, models)
	if err != nil {
		if p, ok := errors.AsType[*Problem](err); ok && p.Code == ProblemCodeManagementKeyRefused {
			s.markManagementRefused(gen, p)
		}
		return UpstreamResponse{}, err
	}
	s.observeUsageResponse(gen, current.ID, resp)
	return resp, nil
}

// Recheck runs one manual account verification and immediately refreshes pool state on success.
func (s *Service) Recheck(ctx context.Context, id string) error {
	if err := s.recheckMu.LockContext(ctx); err != nil {
		return err
	}
	cl, a, gen, err := s.lookupManualRecheckTarget(id)
	if err != nil {
		s.recheckMu.Unlock()
		return err
	}
	verifyErr := cl.Verify(ctx, a)
	if ctx.Err() != nil {
		if isManagementKeyRefused(verifyErr) ||
			(cl.keys.management != "" && cl.gate.isRefused(cl.origin, cl.keys.management)) {
			s.markManagementRefused(gen, ProblemForState(StateManagementKeyRefused, ""))
		}
		s.recordRecheckEvent(a, recheckModeManual, recheckResultCanceled, "")
		s.recheckMu.Unlock()
		return ctx.Err()
	}
	polled, outErr := s.finishVerify(gen, cl, a, recheckModeManual, verifyErr)
	s.recheckMu.Unlock()
	if polled {
		if _, pollErr := s.Poll(ctx); pollErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.logPollError(pollErr)
		}
	}
	return outErr
}

func (s *Service) account(id string) (*client, Account, uint64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.cfg.Enabled {
		return nil, Account{}, 0, ProblemForState(StateUnreachable, s.cfg.BaseURL)
	}
	return s.managementAccountLocked(id)
}

func (s *Service) lookupManualRecheckTarget(id string) (*client, Account, uint64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.cfg.Enabled {
		return nil, Account{}, 0, ProblemForState(StateUnreachable, s.cfg.BaseURL)
	}
	cl, a, gen, err := s.managementAccountLocked(id)
	if err != nil {
		return nil, Account{}, 0, err
	}
	if a.State == AccountStateOff || a.State == AccountStateNeedsSignIn {
		return nil, Account{}, 0, ProblemForState(ReasonAccountRecheckIneligible, "")
	}
	return cl, a, gen, nil
}

func (s *Service) managementAccountLocked(id string) (*client, Account, uint64, error) {
	if s.cfg.ManagementKeyRef == "" {
		return nil, Account{}, 0, ProblemForState(ReasonManagementKeyMissing, "")
	}
	if s.client == nil || s.client.keys.management == "" {
		if s.status.State == StateManagementKeyRefused {
			return nil, Account{}, 0, ProblemForState(StateManagementKeyRefused, "")
		}
		if s.status.Error != nil {
			errCopy := *s.status.Error
			return nil, Account{}, 0, &errCopy
		}
		return nil, Account{}, 0, ProblemForState(StateUnreachable, s.cfg.BaseURL)
	}
	for _, a := range s.info.Accounts {
		if a.ID == id {
			return s.client, a, s.routeGen, nil
		}
	}
	if s.status.State == StateManagementKeyRefused {
		return nil, Account{}, 0, ProblemForState(StateManagementKeyRefused, "")
	}
	return nil, Account{}, 0, ProblemForState(ReasonAccountNotFound, "")
}

func (s *Service) recheckDue(ctx context.Context) bool {
	accountID, dueAt, ok := s.nextAutoRecheck(s.now())
	if !ok || s.now().Before(dueAt) {
		return false
	}
	s.autoRecheckAccount(ctx, accountID)
	return true
}

func (s *Service) autoRecheckAccount(ctx context.Context, accountID string) bool {
	if err := s.recheckMu.LockContext(ctx); err != nil {
		return false
	}
	cl, a, gen, returnAt, ok := s.prepareAutoRecheck(accountID)
	if !ok {
		s.recheckMu.Unlock()
		return false
	}
	resp, agyModels, proceed := s.readAutoRecheckUsage(ctx, cl, a, gen, returnAt)
	if !proceed {
		s.recheckMu.Unlock()
		return false
	}
	if !s.opt.QuotaAvailable(a.Family, resp.StatusCode, []byte(resp.Body), agyModels, a.Blocks) {
		s.recordRecheckEvent(a, recheckModeAuto, recheckResultNotReady, "")
		s.recheckMu.Unlock()
		return false
	}
	if !s.canVerifyAfterUsage(gen, a) {
		s.recheckMu.Unlock()
		return false
	}
	verifyErr := cl.Verify(ctx, a)
	if ctx.Err() != nil {
		if isManagementKeyRefused(verifyErr) ||
			(cl.keys.management != "" && cl.gate.isRefused(cl.origin, cl.keys.management)) {
			s.markManagementRefused(gen, ProblemForState(StateManagementKeyRefused, ""))
		}
		s.recordRecheckEvent(a, recheckModeAuto, recheckResultCanceled, "")
		s.recheckMu.Unlock()
		return false
	}
	polled, finishErr := s.finishVerify(gen, cl, a, recheckModeAuto, verifyErr)
	s.recheckMu.Unlock()
	if finishErr != nil {
		s.opt.Logger.Debug(
			"provider_proxy.auto_recheck_failed",
			"account_id", a.ID,
			"provider", a.Family,
			"code", problemCodeOrEmpty(finishErr),
		)
	}
	if polled {
		if _, pollErr := s.Poll(ctx); pollErr != nil && ctx.Err() == nil {
			s.logPollError(pollErr)
		}
		return true
	}
	return false
}

func (s *Service) prepareAutoRecheck(accountID string) (*client, Account, uint64, *time.Time, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.autoRecheckAllowedLocked() {
		return nil, Account{}, 0, nil, false
	}
	now := s.now().UTC()
	for _, a := range s.info.Accounts {
		if a.ID != accountID {
			continue
		}
		st := s.recheckState[a.ID]
		eligible, returnAt := quotaOnlyBlocked(a, now, checkedReturnFor(st))
		if !eligible {
			return nil, Account{}, 0, nil, false
		}
		dueAt := s.accountDueAtLocked(st, returnAt, now)
		if now.Before(dueAt) {
			return nil, Account{}, 0, nil, false
		}
		return s.client, a, s.routeGen, returnAt, true
	}
	return nil, Account{}, 0, nil, false
}

func (s *Service) readAutoRecheckUsage(
	ctx context.Context,
	cl *client,
	a Account,
	gen uint64,
	returnAt *time.Time,
) (UpstreamResponse, []byte, bool) {
	resp, err := cl.ReadUsage(ctx, a)
	if ctx.Err() != nil {
		s.recordRecheckEvent(a, recheckModeAuto, recheckResultCanceled, "")
		return UpstreamResponse{}, nil, false
	}
	if err != nil {
		s.handleAutoUsageError(gen, a, returnAt, err)
		return UpstreamResponse{}, nil, false
	}
	s.observeUsageResponse(gen, a.ID, resp)
	if resp.StatusCode == http.StatusTooManyRequests {
		s.markUsageAttempt(gen, a.ID, returnAt)
		s.recordRecheckEvent(a, recheckModeAuto, recheckResultRateLimited, "")
		return UpstreamResponse{}, nil, false
	}
	var agyModels []byte
	if a.Family == ProviderAgy && resp.StatusCode == http.StatusOK {
		var ok bool
		agyModels, ok = s.readAutoRecheckAgyModels(ctx, cl, a, gen, returnAt)
		if !ok {
			return UpstreamResponse{}, nil, false
		}
	}
	if !s.markUsageAttemptForTarget(gen, a, returnAt) {
		s.recordRecheckEvent(a, recheckModeAuto, recheckResultStaleRoute, "")
		return UpstreamResponse{}, nil, false
	}
	return resp, agyModels, true
}

func (s *Service) handleAutoUsageError(gen uint64, a Account, returnAt *time.Time, err error) {
	if p, ok := errors.AsType[*Problem](err); ok && p.Code == ProblemCodeManagementKeyRefused {
		s.markManagementRefused(gen, p)
		s.recordRecheckEvent(a, recheckModeAuto, recheckResultManagementRefused, p.Code)
		return
	}
	s.markUsageAttempt(gen, a.ID, returnAt)
	s.recordRecheckEvent(a, recheckModeAuto, recheckResultNotReady, problemCodeOrEmpty(err))
}

func (s *Service) readAutoRecheckAgyModels(
	ctx context.Context,
	cl *client,
	a Account,
	gen uint64,
	returnAt *time.Time,
) ([]byte, bool) {
	modelsResp, modelsErr := cl.usage(ctx, a, true)
	if ctx.Err() != nil {
		s.recordRecheckEvent(a, recheckModeAuto, recheckResultCanceled, "")
		return nil, false
	}
	if modelsErr != nil {
		if p, ok := errors.AsType[*Problem](modelsErr); ok && p.Code == ProblemCodeManagementKeyRefused {
			s.markManagementRefused(gen, p)
			s.recordRecheckEvent(a, recheckModeAuto, recheckResultManagementRefused, p.Code)
			return nil, false
		}
		if hasModelQuotaBlock(a) {
			s.markUsageAttempt(gen, a.ID, returnAt)
			s.recordRecheckEvent(a, recheckModeAuto, recheckResultNotReady, problemCodeOrEmpty(modelsErr))
			return nil, false
		}
		return nil, true
	}
	s.observeUsageResponse(gen, a.ID, modelsResp)
	switch modelsResp.StatusCode {
	case http.StatusTooManyRequests:
		s.markUsageAttempt(gen, a.ID, returnAt)
		s.recordRecheckEvent(a, recheckModeAuto, recheckResultRateLimited, "")
		return nil, false
	case http.StatusOK:
		return []byte(modelsResp.Body), true
	default:
		if hasModelQuotaBlock(a) {
			s.markUsageAttempt(gen, a.ID, returnAt)
			s.recordRecheckEvent(a, recheckModeAuto, recheckResultNotReady, "")
			return nil, false
		}
		return nil, true
	}
}

func (s *Service) canVerifyAfterUsage(gen uint64, a Account) bool {
	s.mu.RLock()
	if s.routeGen != gen || s.client == nil || !s.cfg.Enabled {
		s.mu.RUnlock()
		s.recordRecheckEvent(a, recheckModeAuto, recheckResultStaleRoute, "")
		return false
	}
	if !s.autoRecheckAllowedLocked() {
		s.mu.RUnlock()
		return false
	}
	now := s.now().UTC()
	if st := s.recheckState[a.ID]; st != nil && !st.lastVerifyFailedAt.IsZero() &&
		now.Before(st.lastVerifyFailedAt.Add(s.opt.RecheckFailureCooldown)) {
		s.mu.RUnlock()
		return false
	}
	for _, current := range s.info.Accounts {
		if current.ID == a.ID {
			if !sameRecheckBlockTarget(a, current) {
				s.mu.RUnlock()
				s.recordRecheckEvent(a, recheckModeAuto, recheckResultStaleRoute, "")
				return false
			}
			eligible, _ := quotaOnlyBlocked(current, now, nil)
			s.mu.RUnlock()
			return eligible
		}
	}
	s.mu.RUnlock()
	return false
}

func (s *Service) finishVerify(
	gen uint64,
	cl *client,
	a Account,
	mode string,
	verifyErr error,
) (bool, error) {
	now := s.now().UTC()
	var subs map[int]func(string)
	result := recheckResultSuccess
	reason := ""
	polled := false
	outErr := verifyErr

	s.mu.Lock()
	switch {
	case s.routeGen != gen || !s.cfg.Enabled || s.client == nil:
		result = recheckResultStaleRoute
		outErr = ProblemForState(StateUnreachable, cl.origin)
	case verifyErr != nil:
		if p, ok := errors.AsType[*Problem](verifyErr); ok {
			switch p.Code {
			case ProblemCodeUpdateRequired:
				s.verifyMissing = true
				s.info.Recheck = false
				s.status.Recheck.Available = false
				s.status.Recheck.Reason = RecheckReasonEndpointUnavailable
				subs = maps.Clone(s.subs)
				result = recheckResultEndpointUnavailable
				reason = RecheckReasonEndpointUnavailable
			case ProblemCodeManagementKeyRefused:
				subs = s.markManagementRefusedLocked(p)
				result = recheckResultManagementRefused
				reason = p.Code
			default:
				st := s.ensureRecheckStateLocked(a.ID)
				st.lastVerifyFailedAt = now
				result = recheckResultFailed
				reason = p.Code
			}
		} else {
			st := s.ensureRecheckStateLocked(a.ID)
			st.lastVerifyFailedAt = now
			result = recheckResultFailed
		}
	default:
		if st := s.recheckState[a.ID]; st != nil {
			st.lastVerifyFailedAt = time.Time{}
		}
		polled = true
	}
	s.recheckCounts[result]++
	s.mu.Unlock()

	s.logRecheckEvent(a, mode, result, reason)
	notifyProviders(subs)
	return polled, outErr
}

func (s *Service) recordRecheckEvent(a Account, mode, result, reason string) {
	s.mu.Lock()
	s.recheckCounts[result]++
	s.mu.Unlock()
	s.logRecheckEvent(a, mode, result, reason)
}

func (s *Service) logRecheckEvent(a Account, mode, result, reason string) {
	args := []any{
		"account_id", a.ID,
		"provider", a.Family,
		"mode", mode,
		"result", result,
	}
	if reason != "" {
		args = append(args, "reason", reason)
	}
	s.opt.Logger.Info("provider_proxy.account_recheck", args...)
}
