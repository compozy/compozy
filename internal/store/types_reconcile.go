package store

import "context"

type ReconcileResult struct {
	Indexed  []string
	Orphaned []string
	// Refused holds the sessions that a change reconcile could not write. Their catalog rows, if any, stay
	// unchanged.
	Refused []SessionReconcileRefusal
}

// SessionReconcileRefusal is one session that the catalog does not accept, with the reason.
type SessionReconcileRefusal struct {
	SessionID   string
	WorkspaceID string
	Err         error
}

// SessionChangeReconcileResult is a change reconcile's outcome together with the catalog rows it
// wrote. Each row in Written was read back inside the transaction that wrote it, in the shape
// ListSessions returns, so a caller can tell that row apart from one another writer left later.
type SessionChangeReconcileResult struct {
	ReconcileResult
	Written []SessionInfo
}

// SessionChangeReconciler reconciles the catalog against a session directory whose unchanged
// members were proven identical to an earlier reconcile instead of being read again. Catalog
// sessions that are neither changed nor unchanged are marked orphaned. A session that the catalog
// refuses does not stop the reconcile: the result names it.
type SessionChangeReconciler interface {
	ReconcileSessionChanges(
		ctx context.Context,
		changed []SessionInfo,
		unchanged []string,
	) (SessionChangeReconcileResult, error)
}
