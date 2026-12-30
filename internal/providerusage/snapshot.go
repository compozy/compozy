package providerusage

import "math"

func clonePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
func cloneSnapshot(s Snapshot) Snapshot {
	s.Source = clonePointer(s.Source)
	s.Account = clonePointer(s.Account)
	s.Pool = clonePoolSummary(s.Pool)
	s.Accounts = clonePoolAccounts(s.Accounts)
	s.MeasuredAt = clonePointer(s.MeasuredAt)
	s.CheckedAt = clonePointer(s.CheckedAt)
	s.NextRefreshAt = clonePointer(s.NextRefreshAt)
	s.Error = cloneUsageError(s.Error)
	s.Windows = cloneWindows(s.Windows)
	s.Balances = cloneBalances(s.Balances)
	s.SpendCaps = cloneSpendCaps(s.SpendCaps)
	return s
}

func cloneUsageError(err *UsageError) *UsageError {
	cloned := clonePointer(err)
	if cloned != nil {
		cloned.RetryAfter = clonePointer(cloned.RetryAfter)
	}
	return cloned
}

func clonePoolSummary(pool *PoolSummary) *PoolSummary {
	cloned := clonePointer(pool)
	if cloned != nil {
		cloned.ReopensAt = clonePointer(cloned.ReopensAt)
	}
	return cloned
}

func clonePoolAccounts(accounts []PoolAccount) []PoolAccount {
	if accounts == nil {
		return nil
	}
	cloned := make([]PoolAccount, len(accounts))
	copy(cloned, accounts)
	for i := range cloned {
		a := &cloned[i]
		a.AvailableAt = clonePointer(a.AvailableAt)
		a.MeasuredAt = clonePointer(a.MeasuredAt)
		a.Error = cloneUsageError(a.Error)
		a.Windows = cloneWindows(a.Windows)
		a.Balances = cloneBalances(a.Balances)
		a.SpendCaps = cloneSpendCaps(a.SpendCaps)
	}
	return cloned
}

func cloneWindows(items []Window) []Window {
	windows := make([]Window, len(items))
	copy(windows, items)
	for i := range windows {
		w := &windows[i]
		w.DurationSeconds = clonePointer(w.DurationSeconds)
		w.UsedPercent = clonePointer(w.UsedPercent)
		w.Used = clonePointer(w.Used)
		w.Limit = clonePointer(w.Limit)
		w.ResetsAt = clonePointer(w.ResetsAt)
	}
	return windows
}

func cloneBalances(items []Balance) []Balance {
	balances := make([]Balance, len(items))
	copy(balances, items)
	for i := range balances {
		balances[i].ExpiresAt = clonePointer(balances[i].ExpiresAt)
	}
	return balances
}

func cloneSpendCaps(items []SpendCap) []SpendCap {
	caps := make([]SpendCap, len(items))
	copy(caps, items)
	for i := range caps {
		c := &caps[i]
		c.Limit = clonePointer(c.Limit)
		c.UsedPercent = clonePointer(c.UsedPercent)
		c.ResetsAt = clonePointer(c.ResetsAt)
		c.Enabled = clonePointer(c.Enabled)
	}
	return caps
}

func SelectTray(targets []Snapshot) *TraySignal {
	var signal *TraySignal
	for _, target := range targets {
		if target.Status != StatusOK && target.Status != StatusStale {
			continue
		}
		for _, w := range target.Windows {
			if w.UsedPercent == nil || math.IsNaN(*w.UsedPercent) || math.IsInf(*w.UsedPercent, 0) ||
				*w.UsedPercent < 0 {
				continue
			}
			percent := *w.UsedPercent
			if signal != nil && !tighterWindow(percent, w, signal) {
				continue
			}

			severity := SeverityNeutral
			if percent >= 100 {
				severity = SeverityExhausted
			} else if percent >= 80 {
				severity = SeverityWarning
			}
			signal = &TraySignal{
				ProviderID:  target.ProviderID,
				WindowID:    w.ID,
				Label:       target.ProviderName + " · " + w.Label,
				UsedPercent: percent,
				ResetsAt:    clonePointer(w.ResetsAt),
				Severity:    severity,
				Stale:       target.Status == StatusStale,
			}
		}
	}
	return signal
}

func tighterWindow(percent float64, w Window, signal *TraySignal) bool {
	if percent != signal.UsedPercent {
		return percent > signal.UsedPercent
	}
	return w.ResetsAt != nil && (signal.ResetsAt == nil || w.ResetsAt.Before(*signal.ResetsAt))
}
