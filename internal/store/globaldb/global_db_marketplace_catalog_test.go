package globaldb

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/marketplace"
	"github.com/compozy/compozy/internal/marketplace/pluginsource"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestMarketplaceCatalogReopenAfterRestart(t *testing.T) {
	t.Parallel()

	t.Run("Should retain marketplace catalog entries and state after reopening", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		first, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(first) error = %v", err)
		}
		seedMarketplaceMigrationProjection(t, openMarketplaceMigrationStore(t, first))
		assertMarketplaceMigrationProjection(t, openMarketplaceMigrationStore(t, first))
		empty := &marketplace.Document{
			ManifestVersion: marketplace.ManifestVersion,
			FetchedAt:       time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC),
			SourceRef:       "github:example/empty", SourceKind: "custom", DocumentDigest: "document-digest",
			DocumentPath: ".claude-plugin/marketplace.json", Owner: "Example",
			Diagnostics: []pluginsource.Diagnostic{{Code: "invalid_plugin", Message: "Missing name"}},
		}
		catalog := openMarketplaceMigrationStore(t, first)
		generation, err := catalog.ConfigureSources(ctx, []marketplace.ResolvedSource{
			{
				Name:    marketplace.CompozyCatalogSource,
				Ref:     marketplace.CompozyCatalogRef,
				Kind:    marketplace.SourceKindFeed,
				Enabled: true,
			},
			{Name: "empty", Ref: empty.SourceRef, Kind: marketplace.SourceKindCustom, Enabled: true},
		}, "empty-fixture")
		if err != nil {
			t.Fatal(err)
		}
		if err := catalog.ReplaceSource(ctx, "empty", generation.Generation, empty); err != nil {
			t.Fatal(err)
		}
		before, err := catalog.SourceState(ctx, "empty")
		if err != nil {
			t.Fatal(err)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		second, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(second) error = %v", err)
		}
		t.Cleanup(func() {
			if err := second.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(second) error = %v", err)
			}
		})
		assertMarketplaceMigrationProjection(t, openMarketplaceMigrationStore(t, second))
		after, err := openMarketplaceMigrationStore(t, second).SourceState(ctx, "empty")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("empty source changed across restart: before=%#v after=%#v", before, after)
		}
	})
}
func openMarketplaceMigrationStore(t *testing.T, globalDB *GlobalDB) *marketplace.SQLiteStore {
	t.Helper()
	store, err := marketplace.NewSQLiteStore(globalDB)
	if err != nil {
		t.Fatalf("NewSQLiteStore() error = %v", err)
	}
	return store
}

