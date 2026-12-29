package daemon

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	apitest "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type sessionLabelManageSessions struct {
	apitest.StubSessionManager
	access    string
	editCalls int
}

func (s *sessionLabelManageSessions) Status(_ context.Context, id string) (*session.Info, error) {
	return &session.Info{
		ID:                       id,
		ProfileID:                store.DefaultProfileID,
		WorkspaceID:              "ws-1",
		EffectiveWorkspaceAccess: s.access, EffectivePermissions: "deny-all", State: session.StateActive,
	}, nil
}

func (s *sessionLabelManageSessions) EditLabelCatalog(
	_ context.Context,
	_ string,
	_ store.SessionLabelEdit,
) (store.SessionLabelResult, error) {
	s.editCalls++
	return store.SessionLabelResult{Revision: "c1"}, nil
}

func (s *sessionLabelManageSessions) ReadLabelCatalog(
	context.Context, string, bool, int, string,
) (store.SessionLabelCatalog, error) {
	return store.SessionLabelCatalog{}, nil
}

func (s *sessionLabelManageSessions) RootLabels(
	context.Context, store.LabelOwner,
) (store.RootLabels, error) {
	return store.RootLabels{}, nil
}

func (s *sessionLabelManageSessions) ChangeRootLabels(
	context.Context, store.LabelOwner, store.RootLabelChange,
) (store.RootLabels, error) {
	return store.RootLabels{}, nil
}

func TestSessionLabelManageWorkspaceAuthorityError(t *testing.T) {
	t.Parallel()

	const edit = `{"expected_revision":"c1","op":"create_label","name":"Type"}`

	t.Run("denied session reports workspace access denial, not schema invalid", func(t *testing.T) {
		t.Parallel()
		sessions := &sessionLabelManageSessions{access: ""}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Sessions: sessions, WorkspaceAccess: testReachPolicy(t, sessions)},
			nativeApproveAllPolicyInputs(),
		)

		_, err := registry.Call(t.Context(), toolspkg.Scope{
			SessionID: "sess-denied", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionLabelManage, Input: json.RawMessage(edit)})

		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		requireToolCode(t, err, toolspkg.ErrorCodeDenied)
		if sessions.editCalls != 0 {
			t.Fatalf("EditLabelCatalog calls = %d, want 0 after denial", sessions.editCalls)
		}
	})

	t.Run("unrestricted session is allowed", func(t *testing.T) {
		t.Parallel()
		sessions := &sessionLabelManageSessions{access: workspaceaccess.Unrestricted}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Sessions: sessions, WorkspaceAccess: testReachPolicy(t, sessions)},
			nativeApproveAllPolicyInputs(),
		)

		if _, err := registry.Call(t.Context(), toolspkg.Scope{
			SessionID: "sess-open", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionLabelManage, Input: json.RawMessage(edit)}); err != nil {
			t.Fatalf("unrestricted session call error = %v", err)
		}
		if sessions.editCalls != 1 {
			t.Fatalf("EditLabelCatalog calls = %d, want 1", sessions.editCalls)
		}
	})

	t.Run("operator scope is allowed", func(t *testing.T) {
		t.Parallel()
		sessions := &sessionLabelManageSessions{access: ""}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Sessions: sessions, WorkspaceAccess: testReachPolicy(t, sessions)},
			nativeApproveAllPolicyInputs(),
		)

		if _, err := registry.Call(t.Context(), toolspkg.Scope{
			Operator: true, ProfileID: store.DefaultProfileID,
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionLabelManage, Input: json.RawMessage(edit)}); err != nil {
			t.Fatalf("operator call error = %v", err)
		}
		if sessions.editCalls != 1 {
			t.Fatalf("EditLabelCatalog calls = %d, want 1", sessions.editCalls)
		}
	})
}

