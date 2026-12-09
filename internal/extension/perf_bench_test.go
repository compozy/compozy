package extensionpkg

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func BenchmarkExtensionToolProviderListAndResolve(b *testing.B) {
	benchmarkExtensionToolProviderListAndResolve(b, 16)
}

func BenchmarkExtensionToolProviderListAndResolveMany(b *testing.B) {
	benchmarkExtensionToolProviderListAndResolve(b, 128)
}

func benchmarkExtensionToolProviderListAndResolve(b *testing.B, count int) {
	b.Helper()
	b.ReportAllocs()

	registry, targetID := extensionBenchmarkToolRegistry(b, count)
	provider, err := NewExtensionToolProvider(registry, func() ExtensionToolRuntime {
		return nil
	})
	if err != nil {
		b.Fatalf("NewExtensionToolProvider() error = %v", err)
	}
	ctx := testutil.Context(b)
	scope := toolspkg.Scope{Operator: true}
	if _, err := provider.List(ctx, scope); err != nil {
		b.Fatal(err)
	}

	for b.Loop() {
		descriptors, err := provider.List(ctx, scope)
		if err != nil {
			b.Fatalf("List() error = %v", err)
		}
		if len(descriptors) != count {
			b.Fatalf("len(descriptors) = %d, want %d", len(descriptors), count)
		}
		if _, found, err := provider.Resolve(ctx, scope, targetID); err != nil || !found {
			b.Fatalf("Resolve(%q) = found %v, error %v; want found", targetID, found, err)
		}
	}
}

func BenchmarkExtensionManagerWorkspaceInventory(b *testing.B) {
	b.ReportAllocs()
	registry, _ := extensionBenchmarkToolRegistry(b, 128)
	infos, err := registry.List()
	if err != nil {
		b.Fatal(err)
	}
	manager := NewManager(registry)
	for index := range infos {
		manager.extensions[infos[index].Name] = &managedExtension{info: infos[index]}
	}
	for b.Loop() {
		if got := manager.ListForWorkspace("workspace-bench"); len(got) != len(infos) {
			b.Fatalf("ListForWorkspace() returned %d extensions, want %d", len(got), len(infos))
		}
	}
}

func extensionBenchmarkToolRegistry(b *testing.B, count int) (*Registry, toolspkg.ToolID) {
	b.Helper()

	dbPath := filepath.Join(b.TempDir(), "compozy-extension-tools.db")
	db, err := store.OpenSQLiteDatabase(testutil.Context(b), dbPath, func(ctx context.Context, db *sql.DB) error {
		return store.Apply(ctx, db, globaldb.MigrationStream())
	})
	if err != nil {
		b.Fatalf("OpenSQLiteDatabase() error = %v", err)
	}
	b.Cleanup(func() {
		if err := db.Close(); err != nil {
			b.Fatalf("db.Close() error = %v", err)
		}
	})

	registry := NewRegistry(db)
	var targetID toolspkg.ToolID
	for i := range count {
		name := fmt.Sprintf("bench-tool-%02d", i)
		dir := filepath.Join(b.TempDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatalf("os.MkdirAll(%q) error = %v", dir, err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, manifestJSONFileName),
			[]byte(extensionToolManifestJSON(name, "fake-extension", nil, nil, true)),
			0o600,
		); err != nil {
			b.Fatalf("os.WriteFile(%q manifest) error = %v", name, err)
		}
		manifest, err := LoadManifest(dir)
		if err != nil {
			b.Fatalf("LoadManifest(%q) error = %v", dir, err)
		}
		checksum, err := ComputeDirectoryChecksum(dir)
		if err != nil {
			b.Fatalf("ComputeDirectoryChecksum(%q) error = %v", dir, err)
		}
		if err := registry.Install(manifest, dir, checksum); err != nil {
			b.Fatalf("Install(%q) error = %v", name, err)
		}
		descriptors, err := ResolveManifestToolDescriptors(manifest)
		if err != nil {
			b.Fatalf("ResolveManifestToolDescriptors(%q) error = %v", name, err)
		}
		if len(descriptors) != 1 {
			b.Fatalf("len(descriptors for %q) = %d, want 1", name, len(descriptors))
		}
		targetID = descriptors[0].Tool.ID
	}
	return registry, targetID
}

func extensionBenchmarkText(size int) string {
	if size <= 0 {
		return ""
	}
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = byte('a' + (i % 26))
	}
	return string(buf)
}