func seedMarketplaceMigrationProjection(t *testing.T, store *marketplace.SQLiteStore) {
	t.Helper()
	fetchedAt := time.Date(2026, time.July, 13, 12, 0, 0, 0, time.UTC)
	document := &marketplace.Document{
		ManifestVersion: marketplace.ManifestVersion,
		GeneratedAt:     fetchedAt.Add(-time.Minute),
		FetchedAt:       fetchedAt,
		Entries: []marketplace.Entry{{
			EntryID:      "migration-fixture",
			Name:         "Migration fixture",
			Description:  "Proves the catalog projection survives restart",
			InstallSlug:  "compozy/migration-fixture",
			Version:      "1.0.0",
			DigestSHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			Tier:         "official",
			Payload:      json.RawMessage(`{"entry_id":"migration-fixture"}`),
		}},
	}
	generation, err := store.ConfigureSources(
		t.Context(),
		[]marketplace.ResolvedSource{
			{
				Name:    marketplace.CompozyCatalogSource,
				Ref:     marketplace.CompozyCatalogRef,
				Kind:    marketplace.SourceKindFeed,
				Enabled: true,
			},
		},
		"feed-fixture",
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceSource(
		testutil.Context(t),
		marketplace.CompozyCatalogSource,
		generation.Generation,
		document,
	); err != nil {
		t.Fatalf("ReplaceSource() error = %v", err)
	}
}

func assertMarketplaceMigrationProjection(t *testing.T, store *marketplace.SQLiteStore) {
	t.Helper()
	ctx := testutil.Context(t)
	page, err := store.BrowseSource(ctx, marketplace.CompozyCatalogSource, "", 0, 10)
	if err != nil {
		t.Fatalf("BrowseSource() error = %v", err)
	}
	if got, want := len(page.Entries), 1; got != want || page.Entries[0].EntryID != "migration-fixture" {
		t.Fatalf("BrowseSource() = %#v, want persisted migration fixture", page)
	}
	state, err := store.SourceState(ctx, marketplace.CompozyCatalogSource)
	if err != nil {
		t.Fatalf("SourceState() error = %v", err)
	}
	if state.EntryCount != 1 || state.Stale {
		t.Fatalf("SourceState() = %#v, want one fresh persisted row", state)
	}
}

// Invariant: one source replacement cannot prune another source or commit an obsolete generation.
// Owner: catalog repository transactions; canonical suite: global_db_marketplace_catalog_test.go (UT-008).
func TestMarketplaceCatalogSourceReplacement(t *testing.T) {
	t.Parallel()
	t.Run("Should replace concurrent sources and reject stale or invalid transactions", func(t *testing.T) {
		t.Parallel()
		db := openFreshTestGlobalDB(t)
		ctx := t.Context()
		at := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
		catalog := openMarketplaceMigrationStore(t, db)
		generation, err := catalog.ConfigureSources(ctx, []marketplace.ResolvedSource{
			{
				Name:    marketplace.CompozyCatalogSource,
				Ref:     marketplace.CompozyCatalogRef,
				Kind:    marketplace.SourceKindFeed,
				Enabled: true,
			},
			{Name: "team-plugins", Kind: marketplace.SourceKindCustom, Enabled: true},
		}, "concurrent-fixture")
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		failures := make(chan error, 2)
		for _, source := range []string{"compozy-catalog", "team-plugins"} {
			wg.Go(func() {
				failures <- catalog.ReplaceSource(ctx, source, generation.Generation, &marketplace.Document{
					ManifestVersion: marketplace.ManifestVersion, GeneratedAt: at, FetchedAt: at,
					Entries: []marketplace.Entry{{EntryID: "same", Name: source, Description: "preserved", InstallSlug: source + "/same", Payload: json.RawMessage(`{"entry_id":"same"}`)}},
				})
			})
		}
		wg.Wait()
		close(failures)
		for err := range failures {
			if err != nil {
				t.Fatal(err)
			}
		}
		rowsBefore, err := db.ListMarketplaceCatalogEntries(ctx, "team-plugins", 10)
		if err != nil || len(rowsBefore) != 1 {
			t.Fatalf("team rows=%#v err=%v", rowsBefore, err)
		}
		state, err := db.GetMarketplaceCatalogState(ctx, "compozy-catalog")
		if err != nil {
			t.Fatal(err)
		}
		configuration, err := db.ConfigureMarketplaceSources(ctx, []store.MarketplaceSourceDefinition{
			{Name: "compozy-catalog", Ref: marketplace.CompozyCatalogRef, Kind: marketplace.SourceKindFeed,
				Enabled: true, ConfigurationRevision: "changed-acquisition"},
			{Name: "team-plugins", Kind: marketplace.SourceKindCustom, Enabled: true},
		}, "changed-configuration")
		next := configuration.SourceGenerations["compozy-catalog"]
		if err != nil || next != state.Generation+1 {
			t.Fatalf("next=%d err=%v", next, err)
		}
		replacement := store.MarketplaceCatalogReplacement{
			Source:          "compozy-catalog",
			SourceRef:       marketplace.CompozyCatalogRef,
			Generation:      state.Generation,
			ManifestVersion: 2,
			GeneratedAt:     store.FormatTimestamp(at),
			FetchedAt:       store.FormatTimestamp(at),
		}
		if err := db.ReplaceMarketplaceCatalog(
			ctx,
			replacement,
		); !errors.Is(
			err,
			store.ErrMarketplaceCatalogGenerationStale,
		) {
			t.Fatalf("obsolete replacement err=%v", err)
		}
		replacement.Generation = next
		replacement.Entries = []store.MarketplaceCatalogEntry{
			{
				Source:      "compozy-catalog",
				EntryID:     "invalid",
				Name:        "Invalid",
				Description: "missing JSON",
				PayloadJSON: "not json",
				FetchedAt:   store.FormatTimestamp(at),
			},
		}
		if err := db.ReplaceMarketplaceCatalog(ctx, replacement); err == nil {
			t.Fatal("invalid transaction succeeded")
		}
		current, err := db.ListMarketplaceCatalogEntries(ctx, "compozy-catalog", 10)
		if err != nil || len(current) != 1 || current[0].EntryID != "same" {
			t.Fatalf("rollback rows=%#v err=%v", current, err)
		}
		other, err := db.ListMarketplaceCatalogEntries(ctx, "team-plugins", 10)
		if err != nil || !reflect.DeepEqual(other, rowsBefore) {
			t.Fatalf("other source=%#v err=%v", other, err)
		}
		replacement.Entries = nil
		replacement.Revision = "empty"
		if err := db.ReplaceMarketplaceCatalog(ctx, replacement); err != nil {
			t.Fatal(err)
		}
		current, err = db.ListMarketplaceCatalogEntries(ctx, "compozy-catalog", 10)
		if err != nil || len(current) != 0 {
			t.Fatalf("pruned source=%#v err=%v", current, err)
		}
		other, err = db.ListMarketplaceCatalogEntries(ctx, "team-plugins", 10)
		if err != nil || !reflect.DeepEqual(other, rowsBefore) {
			t.Fatalf("other source after prune=%#v err=%v", other, err)
		}
	})
}

// Invariant: concurrent replacements never pair a revision with another transaction's entries.
// Owner: catalog repository read transactions; canonical suite: global_db_marketplace_catalog_test.go (UT-068).
func TestMarketplaceCatalogSourceSnapshot(t *testing.T) {
	t.Parallel()
	t.Run("Should bind every concurrent read to one committed content revision", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openFreshTestGlobalDB(t)
		at := store.FormatTimestamp(time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC))
		configuration, err := db.ConfigureMarketplaceSources(
			ctx,
			[]store.MarketplaceSourceDefinition{
				{Name: "compozy-catalog", Ref: marketplace.CompozyCatalogRef, Kind: "feed", Enabled: true},
			},
			"snapshot-fixture",
		)
		if err != nil {
			t.Fatal(err)
		}
		replacement := func(revision string) store.MarketplaceCatalogReplacement {
			return store.MarketplaceCatalogReplacement{
				Source:    "compozy-catalog",
				SourceRef: marketplace.CompozyCatalogRef, Generation: configuration.Generation,
				Revision:        revision,
				ManifestVersion: 2,
				FetchedAt:       at,
				GeneratedAt:     at,
				Entries: []store.MarketplaceCatalogEntry{
					{Source: "compozy-catalog", EntryID: revision,
						Name: revision, Description: "Snapshot", PayloadJSON: "{}", FetchedAt: at},
				},
			}
		}
		if err := db.ReplaceMarketplaceCatalog(ctx, replacement("initial")); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		failures := make(chan error, 2)
		wg.Go(func() {
			for i := range 100 {
				if err := db.ReplaceMarketplaceCatalog(ctx, replacement(fmt.Sprintf("revision-%d", i))); err != nil {
					failures <- err
					return
				}
			}
		})
		wg.Go(func() {
			for range 100 {
				snapshot, err := db.ReadMarketplaceCatalogSnapshot(ctx, "compozy-catalog", 100)
				if err != nil {
					failures <- err
					return
				}
				if len(snapshot.Entries) != 1 || snapshot.Entries[0].EntryID != snapshot.State.Revision ||
					snapshot.State.EntryCount != 1 {
					failures <- fmt.Errorf("mixed snapshot: %#v", snapshot)
					return
				}
			}
		})
		wg.Wait()
		close(failures)
		for err := range failures {
			t.Error(err)
		}
	})
}

