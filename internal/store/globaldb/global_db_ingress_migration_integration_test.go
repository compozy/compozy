//go:build integration

package globaldb

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/ingress"
	"github.com/compozy/compozy/internal/store/telemetrydb"
)

// IT-002. Reopen a 0.7.8 database with live webhook bindings and exercise the migrated owners.
func TestIngressBindingGatewayUpgrade(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve binding generations and enforce the resource lifecycle after upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixThrough(t, "00218_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		const base = "https://hooks.example.test"
		const created = "2026-11-24T18:00:00Z"
		insertPrefixRow(t, prior, "gateway_endpoint_state", map[string]any{
			"tier": "public", "endpoint_url": base, "endpoint_generation": 3, "reachable": 1, "updated_at": created,
		})
		for _, id := range []string{"trigger-delete", "trigger-keep"} {
			insertPrefixRow(t, prior, "resource_records", map[string]any{
				"kind": "automation.trigger", "id": id, "version": 1, "scope_kind": "user",
				"owner_kind": "operator", "owner_id": "test", "source_kind": "dynamic", "source_id": "test",
				"spec_json":  `{"event":"webhook","endpoint_slug":"deploy","webhook_id":"wbh_existing"}`,
				"created_at": created, "updated_at": created,
			})
			insertPrefixRow(t, prior, "gateway_ingress_bindings", map[string]any{
				"subject_kind": "webhook_trigger", "subject_id": id, "scope_kind": "global",
				"endpoint_generation": 3, "confirmed_at": created,
			})
		}
		telemetry, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		bindErr := bindTelemetryDestination(ctx, prior, telemetry.DB())
		if err := errors.Join(bindErr, telemetry.Close(ctx), prior.Close()); err != nil {
			t.Fatal(err)
		}
		database, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := database.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		endpoint, err := database.GetIngressEndpoint(ctx)
		if err != nil || endpoint.URL != base || endpoint.Generation != 3 || !endpoint.Reachable {
			t.Fatalf("migrated endpoint = %+v, %v", endpoint, err)
		}
		bindings, err := database.ListIngressBindings(ctx)
		if err != nil || len(bindings) != 2 {
			t.Fatalf("migrated bindings = %+v, %v", bindings, err)
		}
		for i, want := range []string{"trigger-delete", "trigger-keep"} {
			got := bindings[i]
			if got.Subject.ID != want || got.EndpointGeneration != 3 || got.Scope != ingress.ScopeGlobal ||
				got.WorkspaceID != "" || got.ConfirmedAt.Format(time.RFC3339) != created {
				t.Fatalf("migrated binding %d = %+v", i, got)
			}
		}
		var triggerCount int
		if err := database.ReadDB().QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema
			WHERE type = 'trigger' AND name IN ('ingress_resource_delete', 'ingress_trigger_resource_identity_update')`).
			Scan(&triggerCount); err != nil || triggerCount != 2 {
			t.Fatalf("retained ingress triggers = %d, %v", triggerCount, err)
		}
		deleteIngressResourceRecord(ctx, t, database, "automation.trigger", "trigger-delete")
		assertNoIngressBindingRow(
			ctx,
			t,
			database,
			ingress.SubjectRef{Kind: ingress.SubjectWebhookTrigger, ID: "trigger-delete"},
		)

		manager, err := ingress.NewManager(database, nil, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		keep := ingress.SubjectRef{Kind: ingress.SubjectWebhookTrigger, ID: "trigger-keep"}
		if err := manager.AdmitDelivery(ctx, base, keep); err != nil {
			t.Fatalf("migrated binding refused at the same address: %v", err)
		}
	})
}
