//go:build integration

package globaldb

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

// Suite: global model-catalog pricing migration
// Invariant: v18 cached rows retain identity and legacy prices while new rates remain absent.
// Boundary IN: a production v18 GlobalDB prefix with one cached source row.
// Boundary OUT: head repository reads after close and reopen.
func TestGlobalDBModelCatalogPricingMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve cached model prices through the head upgrade", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(t, path, modelCatalogPricingMigrationPrefix(t))
		if err != nil {
			t.Fatalf("OpenSQLiteDatabase(v18 prefix) error = %v", err)
		}
		ctx := testutil.Context(t)
		assertTableExcludesColumns(t, prefixDB, "model_catalog_rows", []string{
			"cost_cache_read_per_million",
			"cost_cache_write_per_million",
			"cost_reasoning_per_million",
		})
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO model_catalog_sources (
		source_id, provider_id, source_kind, priority, refresh_state, row_count, stale
	) VALUES ('config', 'codex', 'config', 120, 'succeeded', 1, 0)`); err != nil {
			t.Fatalf("seed v18 model_catalog_sources error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO model_catalog_rows (
		source_id, provider_id, model_id, source_kind, priority,
		cost_input_per_million, cost_output_per_million
	) VALUES ('config', 'codex', 'gpt-5.4', 'config', 120, 1.25, 10.5)`); err != nil {
			t.Fatalf("seed v18 model_catalog_rows error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("prefixDB.Close() error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(v19 upgrade) error = %v", err)
		}
		ctx = testutil.Context(t)
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("Close(upgraded) error = %v", err)
		}
		reopened, err := OpenGlobalDB(testutil.Context(t), path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
		}
		ctx = testutil.Context(t)
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened) error = %v", err)
			}
		})

		rows, err := reopened.ListRows(ctx, modelcatalog.ListOptions{
			ProviderID: "codex", SourceID: "config", IncludeStale: true,
		})
		if err != nil {
			t.Fatalf("ListRows(after migration) error = %v", err)
		}
		if len(rows) != 1 || rows[0].SourceID != "config" || rows[0].ProviderID != "codex" ||
			rows[0].ModelID != "gpt-5.4" || rows[0].CostInputPerMillion == nil ||
			*rows[0].CostInputPerMillion != 1.25 || rows[0].CostOutputPerMillion == nil ||
			*rows[0].CostOutputPerMillion != 10.5 || rows[0].CostCacheReadPerMillion != nil ||
			rows[0].CostCacheWritePerMillion != nil || rows[0].CostReasoningPerMillion != nil {
			t.Fatalf("ListRows(after migration) = %#v, want preserved identity/legacy prices and nil new rates", rows)
		}
		status, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(global) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

