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
	runOperatorRecovery(t, router)
	runStaleRecovery(t, router)
}

func runOperatorRecovery(t *testing.T, router checkpointRouter) {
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
			if workspaceID != "ws-workspace" || profileID != store.DefaultProfileID ||
				root != fixtureWorkspace ||
				token != checkpointToken || !acknowledge {
				t.Fatalf("recovery = %q %q %q %t", workspaceID, profileID, root, acknowledge)
			}
			return session.CheckoutRecoveryResult{
				AcknowledgedRecords: 3, AcknowledgedRecoveryIDs: ids, UnpinnedRefs: 2, PendingCleanupRefs: 1,
			}, nil
		}
		engine := router(t, manager, false)
		input := contract.CheckoutRewindRecoverRequest{
			CheckoutRoot: fixtureWorkspace, RecoveryToken: checkpointToken, Acknowledge: true,
		}
		body := MustJSONBody(t, input)
		rec := PerformRequestWithHeaders(
			t,
			engine,
			http.MethodPost,
			path,
			body,
			map[string]string{agentidentity.HeaderSessionID: checkpointSessionID},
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
		requireInvalidRecoveryRejected(t, engine)
		if calls != 0 {
			t.Fatalf("invalid recovery reached the manager %d times", calls)
		}
		rec = PerformRequest(t, engine, http.MethodPost, path, body)
		requireRecoveryReceipt(t, rec, ids, calls)
	})
}

func requireInvalidRecoveryRejected(t *testing.T, engine http.Handler) {
	t.Helper()
	for _, invalid := range []contract.CheckoutRewindRecoverRequest{
		{CheckoutRoot: fixtureWorkspace, RecoveryToken: checkpointToken},
		{CheckoutRoot: fixtureWorkspace, Acknowledge: true},
		{CheckoutRoot: fixtureWorkspace, RecoveryToken: " ", Acknowledge: true},
		{CheckoutRoot: "relative", RecoveryToken: checkpointToken, Acknowledge: true},
	} {
		rec := PerformRequest(t, engine, http.MethodPost, checkoutRecoveryPath, MustJSONBody(t, invalid))
		requireCheckpointError(t, rec, http.StatusBadRequest, "invalid_request")
	}
}

func runStaleRecovery(t *testing.T, router checkpointRouter) {
	t.Helper()
	for _, tc := range []struct {
		name string
		read bool
		root string
	}{
		{"Should return the new recovery token to a file reader", true, fixtureWorkspace},
		{"Should omit a sensitive path and preserve the recovery token", true, sensitiveCheckoutRoot},
		{"Should hide recovery details from a writer without read access", false, fixtureWorkspace},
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
				if token != checkpointStaleValue || !acknowledge || root != tc.root {
					t.Fatalf("recovery request = %q %q %t", root, token, acknowledge)
				}
				return session.CheckoutRecoveryResult{}, &session.RewindError{
					Code: checkpointPlanChanged, Details: map[string]string{
						"recovery_checkout_root": root, "recovery_token": checkpointToken,
						checkpointPathKey: checkpointPrivateFile,
					},
				}
			}
			body := MustJSONBody(t, contract.CheckoutRewindRecoverRequest{
				CheckoutRoot: tc.root, RecoveryToken: checkpointStaleValue, Acknowledge: true,
			})
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, checkoutRecoveryPath, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router(t, manager, true).ServeHTTP(rec, req)
			failure := requireCheckpointError(t, rec, http.StatusConflict, checkpointPlanChanged)
			wantRoot := ""
			if tc.read && tc.root == fixtureWorkspace {
				wantRoot = fixtureWorkspace
			}
			if failure.Details["refresh_preview"] != checkpointTrue ||
				(failure.Details["recovery_token"] == checkpointToken) != tc.read ||
				failure.Details["recovery_checkout_root"] != wantRoot ||
				(!tc.read && len(failure.Details) != 1) {
				t.Fatalf("stale recovery details = %#v", failure.Details)
			}
		})
	}
}

func requireRecoveryReceipt(t *testing.T, rec *httptest.ResponseRecorder, ids []string, calls int) {
	t.Helper()
	var response contract.CheckoutRewindRecoverResponse
	DecodeJSONResponse(t, rec, &response)
	if rec.Code != http.StatusOK || !response.Recovered || response.UnpinnedRefs != 2 ||
		response.AcknowledgedRecords != 3 || !slices.Equal(response.AcknowledgedRecoveryIDs, ids) ||
		response.PendingCleanupRefs != 1 ||
		response.CheckoutRoot != fixtureWorkspace ||
		calls != 1 {
		t.Fatalf("recovery = %d %s, calls = %d", rec.Code, rec.Body, calls)
	}
}