func TestSessionLabelManageToolInfoReflectsAuthority(t *testing.T) {
	t.Parallel()

	view := func(t *testing.T, access string, scope toolspkg.Scope) toolspkg.ToolView {
		t.Helper()
		sessions := &sessionLabelManageSessions{access: access}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Sessions: sessions, WorkspaceAccess: testReachPolicy(t, sessions)},
			nativeApproveAllPolicyInputs(),
		)
		v, err := registry.DiagnosticGet(t.Context(), scope, toolspkg.ToolIDSessionLabelManage)
		if err != nil {
			t.Fatalf("DiagnosticGet error = %v", err)
		}
		return v
	}

	t.Run("denied session is not callable and names workspace access denial", func(t *testing.T) {
		t.Parallel()
		v := view(t, "", toolspkg.Scope{SessionID: "sess-denied", ProfileID: store.DefaultProfileID})
		if v.Decision.Callable {
			t.Fatalf("Callable = true, want false for a session without the grant; decision=%+v", v.Decision)
		}
		if !slices.Contains(v.Decision.ReasonCodes, toolspkg.ReasonWorkspaceAccessDenied) {
			t.Fatalf("ReasonCodes = %v, want %s", v.Decision.ReasonCodes, toolspkg.ReasonWorkspaceAccessDenied)
		}
	})

	t.Run("unrestricted session is callable", func(t *testing.T) {
		t.Parallel()
		v := view(
			t,
			workspaceaccess.Unrestricted,
			toolspkg.Scope{SessionID: "sess-open", ProfileID: store.DefaultProfileID},
		)
		if !v.Decision.Callable {
			t.Fatalf("Callable = false, want true; reasons=%v", v.Decision.ReasonCodes)
		}
	})

	t.Run("operator scope is callable", func(t *testing.T) {
		t.Parallel()
		v := view(t, "", toolspkg.Scope{Operator: true, ProfileID: store.DefaultProfileID})
		if !v.Decision.Callable {
			t.Fatalf("Callable = false, want true; reasons=%v", v.Decision.ReasonCodes)
		}
	})
}

func TestSessionLabelManageAvailabilityRequiresLabelStore(t *testing.T) {
	t.Parallel()

	// A session manager that does not expose the label catalog store must stay
	// non-callable with the dependency reason, mirroring the handler's own
	// capability assertion.
	registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
		Sessions: &apitest.StubSessionManager{},
	}, nativeApproveAllPolicyInputs())

	v, err := registry.DiagnosticGet(
		t.Context(),
		toolspkg.Scope{Operator: true, ProfileID: store.DefaultProfileID},
		toolspkg.ToolIDSessionLabelManage,
	)
	if err != nil {
		t.Fatalf("DiagnosticGet error = %v", err)
	}
	if v.Decision.Callable {
		t.Fatalf("Callable = true, want false without the label store; decision=%+v", v.Decision)
	}
	if !slices.Contains(v.Decision.ReasonCodes, toolspkg.ReasonDependencyMissing) {
		t.Fatalf("ReasonCodes = %v, want %s", v.Decision.ReasonCodes, toolspkg.ReasonDependencyMissing)
	}
}

// TestSessionLabelManageHandlerPropagatesAuthorityError calls the handler
// directly, bypassing the registry availability gate, so the root-cause
// propagation inside sessionLabels is covered on its own.
func TestSessionLabelManageHandlerPropagatesAuthorityError(t *testing.T) {
	t.Parallel()

	sessions := &sessionLabelManageSessions{access: ""}
	native := &daemonNativeTools{
		deps: &daemonNativeToolsDeps{Sessions: sessions, WorkspaceAccess: testReachPolicy(t, sessions)},
	}

	_, err := native.sessionLabels(
		t.Context(),
		toolspkg.Scope{SessionID: "sess-denied", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1"},
		toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionLabelManage,
			Input:  json.RawMessage(`{"expected_revision":"c1","op":"create_label","name":"Type"}`),
		},
	)

	requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
	requireToolCode(t, err, toolspkg.ErrorCodeDenied)
	if sessions.editCalls != 0 {
		t.Fatalf("EditLabelCatalog calls = %d, want 0 after denial", sessions.editCalls)
	}
}
