package providerproxy

import (
	"errors"
	"maps"
	"net/http"
	"time"
)

func (s *Service) markUsageAttempt(gen uint64, accountID string, returnAt *time.Time) bool {
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.routeGen != gen || !s.cfg.Enabled || s.client == nil {
		return false
	}
	st := s.ensureRecheckStateLocked(accountID)
	st.lastUsageCheckAt = now
	if returnAt != nil && !returnAt.After(now) {
		st.checkedReturnAt = copyTime(returnAt)
	}
	return true
}

func (s *Service) markUsageAttemptForTarget(gen uint64, a Account, returnAt *time.Time) bool {
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.routeGen != gen || !s.cfg.Enabled || s.client == nil {
		return false
	}
	matched := false
	for _, current := range s.info.Accounts {
		if current.ID == a.ID {
			matched = sameRecheckBlockTarget(a, current)
			break
		}
	}
	if !matched {
		return false
	}
	st := s.ensureRecheckStateLocked(a.ID)
	st.lastUsageCheckAt = now
	if returnAt != nil && !returnAt.After(now) {
		st.checkedReturnAt = copyTime(returnAt)
	}
	return true
}

func sameRecheckBlockTarget(before, current Account) bool {
	if before.Family != current.Family {
		return false
	}
	beforeAcct, beforeModels := quotaBlockTargets(before.Blocks)
	currentAcct, currentModels := quotaBlockTargets(current.Blocks)
	return beforeAcct == currentAcct && maps.Equal(beforeModels, currentModels)
}

func quotaBlockTargets(blocks []Block) (accountWide bool, models map[string]struct{}) {
	for _, b := range blocks {
		if !b.Quota {
			continue
		}
		if b.Model == "" {
			accountWide = true
			continue
		}
		if models == nil {
			models = map[string]struct{}{}
		}
		models[b.Model] = struct{}{}
	}
	return accountWide, models
}

func (s *Service) observeUsageResponse(gen uint64, accountID string, resp UpstreamResponse) {
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.routeGen != gen {
		return
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		st := s.ensureRecheckStateLocked(accountID)
		st.usageStrikes++
		delay := s.opt.UsageRateLimitFloor << min(max(st.usageStrikes-1, 0), 4)
		if resp.RetryAfter != nil {
			delay = max(delay, resp.RetryAfter.Sub(now))
		}
		st.usageCooldownUntil = now.Add(min(delay, s.opt.UsageRateLimitCap))
	case http.StatusOK:
		if st := s.recheckState[accountID]; st != nil {
			st.usageStrikes = 0
			st.usageCooldownUntil = time.Time{}
		}
	}
}

func (s *Service) markManagementRefused(gen uint64, p *Problem) {
	s.mu.Lock()
	if s.routeGen != gen || !s.cfg.Enabled || s.client == nil {
		s.mu.Unlock()
		return
	}
	beforeState := s.status.State
	subs := s.markManagementRefusedLocked(p)
	now := s.now().UTC()
	s.mu.Unlock()
	if beforeState != StateManagementKeyRefused {
		s.opt.Logger.Info("provider_proxy.state_changed", "state", StateManagementKeyRefused, "checked_at", now)
	}
	notifyProviders(subs)
}

func (s *Service) markManagementRefusedLocked(p *Problem) map[int]func(string) {
	errCopy := *p
	s.status.State = StateManagementKeyRefused
	s.status.Error = &errCopy
	s.status.Recheck.Available = false
	s.status.Recheck.Reason = RecheckReasonManagementKeyRefused
	return maps.Clone(s.subs)
}

func (s *Service) syncRecheckAccountsLocked(accounts []Account, now time.Time) {
	active := make(map[string]struct{}, len(accounts))
	for _, a := range accounts {
		active[a.ID] = struct{}{}
		eligible, _ := quotaOnlyBlocked(a, now, nil)
		st := s.recheckState[a.ID]
		if !eligible {
			if st != nil {
				st.firstBlockedAt = time.Time{}
				st.lastUsageCheckAt = time.Time{}
				st.checkedReturnAt = nil
			}
			continue
		}
		if st == nil {
			st = &accountRecheckState{}
			s.recheckState[a.ID] = st
		}
		if st.firstBlockedAt.IsZero() {
			st.firstBlockedAt = now
		}
	}
	for id, st := range s.recheckState {
		if _, ok := active[id]; ok {
			continue
		}
		cooldownActive := !st.usageCooldownUntil.IsZero() && now.Before(st.usageCooldownUntil)
		verifyCooldownActive := !st.lastVerifyFailedAt.IsZero() &&
			now.Before(st.lastVerifyFailedAt.Add(s.opt.RecheckFailureCooldown))
		if !cooldownActive && !verifyCooldownActive {
			delete(s.recheckState, id)
		}
	}
}

