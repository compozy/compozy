package session

import (
	"context"
	"errors"
	"strings"
)

// Lookup causes that prove the session cannot have a hosted pull request, as opposed
// to a transient failure that leaves delivery unknown.
const (
	endedEarlyLookupUnsupportedRemote = "unsupported_remote"
	endedEarlyLookupProviderDisabled  = "provider_disabled"
)

// sessionHasPullRequest records the branch the turn left checked out, reads the cached
// pull request, and refreshes the branch once, so a pull request opened during the turn
// counts as delivery. known is false when a transient failure leaves delivery unproven.
func (m *Manager) sessionHasPullRequest(ctx context.Context, info *Info) (delivered bool, known bool) {
	lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endedEarlyPullRequestTimeout)
	defer cancel()
	if err := m.saveSessionBranch(lookupCtx, info); err != nil {
		m.logger.WarnContext(ctx, "session: early-stop branch snapshot failed",
			"session_id", info.ID, "error", err)
		return false, false
	}
	return m.linkedPullRequest(lookupCtx, info)
}

// deliveredSinceSettlement checks the branch saved at settlement. A failed lookup proves
// no delivery, so the evidence from settlement stands.
func (m *Manager) deliveredSinceSettlement(ctx context.Context, info *Info) bool {
	lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endedEarlyPullRequestTimeout)
	defer cancel()
	delivered, _ := m.linkedPullRequest(lookupCtx, info)
	return delivered
}

func (m *Manager) linkedPullRequest(ctx context.Context, info *Info) (delivered bool, known bool) {
	views, err := m.SessionPullRequests(ctx, []*Info{info})
	if err == nil && views[info.ID].PullRequest != nil {
		return true, true
	}
	if err == nil && views[info.ID].Branch == "" {
		return false, true
	}
	refreshed, refreshErr := m.RefreshSessionPullRequest(ctx, info)
	if refreshErr != nil {
		known = pullRequestLookupConclusive(refreshErr, refreshed.Lookup.Cause)
		m.logger.WarnContext(ctx, "session: early-stop pull request lookup failed",
			"session_id", info.ID, "cause", refreshed.Lookup.Cause, "conclusive", known, "error", refreshErr)
		return false, known
	}
	return refreshed.PullRequest != nil, true
}

// pullRequestLookupConclusive accepts a failure that proves no hosted pull request can
// exist (no supported remote, no forge provider); timeouts and forge errors stay unknown.
func pullRequestLookupConclusive(err error, cause string) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	switch strings.TrimSpace(cause) {
	case endedEarlyLookupUnsupportedRemote, endedEarlyLookupProviderDisabled:
		return true
	default:
		return false
	}
}
