//go:build !linux && !darwin

package agentimport

// A one-way rename cannot preserve a concurrent edit for rollback.
func exchange(_, _ string) error {
	return ErrConflict
}
