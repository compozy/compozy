package globaldb

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// The session can end between the worker read and admission. Check the same row
// under the queue writer so that the end trigger and the insert have one order.
func guardCredentialWake(ctx context.Context, exec globalSQLExecutor, sessionID, messageID string) error {
	key, ok := strings.CutPrefix(messageID, credential.WakePrefix)
	if !ok {
		return nil
	}
	id, status, ok := strings.Cut(key, ":")
	if !ok {
		return credential.ErrNotFound
	}
	q := sqlcgen.New(exec)
	r, err := q.CredentialRequestByID(ctx, id)
	if err != nil {
		return err
	}
	if r.SessionID != sessionID || r.Status != status || r.WakeState != credential.WakeDue {
		return credential.ErrAlreadyResolved
	}
	s, err := q.CredentialSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if s.State != globalDBSessionStateActive || s.ArchivedAt.Valid || s.ProfileID != r.ProfileID ||
		s.WorkspaceID != r.WorkspaceID {
		return credential.ErrSessionRequired
	}
	return nil
}