// Suite: global model-catalog execution-context migration
// Invariant: provider-independent rows survive in global scope while scoped live observations are rediscovered.
// Boundary IN: a populated production 00095 GlobalDB prefix.
// Boundary OUT: head repository reads after close and reopen.
func TestGlobalDBModelCatalogExecutionContextMigration(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should preserve static rows and discard provider-live observations during the 00096 rebuild",
		func(t *testing.T) {
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			prefixDB, err := openGlobalMigrationPrefixDatabase(
				t,
				path,
				globalMigrationPrefixBefore(t, "00096_schema.sql"),
			)
			if err != nil {
				t.Fatalf("OpenSQLiteDatabase(00095 prefix) error = %v", err)
			}
			ctx := globalMigrationTestContext(t)
			liveSourceID := modelcatalog.SourceKindProviderLiveID("cursor")
			seedPreContextCatalogRow := func(sourceID string, sourceKind modelcatalog.SourceKind, modelID string) {
				t.Helper()
				if _, execErr := prefixDB.ExecContext(ctx, `INSERT INTO model_catalog_sources (
				source_id, provider_id, source_kind, priority, refresh_state, row_count, stale
			) VALUES (?, 'cursor', ?, 120, 'succeeded', 1, 0)`, sourceID, sourceKind); execErr != nil {
					t.Fatalf("seed 00095 model_catalog_sources(%s) error = %v", sourceID, execErr)
				}
				if _, execErr := prefixDB.ExecContext(ctx, `INSERT INTO model_catalog_rows (
				source_id, provider_id, model_id, source_kind, priority,
				display_name, supports_reasoning, default_reasoning_effort
			) VALUES (?, 'cursor', ?, ?, 120, ?, 1, 'high')`,
					sourceID,
					modelID,
					sourceKind,
					"Model "+modelID,
				); execErr != nil {
					t.Fatalf("seed 00095 model_catalog_rows(%s) error = %v", sourceID, execErr)
				}
				if _, execErr := prefixDB.ExecContext(ctx, `INSERT INTO model_catalog_reasoning_efforts (
				source_id, provider_id, model_id, effort, rank
			) VALUES (?, 'cursor', ?, 'high', 0)`, sourceID, modelID); execErr != nil {
					t.Fatalf("seed 00095 model_catalog_reasoning_efforts(%s) error = %v", sourceID, execErr)
				}
				transportModelID := modelID + "[effort=high,fast=true]"
				if _, execErr := prefixDB.ExecContext(ctx, `INSERT INTO model_catalog_transport_bindings (
				source_id, provider_id, model_id, transport_model_id,
				label, reasoning_effort, fast, thinking, rank
			) VALUES (?, 'cursor', ?, ?, ?, 'high', 1, 0, 0)`,
					sourceID,
					modelID,
					transportModelID,
					"High fast",
				); execErr != nil {
					t.Fatalf("seed 00095 model_catalog_transport_bindings(%s) error = %v", sourceID, execErr)
				}
				if _, execErr := prefixDB.ExecContext(ctx, `INSERT INTO model_catalog_options (
				source_id, provider_id, model_id, option_id,
				label, category, kind, current_value_id
			) VALUES (?, 'cursor', ?, 'context', 'Context', 'runtime', 'select', 'large')`,
					sourceID,
					modelID,
				); execErr != nil {
					t.Fatalf("seed 00095 model_catalog_options(%s) error = %v", sourceID, execErr)
				}
				if _, execErr := prefixDB.ExecContext(ctx, `INSERT INTO model_catalog_option_values (
				source_id, provider_id, model_id, option_id, value_id, label, rank
			) VALUES (?, 'cursor', ?, 'context', 'large', 'Large', 0)`, sourceID, modelID); execErr != nil {
					t.Fatalf("seed 00095 model_catalog_option_values(%s) error = %v", sourceID, execErr)
				}
				if _, execErr := prefixDB.ExecContext(ctx, `INSERT INTO model_catalog_transport_binding_selections (
				source_id, provider_id, model_id, transport_model_id, option_id, value_id
			) VALUES (?, 'cursor', ?, ?, 'context', 'large')`,
					sourceID,
					modelID,
					transportModelID,
				); execErr != nil {
					t.Fatalf("seed 00095 model_catalog_transport_binding_selections(%s) error = %v", sourceID, execErr)
				}
			}
			seedPreContextCatalogRow("config", modelcatalog.SourceKindConfig, "grok-static")
			seedPreContextCatalogRow(liveSourceID, modelcatalog.SourceKindProviderLive, "grok-live")
			if err := prefixDB.Close(); err != nil {
				t.Fatalf("prefixDB.Close() error = %v", err)
			}

			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatalf("OpenGlobalDB(00096 upgrade) error = %v", err)
			}
			ctx = globalMigrationTestContext(t)
			if err := upgraded.Close(ctx); err != nil {
				t.Fatalf("GlobalDB.Close(upgrade) error = %v", err)
			}
			reopened, err := OpenGlobalDB(ctx, path)
			if err != nil {
				t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
			}
			t.Cleanup(func() {
				if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
					t.Errorf("GlobalDB.Close(reopen) error = %v", closeErr)
				}
			})

			rows, err := reopened.ListRows(ctx, modelcatalog.ListOptions{
				ProviderID:       "cursor",
				SourceID:         "config",
				ExecutionContext: modelcatalog.GlobalCatalogExecutionContext(),
				SourceContexts: map[string]modelcatalog.CatalogExecutionContext{
					"config": modelcatalog.GlobalCatalogExecutionContext(),
				},
				IncludeAll:   true,
				IncludeStale: true,
			})
			if err != nil {
				t.Fatalf("ListRows(static after 00096) error = %v", err)
			}
			if len(rows) != 1 || rows[0].ModelID != "grok-static" ||
				!slices.Equal(
					rows[0].ReasoningEfforts,
					[]modelcatalog.ReasoningEffort{modelcatalog.ReasoningEffortHigh},
				) ||
				len(rows[0].ConfigOptions) != 1 || rows[0].ConfigOptions[0].CurrentValueID != "large" ||
				len(rows[0].ConfigOptions[0].Values) != 1 || rows[0].ConfigOptions[0].Values[0].ValueID != "large" ||
				len(rows[0].TransportBindings) != 1 ||
				rows[0].TransportBindings[0].TransportModelID != "grok-static[effort=high,fast=true]" ||
				len(rows[0].TransportBindings[0].OptionSelections) != 1 ||
				rows[0].TransportBindings[0].OptionSelections[0].ValueID != "large" {
				t.Fatalf("static rows after 00096 = %#v, want complete config row", rows)
			}

			var liveRecords int
			if err := reopened.db.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM model_catalog_sources WHERE source_id = ?) +
			(SELECT COUNT(*) FROM model_catalog_rows WHERE source_id = ?) +
			(SELECT COUNT(*) FROM model_catalog_reasoning_efforts WHERE source_id = ?) +
			(SELECT COUNT(*) FROM model_catalog_transport_bindings WHERE source_id = ?) +
			(SELECT COUNT(*) FROM model_catalog_options WHERE source_id = ?) +
			(SELECT COUNT(*) FROM model_catalog_option_values WHERE source_id = ?) +
			(SELECT COUNT(*) FROM model_catalog_transport_binding_selections WHERE source_id = ?)`,
				liveSourceID,
				liveSourceID,
				liveSourceID,
				liveSourceID,
				liveSourceID,
				liveSourceID,
				liveSourceID,
			).Scan(&liveRecords); err != nil {
				t.Fatalf("count provider-live records after 00096 error = %v", err)
			}
			if liveRecords != 0 {
				t.Fatalf("provider-live records after 00096 = %d, want 0 for rediscovery", liveRecords)
			}
		},
	)
}

func TestGlobalDBModelCatalogBindingSchemaUpgrade(t *testing.T) {
	t.Parallel()

	t.Run("Should upgrade the previous binding schema without changing existing selections", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00120_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := testutil.Context(t)
		contextID, err := modelcatalog.GlobalCatalogExecutionContext().ID()
		if err != nil {
			t.Fatal(err)
		}
		statements := []string{
			`INSERT OR IGNORE INTO model_catalog_execution_contexts(context_id,scope) VALUES (?, 'global')`,
			`INSERT INTO model_catalog_sources(context_id,source_id,provider_id,source_kind,priority,refresh_state)
             VALUES (?, 'config', 'claude', 'config', 120, 'succeeded')`,
			`INSERT INTO model_catalog_rows(context_id,source_id,provider_id,model_id,source_kind,priority)
             VALUES (?, 'config', 'claude', 'claude-fable-5-1', 'config', 120)`,
			`INSERT INTO model_catalog_transport_bindings(context_id,source_id,provider_id,model_id,transport_model_id,reasoning_effort,rank)
             VALUES (?, 'config', 'claude', 'claude-fable-5-1', 'claude-fable-5-1[1m]', 'low', 0)`,
		}
		for _, statement := range statements {
			if _, err := prefix.ExecContext(ctx, statement, contextID); err != nil {
				t.Fatal(err)
			}
		}
		if err := prefix.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := upgraded.Close(testutil.Context(t)); err != nil {
			t.Fatal(err)
		}
		reopened := openGlobalDBForTest(t, path)
		rows, err := reopened.ListRows(
			testutil.Context(t),
			modelcatalog.ListOptions{ProviderID: "claude", SourceID: "config", IncludeAll: true},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || len(rows[0].TransportBindings) != 1 {
			t.Fatalf("upgraded rows = %#v", rows)
		}
		binding := rows[0].TransportBindings[0]
		if binding.TransportModelID != "claude-fable-5-1[1m]" || binding.ReasoningEffort == nil ||
			*binding.ReasoningEffort != "low" || len(binding.ConfigOptions) != 0 {
			t.Fatalf(
				"upgraded binding = %#v; existing intent must survive and undiscovered options stay unknown",
				binding,
			)
		}
	})
}

func modelCatalogPricingMigrationPrefix(t *testing.T) store.MigrationStream {
	t.Helper()
	return globalMigrationPrefix(t,
		"00001_baseline.sql",
		"00002_schema.sql",
		"00003_schema.sql",
		"00004_schema.sql",
		"00005_schema.sql",
		"00006_schema.sql",
		"00007_schema.sql",
		"00008_network_participation.sql",
		"00009_automation_network_participation.sql",
		"00010_network_participation_hardening.sql",
		"00011_schema.sql",
		"00012_schema.sql",
		"00013_network_subscription_hard_cut.sql",
		"00014_network_task_status_projections.sql",
		"00015_schema.sql",
		"00016_schema.sql",
		"00017_schema.sql",
		"00018_schema.sql",
	)
}