// Invariant: membership, identity fences and retained installation names change atomically.
// Owner: global marketplace transactions; canonical suite: global_db_marketplace_catalog_test.go.
func TestMarketplaceCatalogSourceConfiguration(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should preserve disabled rows and prevent removed or replaced sources from being recreated by a late writer",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openFreshTestGlobalDB(t)
			sources := []store.MarketplaceSourceDefinition{
				{Name: "compozy-catalog", Ref: marketplace.CompozyCatalogRef, Kind: "feed", Enabled: true},
				{Name: "team", Ref: "github:team/plugins", Kind: "custom", Enabled: true},
			}
			first, err := db.ConfigureMarketplaceSources(ctx, sources, "first")
			if err != nil {
				t.Fatal(err)
			}
			at := store.FormatTimestamp(time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC))
			projection := store.MarketplaceCatalogReplacement{
				Source:          "team",
				SourceRef:       sources[1].Ref,
				Kind:            "custom",
				Generation:      first.SourceGenerations["team"],
				ManifestVersion: 3,
				FetchedAt:       at,
				Entries: []store.MarketplaceCatalogEntry{
					{
						Source:      "team",
						EntryID:     "tool",
						Name:        "Tool",
						PayloadJSON: "{}",
						FetchedAt:   at,
						Installable: true,
					},
				},
			}
			if err := db.ReplaceMarketplaceCatalog(ctx, projection); err != nil {
				t.Fatal(err)
			}
			sources[1].Enabled = false
			disabled, err := db.ConfigureMarketplaceSources(ctx, sources, "disabled")
			if err != nil || disabled.Generation <= first.Generation ||
				disabled.SourceGenerations["compozy-catalog"] != first.SourceGenerations["compozy-catalog"] {
				t.Fatalf("disabled configuration = %+v, %v", disabled, err)
			}
			rows, err := db.ListMarketplaceCatalogEntries(ctx, "team", 10)
			if err != nil || len(rows) != 1 {
				t.Fatalf("disabled rows were lost: %+v, %v", rows, err)
			}
			snapshot, err := db.ReadMarketplaceCatalogSources(ctx, []string{"compozy-catalog", "team"}, 10)
			if err != nil || snapshot.Generation != disabled.Generation || len(snapshot.Sources[1].Entries) != 0 ||
				snapshot.Sources[1].State.EntryCount != 1 {
				t.Fatalf("disabled read snapshot = %+v, %v", snapshot, err)
			}
			projection.Generation = disabled.SourceGenerations["team"]
			if err := db.ReplaceMarketplaceCatalog(
				ctx,
				projection,
			); !errors.Is(
				err,
				store.ErrMarketplaceCatalogGenerationStale,
			) {
				t.Fatalf("disabled source accepted a refresh: %v", err)
			}
			removed, err := db.ConfigureMarketplaceSources(ctx, sources[:1], "removed")
			if err != nil {
				t.Fatal(err)
			}
			if err := db.ReplaceMarketplaceCatalog(
				ctx,
				projection,
			); !errors.Is(
				err,
				store.ErrMarketplaceCatalogGenerationStale,
			) {
				t.Fatalf("removed source was recreated: %v", err)
			}
			if err := db.MarkMarketplaceCatalogStale(
				ctx,
				"team",
				projection.Generation,
				"network",
				"old error",
			); !errors.Is(
				err,
				store.ErrMarketplaceCatalogGenerationStale,
			) {
				t.Fatalf("removed error state was recreated: %v", err)
			}
			sources[1].Enabled = true
			readded, err := db.ConfigureMarketplaceSources(ctx, sources, "readded")
			if err != nil || readded.Generation <= removed.Generation ||
				readded.SourceGenerations["team"] <= projection.Generation {
				t.Fatalf("readded fence = %+v, %v", readded, err)
			}
			if err := db.ReplaceMarketplaceCatalog(
				ctx,
				projection,
			); !errors.Is(
				err,
				store.ErrMarketplaceCatalogGenerationStale,
			) {
				t.Fatalf("old incarnation overwrote the new source: %v", err)
			}
			projection.Generation = readded.SourceGenerations["team"]
			projection.SourceRef = "github:other/plugins"
			if err := db.ReplaceMarketplaceCatalog(
				ctx,
				projection,
			); !errors.Is(
				err,
				store.ErrMarketplaceCatalogGenerationStale,
			) {
				t.Fatalf("wrong origin accepted: %v", err)
			}
			unchanged, err := db.ConfigureMarketplaceSources(ctx, sources, "readded")
			if err != nil || !reflect.DeepEqual(unchanged, readded) {
				t.Fatalf("no-op changed configuration: %+v, %v", unchanged, err)
			}
		},
	)
	t.Run("Should roll back a retained-name conflict and allow the same origin under a new name", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openFreshTestGlobalDB(t)
		source := store.MarketplaceSourceDefinition{
			Name:    "team",
			Ref:     "github:team/plugins",
			Kind:    "custom",
			Enabled: true,
		}
		first, err := db.ConfigureMarketplaceSources(ctx, []store.MarketplaceSourceDefinition{source}, "first")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO extensions (name,version,source,manifest_path,installed_at,checksum,provenance_json)
VALUES ('tool','1.0.0','marketplace','/managed/tool','2026-09-13T12:00:00Z','checksum','{"source_name":"team","source_ref":"github:team/plugins","entry_id":"tool"}')`,
		); err != nil {
			t.Fatal(err)
		}
		other := source
		other.Ref = "github:other/plugins"
		_, err = db.ConfigureMarketplaceSources(ctx, []store.MarketplaceSourceDefinition{other}, "conflict")
		retained, ok := errors.AsType[*store.MarketplaceSourceNameRetainedError](err)
		if !ok || !errors.Is(err, store.ErrMarketplaceSourceNameRetained) || retained.Source != "team" ||
			!reflect.DeepEqual(retained.RetainedBy, []string{"tool"}) {
			t.Fatalf("retained-name error = %#v", err)
		}
		preserved, err := db.GetMarketplaceCatalogState(ctx, "team")
		if err != nil || preserved.SourceRef != source.Ref || preserved.Generation != first.SourceGenerations["team"] {
			t.Fatalf("failed configuration changed source: %+v, %v", preserved, err)
		}
		current, err := db.ConfigureMarketplaceSources(ctx, []store.MarketplaceSourceDefinition{source}, "first")
		if err != nil || current.Generation != first.Generation {
			t.Fatalf("failed configuration advanced the committed generation: %+v, %v", current, err)
		}
		source.Name = "renamed"
		if _, err := db.ConfigureMarketplaceSources(
			ctx,
			[]store.MarketplaceSourceDefinition{source},
			"renamed",
		); err != nil {
			t.Fatal(err)
		}
		var provenance string
		if err := db.db.QueryRowContext(ctx, "SELECT provenance_json FROM extensions WHERE name = 'tool'").
			Scan(&provenance); err != nil {
			t.Fatal(err)
		}
		if provenance != `{"source_name":"team","source_ref":"github:team/plugins","entry_id":"tool"}` {
			t.Fatalf("source mutation rewrote installed provenance: %s", provenance)
		}
		if _, err := db.ConfigureMarketplaceSources(
			ctx,
			[]store.MarketplaceSourceDefinition{source, other},
			"reuse-old-name",
		); !errors.Is(
			err,
			store.ErrMarketplaceSourceNameRetained,
		) {
			t.Fatalf("removed name was reassigned while retained: %v", err)
		}
	})
}
