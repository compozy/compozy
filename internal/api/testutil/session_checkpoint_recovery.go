package testutil

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const checkoutRecoveryPath = "/api/workspaces/ws-workspace/checkpoints/recover"

func runCheckoutRecovery(t *testing.T, router checkpointRouter) {
	t.Helper()
	t.Run("Should require operator acknowledgement for checkout recovery", func(t *testing.T) {
		t.Parallel()
		const path = checkoutRecoveryPath
		manager := checkpointManager()
		calls := 0
		ids := []string{"recovery-1", "recovery-2", "recovery-3"}
		manager.RecoverCheckoutRewindFn = func(
			_ context.Context, workspaceID, profileID, root, token string, acknowledge bool,
		) (session.CheckoutRecoveryResult, error) {
			calls++
			if workspaceID != "ws-workspace" || profileID != store.DefaultProfileID || root != "/workspace" ||
				token != checkpointToken || !acknowledge {
				t.Fatalf("recovery = %q %q %q %t", workspaceID, profileID, root, acknowledge)
			}
			return session.CheckoutRecoveryResult{
				AcknowledgedRecords: 3, AcknowledgedRecoveryIDs: ids, UnpinnedRefs: 2, PendingCleanupRefs: 1,
			}, nil
		}
		engine := router(t, manager, false)
		input := contract.CheckoutRewindRecoverRequest{
			CheckoutRoot: "/workspace", RecoveryToken: checkpointToken, Acknowledge: true,
		}
		body := MustJSONBody(t, input)
		rec := PerformRequestWithHeaders(
			t,
			engine,
			http.MethodPost,
			path,
			body,
			map[string]string{agentidentity.HeaderSessionID: "sess-123"},
		)
		if rec.Code != http.StatusForbidden || calls != 0 {
			t.Fatalf("agent recovery = %d %s, calls = %d", rec.Code, rec.Body, calls)
		}
		rec = PerformRequestWithHeaders(
			t,
			engine,
			http.MethodPost,
			path,
			body,
			map[string]string{"Authorization": "Bearer cpz_app_fixture"},
		)
		if rec.Code != http.StatusForbidden || calls != 0 {
			t.Fatalf("app recovery = %d %s, calls = %d", rec.Code, rec.Body, calls)
		}
		for _, invalid := range []contract.CheckoutRewindRecoverRequest{
			{CheckoutRoot: "/workspace", RecoveryToken: checkpointToken},
			{CheckoutRoot: "/workspace", Acknowledge: true},
			{CheckoutRoot: "/workspace", RecoveryToken: " ", Acknowledge: true},
			{CheckoutRoot: "relative", RecoveryToken: checkpointToken, Acknowledge: true},
		} {
			rec = PerformRequest(t, engine, http.MethodPost, path, MustJSONBody(t, invalid))
			requireCheckpointError(t, rec, http.StatusBadRequest, "invalid_request")
			if calls != 0 {
				t.Fatalf("invalid recovery reached the manager: %+v", invalid)
			}
		}
		rec = PerformRequest(t, engine, http.MethodPost, path, body)
		var response contract.CheckoutRewindRecoverResponse
		DecodeJSONResponse(t, rec, &response)
		if rec.Code != http.StatusOK || !response.Recovered || response.UnpinnedRefs != 2 ||
			response.AcknowledgedRecords != 3 || !slices.Equal(response.AcknowledgedRecoveryIDs, ids) ||
			response.PendingCleanupRefs != 1 ||
			response.CheckoutRoot != "/workspace" ||
			calls != 1 {
			t.Fatalf("recovery = %d %s, calls = %d", rec.Code, rec.Body, calls)
		}
	})
	for _, tc := range []struct {
		name string
		read bool
	}{
		{"Should return the new recovery token to a file reader", true},
		{"Should hide recovery details from a writer without read access", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			scopes := []remoteproto.Scope{remoteproto.ScopeFilesW}
			if tc.read {
				scopes = append(scopes, remoteproto.ScopeFilesR)
			}
			ctx := RemoteRequestContext(t, scopes...)
			manager := checkpointManager()
			manager.RecoverCheckoutRewindFn = func(
				_ context.Context, _, _, root, token string, acknowledge bool,
			) (session.CheckoutRecoveryResult, error) {
				if token != "old" || !acknowledge || root != "/workspace" {
					t.Fatalf("recovery request = %q %q %t", root, token, acknowledge)
				}
				return session.CheckoutRecoveryResult{}, &session.RewindError{
					Code: "rewind_plan_changed", Details: map[string]string{
						"recovery_checkout_root": root, "recovery_token": checkpointToken, "path": "private/file.go",
					},
				}
			}
			body := MustJSONBody(t, contract.CheckoutRewindRecoverRequest{
				CheckoutRoot: "/workspace", RecoveryToken: "old", Acknowledge: true,
			})
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, checkoutRecoveryPath, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router(t, manager, true).ServeHTTP(rec, req)
			failure := requireCheckpointError(t, rec, http.StatusConflict, "rewind_plan_changed")
			if failure.Details["refresh_preview"] != "true" ||
				(failure.Details["recovery_token"] == checkpointToken) != tc.read ||
				(failure.Details["recovery_checkout_root"] == "/workspace") != tc.read ||
				(!tc.read && len(failure.Details) != 1) {
				t.Fatalf("stale recovery details = %#v", failure.Details)
			}
		})
	}
}
