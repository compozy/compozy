package browser

import (
	"context"
	"errors"
	"slices"
	"time"
)

type ProfileClearResult struct {
	ID           string   `json:"id"`
	Deleted      bool     `json:"deleted"`
	Cleared      bool     `json:"cleared"`
	AffectedTabs int      `json:"affected_tabs"`
	ClosedTabs   int      `json:"closed_tabs"`
	Blockers     []string `json:"blockers"`
	Partial      bool     `json:"partial"`
}

// The catalog transaction committed before the runtime cleanup failed.
type profileCleanupError struct{ error }

func (e *profileCleanupError) Unwrap() error { return e.error }

// ProfileClear reports the scope before the operator confirms and the effects after a failure.
func (m *Manager) ProfileClear(ctx context.Context, a Actor, id string, preview bool) (ProfileClearResult, error) {
	result := ProfileClearResult{ID: id, Blockers: []string{}}
	if err := profileOperator(a); err != nil {
		return result, err
	}
	if id == "" || id == profileIncognito {
		return result, invalidAction()
	}
	if err := m.runtimeAccess(ctx, a); err != nil {
		return result, err
	}
	if err := m.validateClearProfile(ctx, a, id); err != nil {
		return result, err
	}
	tabs, blockers := m.profileTabs(a, id)
	result.AffectedTabs = len(tabs)
	result.Blockers = blockers
	if preview {
		return result, nil
	}
	var err error
	if len(blockers) > 0 {
		err = profileBlocked()
	} else {
		err = m.ClearProfile(ctx, a, id)
	}
	remaining, _ := m.profileTabs(a, id)
	for tab := range tabs {
		if !remaining[tab] {
			result.ClosedTabs++
		}
	}
	result.Cleared = err == nil
	if err == nil {
		return result, nil
	}
	_, committed := errors.AsType[*profileCleanupError](err)
	result.Partial = committed || result.ClosedTabs > 0
	cause, ok := errors.AsType[*Error](err)
	if !ok {
		cause = failure(ErrorCodeProfileRuntimeConflict, "The browser could not clear all profile data.")
	}
	detail := *cause
	detail.ClearResult = &result
	detail.Err = err
	return result, &detail
}

func profileBlocked() error {
	return failure(
		ErrorCodeProfileRuntimeConflict,
		"Resolve the browser profile blockers before you clear the data.",
	)
}

// The catalog must not change until every page of the profile can close.
func (m *Manager) prepareProfileClear(ctx context.Context, a Actor, key ProcessKey) error {
	if _, blockers := m.profileTabs(a, key.BrowserProfile); len(blockers) > 0 {
		return profileBlocked()
	}
	if err := m.waitForProfileCloses(ctx, key); err != nil {
		return err
	}
	// A page can start a sign-in or a monitor during the wait.
	if _, blockers := m.profileTabs(a, key.BrowserProfile); len(blockers) > 0 {
		return profileBlocked()
	}
	return nil
}

// The caller holds the runtime gate, so only a close in progress can delay the clear.
// The process of a failed close can stay until idle cleanup. Report that conflict at once.
func (m *Manager) waitForProfileCloses(ctx context.Context, key ProcessKey) error {
	lease := m.cfg.Runtime.state.leases.lookup(key)
	if lease == nil {
		return nil
	}
	timer := time.NewTimer(m.cfg.Runtime.CleanupTimeout)
	defer timer.Stop()
	for {
		wait, err := m.pendingProfileClose(lease)
		if err != nil || wait == nil {
			return err
		}
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return closePending()
		}
	}
}

func closePending() error {
	return failure(
		ErrorCodeProfileRuntimeConflict,
		"A closed tab still uses this profile. Wait until its browser process stops, then clear the profile again.",
	)
}

// Close removes a tab from the manager before the driver releases its lease.
// A new incarnation of the same tab cannot account for the old reservation.
// A page that is still listed can return to ready without a lease change. Report it, do not wait.
func (m *Manager) pendingProfileClose(lease *ProfileLease) (wait <-chan struct{}, err error) {
	lease.mu.Lock()
	defer lease.mu.Unlock()
	lease.reapFailedClosesLocked()
	m.mu.Lock()
	defer m.mu.Unlock()
	for key := range lease.tabs {
		if t := m.tabs[key.id]; t != nil && t.pageKey() == key {
			if !t.ready {
				return nil, profileBlocked()
			}
			continue
		}
		if lease.closing[key] != nil {
			return nil, closePending()
		}
		if lease.closeChanged == nil {
			lease.closeChanged = make(chan struct{})
		}
		wait = lease.closeChanged
	}
	return wait, nil
}

// A preview must not create the default profile in a new CompozyOS profile.
func (m *Manager) validateClearProfile(ctx context.Context, a Actor, id string) error {
	if _, err := ValidateProfile("", id, false); err != nil {
		return err
	}
	rows, err := m.cfg.Runtime.state.store.Profiles(ctx, a.ProfileID)
	if err != nil {
		return err
	}
	if id != profileDefault && !slices.ContainsFunc(rows, func(row ProfileRecord) bool {
		return row.BrowserProfile == id
	}) {
		return failure(ErrorCodeInvalidRequest, "The browser profile does not exist.")
	}
	return nil
}

func (m *Manager) profileTabs(a Actor, id string) (map[string]bool, []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tabs := make(map[string]bool)
	blockers := []string{}
	for tab, t := range m.tabs {
		if t.owner.ProfileID != a.ProfileID || t.profile.BrowserProfile != id {
			continue
		}
		tabs[tab] = true
		switch {
		case !t.ready || m.removing[t.owner.WorkspaceID] != "":
			blockers = append(blockers, "transition")
		case t.loginPinned():
			blockers = append(blockers, "login")
		case t.watches.pinned():
			blockers = append(blockers, "monitor")
		}
	}
	for tab, d := range m.dormant {
		if d.profile == a.ProfileID && d.request.BrowserProfile == id {
			tabs[tab] = true
			if d.closing || m.removing[d.workspace] != "" {
				blockers = append(blockers, "transition")
			}
		}
	}
	if m.cfg.Runtime.state.profiles.Purges == nil {
		blockers = append(blockers, "purge_unavailable")
	}
	slices.Sort(blockers)
	return tabs, slices.Compact(blockers)
}