func (s *Service) nextAutoRecheck(now time.Time) (string, time.Time, bool) {
	now = now.UTC()
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.autoRecheckAllowedLocked() {
		return "", time.Time{}, false
	}
	var (
		chosenID  string
		chosenDue time.Time
		found     bool
	)
	for _, a := range s.info.Accounts {
		st := s.recheckState[a.ID]
		eligible, returnAt := quotaOnlyBlocked(a, now, checkedReturnFor(st))
		if !eligible {
			continue
		}
		due := s.accountDueAtLocked(st, returnAt, now)
		if !found || due.Before(chosenDue) || (due.Equal(chosenDue) && a.ID < chosenID) {
			chosenID = a.ID
			chosenDue = due
			found = true
		}
	}
	return chosenID, chosenDue, found
}

func (s *Service) autoRecheckAllowedLocked() bool {
	return s.cfg.Enabled &&
		s.cfg.RecheckAccounts &&
		s.info.Recheck &&
		!s.verifyMissing &&
		s.opt.QuotaAvailable != nil &&
		s.client != nil &&
		s.client.keys.management != "" &&
		s.status.State != StateManagementKeyRefused
}

func (s *Service) accountDueAtLocked(st *accountRecheckState, returnAt *time.Time, now time.Time) time.Time {
	base := now
	if st != nil {
		switch {
		case !st.lastUsageCheckAt.IsZero():
			base = st.lastUsageCheckAt
		case !st.firstBlockedAt.IsZero():
			base = st.firstBlockedAt
		}
	}
	due := base.Add(s.opt.RecheckUsageInterval)
	if returnAt != nil {
		candidate := returnAt.UTC()
		if candidate.Before(due) {
			due = candidate
		}
	}
	if st != nil {
		if !st.usageCooldownUntil.IsZero() && st.usageCooldownUntil.After(due) {
			due = st.usageCooldownUntil
		}
		if !st.lastVerifyFailedAt.IsZero() {
			verifyDue := st.lastVerifyFailedAt.Add(s.opt.RecheckFailureCooldown)
			if verifyDue.After(due) {
				due = verifyDue
			}
		}
	}
	return due
}

func (s *Service) ensureRecheckStateLocked(accountID string) *accountRecheckState {
	st := s.recheckState[accountID]
	if st == nil {
		st = &accountRecheckState{}
		s.recheckState[accountID] = st
	}
	return st
}

func checkedReturnFor(st *accountRecheckState) *time.Time {
	if st == nil {
		return nil
	}
	return st.checkedReturnAt
}

// quotaOnlyBlocked reports whether an account is eligible for automatic recheck (blocked only by quota)
// and returns the next unchecked expected return time, if any.
func quotaOnlyBlocked(a Account, now time.Time, checkedReturnAt *time.Time) (bool, *time.Time) {
	if a.State == AccountStateOff || a.State == AccountStateNeedsSignIn {
		return false, nil
	}
	hasQuota := false
	var earliest *time.Time
	for _, b := range a.Blocks {
		if !b.Quota {
			if b.RetryAt == nil || b.RetryAt.After(now) {
				return false, nil
			}
			continue
		}
		hasQuota = true
		if b.RetryAt == nil {
			continue
		}
		if checkedReturnAt != nil && !b.RetryAt.After(*checkedReturnAt) {
			continue
		}
		if earliest == nil || b.RetryAt.Before(*earliest) {
			earliest = copyTime(b.RetryAt)
		}
	}
	if !hasQuota {
		return false, nil
	}
	if earliest == nil && a.AvailableAt != nil &&
		(checkedReturnAt == nil || a.AvailableAt.After(*checkedReturnAt)) {
		earliest = copyTime(a.AvailableAt)
	}
	return true, earliest
}

func hasModelQuotaBlock(a Account) bool {
	for _, b := range a.Blocks {
		if b.Quota && b.Model != "" {
			return true
		}
	}
	return false
}

func problemCodeOrEmpty(err error) string {
	if p, ok := errors.AsType[*Problem](err); ok && p != nil {
		return p.Code
	}
	return ""
}

func notifyProviders(subs map[int]func(string)) {
	for _, id := range []string{ProviderClaude, ProviderCodex, ProviderAgy} {
		for _, fn := range subs {
			fn(id)
		}
	}
}
