package browser

import (
	"context"
	"errors"
	"slices"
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
		err = failure(
			ErrorCodeProfileRuntimeConflict,
			"Resolve the browser profile blockers before you clear the data.",
		)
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
	result.Partial = result.ClosedTabs > 0
	cause, ok := errors.AsType[*Error](err)
	if !ok {
		cause = failure(ErrorCodeProfileRuntimeConflict, "The browser could not clear all profile data.")
	}
	detail := *cause
	detail.ClearResult = &result
	detail.Err = err
	return result, &detail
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
