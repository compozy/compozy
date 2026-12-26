package extensionpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/extension/agentplugin"
	marketplacepkg "github.com/compozy/compozy/internal/marketplace"
	"github.com/compozy/compozy/internal/marketplace/pluginsource"
	registrypkg "github.com/compozy/compozy/internal/registry"
	"github.com/compozy/compozy/internal/store"
)

func TestPluginMarketplaceAcquisitionLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("Should update a renamed origin by digest and retain rollback and consent", testPluginMarketplaceUpdate)
	t.Run(
		"Should install approved cached Claude Code bytes offline and retain unverified origin across a source rename",
		func(t *testing.T) {
			t.Parallel()
			env := newRegistryTestEnv(t)
			homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
			if err != nil {
				t.Fatal(err)
			}
			req, resolver, root := pluginAcquisitionRequest(t)
			if err := os.RemoveAll(root); err != nil {
				t.Fatal(err)
			}
			preview, err := InspectMarketplacePackage(t.Context(), homePaths, req, "default")
			if err != nil {
				t.Fatal(err)
			}
			if preview.ResolvedRef != req.Plugin.Record.ResolvedRef || preview.Layout != req.Plugin.Record.Layout ||
				preview.DigestSHA256 != req.Plugin.Record.DigestSHA256 {
				t.Fatalf("offline inspection identity = %+v", preview)
			}
			info, err := InstallMarketplaceManaged(t.Context(), homePaths, env.registry, nil, req)
			if err != nil {
				t.Fatal(err)
			}
			if info.Name != "open-design" {
				t.Fatalf("installed name = %q, want the Claude Code manifest name", info.Name)
			}
			record := req.Plugin.Record
			if info.Provenance.SourceName != "team" || info.Provenance.SourceRef != record.SourceRef ||
				info.Provenance.EntryID != record.EntryID || info.Provenance.ResolvedRef != record.ResolvedRef ||
				info.Provenance.ArchiveDigestSHA256 != record.DigestSHA256 || info.Provenance.Layout != "claude-plugin" ||
				info.Provenance.ChecksumVerified || !info.Provenance.DigestMatched || !info.Provenance.AllowUnverified ||
				info.Provenance.RegistryTier != ExtensionRegistryTierUnverified {
				t.Fatalf("plugin provenance = %+v", info.Provenance)
			}
			req.Plugin.SourceName, req.Slug = "renamed-team", "renamed-team/tool"
			prepared, err := PrepareMarketplaceManagedInstall(t.Context(), homePaths, env.registry, nil, req)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := prepared.Close(); err != nil {
					t.Error(err)
				}
			})
			if err := prepared.ValidateReinstall(info); err != nil || !prepared.MatchesInstalled(info) {
				t.Fatalf("same-origin renamed acquisition was not recognized: %v", err)
			}
			foreign := *info
			foreign.Provenance.SourceRef = "github:other/marketplace"
			if err := prepared.ValidateReinstall(&foreign); !errors.Is(err, ErrExtensionNameConflict) {
				t.Fatalf("foreign origin conflict = %v", err)
			}
			entries, err := os.ReadDir(resolver.Sources.TempDir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("acquisition staging = %v, %v", entries, err)
			}
		},
	)
	t.Run("Should report changed live bytes without installing or caching them", func(t *testing.T) {
		t.Parallel()
		env := newRegistryTestEnv(t)
		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatal(err)
		}
		req, resolver, root := pluginAcquisitionRequest(t)
		if err := os.Remove(filepath.Join(resolver.Cache.Root, req.ExpectedDigest+".tar")); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(root, "tool", "README.md"), "Changed after listing")
		_, err = InstallMarketplaceManaged(t.Context(), homePaths, env.registry, nil, req)
		changed, ok := errors.AsType[*SourceChangedError](err)
		if !ok || changed.ListedDigest != req.ExpectedDigest || changed.FetchedDigest == req.ExpectedDigest ||
			len(changed.FetchedDigest) != 64 || !errors.Is(err, ErrExtensionSourceChanged) {
			t.Fatalf("changed live acquisition = %v", err)
		}
		installed, err := env.registry.List()
		if err != nil || len(installed) != 0 {
			t.Fatalf("changed source was installed: %v, %v", installed, err)
		}
		entries, err := os.ReadDir(resolver.Cache.Root)
		if err != nil || len(entries) != 0 {
			t.Fatalf("changed bytes were cached: %v, %v", entries, err)
		}
	})
	for _, scenario := range []string{"policy", "consent", "approval", "missing approval", "curated trust"} {
		t.Run("Should reject invalid "+scenario+" before creating managed staging", func(t *testing.T) {
			t.Parallel()
			env := newRegistryTestEnv(t)
			home := filepath.Join(t.TempDir(), "home")
			homePaths, err := compozyconfig.ResolveHomePathsFrom(home)
			if err != nil {
				t.Fatal(err)
			}
			req, _, _ := pluginAcquisitionRequest(t)
			var expected error
			switch scenario {
			case "policy":
				req.PolicyAllowsUnverified, expected = false, ErrExtensionUnverifiedPolicyBlocked
			case "consent":
				req.AllowUnverified, expected = false, ErrExtensionChecksumUnverified
			case "approval":
				req.ExpectedDigest, expected = strings.Repeat("0", 64), ErrExtensionSourceChanged
			case "missing approval":
				req.ExpectedDigest, expected = "", ErrManifestInvalid
			case "curated trust":
				req.Trust = &MarketplaceTrustEvidence{RegistryTier: ExtensionRegistryTierOfficial}
			}
			_, err = PrepareMarketplaceManagedInstall(t.Context(), homePaths, env.registry, nil, req)
			if err == nil || (expected != nil && !errors.Is(err, expected)) {
				t.Fatalf("%s refusal = %v", scenario, err)
			}
			if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("refused acquisition wrote the managed home: %v", err)
			}
		})
	}
}

func testPluginMarketplaceUpdate(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"success", "rollback", "consent", "origin"} {
		t.Run("Should preserve the plugin update contract for "+scenario, func(t *testing.T) {
			t.Parallel()
			env := newRegistryTestEnv(t)
			homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
			if err != nil {
				t.Fatal(err)
			}
			install, resolver, root := pluginAcquisitionRequest(t)
			before, err := InstallMarketplaceManaged(t.Context(), homePaths, env.registry, nil, install)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "tool", "README.md"), "Updated without changing semantic version")
			doc, err := resolver.Sources.Fetch(t.Context(), root)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := resolver.Sources.OpenSnapshot(t.Context(), doc)
			if err != nil {
				t.Fatal(err)
			}
			record, err := resolver.Resolve(t.Context(), doc, snapshot, doc.Plugins[0])
			if err := errors.Join(err, snapshot.Close()); err != nil {
				t.Fatal(err)
			}
			if record.DigestSHA256 == install.ExpectedDigest {
				t.Fatal("changed package retained old digest")
			}
			if err := os.RemoveAll(root); err != nil {
				t.Fatal(err)
			}
			plugin := &MarketplacePluginAcquisition{SourceName: "renamed", Record: record, Acquirer: resolver}
			req := MarketplaceUpdateRequest{
				Names:                  []string{before.Name},
				PolicyAllowsUnverified: true,
				AllowUnverified:        true,
				ResolvePlugin: func(_ context.Context, sourceRef, entryID, version string) (*MarketplacePluginAcquisition, error) {
					if sourceRef != before.Provenance.SourceRef || entryID != before.Provenance.EntryID ||
						version != "" {
						t.Errorf("update selected a different origin: %s/%s@%s", sourceRef, entryID, version)
					}
					return plugin, nil
				},
			}
			req.CheckOnly = true
			checked, err := UpdateMarketplaceManaged(t.Context(), homePaths, env.registry, nil, req, nil)
			if err != nil || len(checked) != 1 || checked[0].Status != MarketplaceUpdateStatusAvailable {
				t.Fatalf("digest-only update check = %+v, %v", checked, err)
			}
			req.CheckOnly = false
			var reload MutationReload
			var wantErr error
			switch scenario {
			case "rollback":
				wantErr = errors.New("publication rejected")
				reload = func(context.Context) error { return wantErr }
			case "consent":
				req.AllowUnverified = false
				wantErr = ErrExtensionChecksumUnverified
			case "origin":
				plugin.Record.SourceRef = "github:foreign/marketplace"
			}
			updated, err := UpdateMarketplaceManaged(t.Context(), homePaths, env.registry, nil, req, reload)
			if scenario != "success" {
				if err == nil || (wantErr != nil && !errors.Is(err, wantErr)) {
					t.Fatalf("update error = %v", err)
				}
				after, err := env.registry.Get(before.Name)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(before.Provenance, after.Provenance) || before.Checksum != after.Checksum {
					t.Fatalf("failed update replaced installed state: %+v", after)
				}
				return
			}
			if err != nil || len(updated) != 1 || updated[0].Status != MarketplaceUpdateStatusUpdated {
				t.Fatalf("update = %+v, %v", updated, err)
			}
			after, err := env.registry.Get(before.Name)
			if err != nil {
				t.Fatal(err)
			}
			if after.Provenance.SourceName != "renamed" || after.Provenance.SourceRef != record.SourceRef ||
				after.Provenance.EntryID != record.EntryID || after.Provenance.ResolvedRef != record.ResolvedRef ||
				after.Provenance.ArchiveDigestSHA256 != record.DigestSHA256 || !after.Provenance.DigestMatched ||
				after.Provenance.ChecksumVerified || after.Provenance.RegistryTier != ExtensionRegistryTierUnverified ||
				dereferenceOptionalString(after.RegistrySlug) != "renamed/tool" {
				t.Fatalf("updated provenance = %+v", after)
			}
			requireFileContains(
				t,
				filepath.Join(ManagedInstallPath(homePaths, before.Name), "README.md"),
				"Updated without changing semantic version",
			)
			current, err := UpdateMarketplaceManaged(t.Context(), homePaths, env.registry, nil, req, nil)
			if err != nil || len(current) != 1 || current[0].Status != MarketplaceUpdateStatusCurrent {
				t.Fatalf("repeat update = %+v, %v", current, err)
			}
		})
	}
}

func pluginAcquisitionRequest(t *testing.T) (MarketplaceInstallRequest, *pluginsource.Resolver, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(
		filepath.Join(root, "tool"),
		os.DirFS(filepath.Join("testdata", "client-plugins", "open-design")),
	); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "tool", ".claude-plugin", "plugin.json"), `{
	"$schema":"https://json.schemastore.org/claude-code-plugin-manifest.json",
	"name":"open-design","version":"1.0.0","mcpServers":"./.mcp.json"
}`)
	codex := filepath.Join(root, "tool", ".codex-plugin")
	if err := os.Mkdir(codex, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(codex, "plugin.json"), `{"name":"codex-sibling","version":"2.0.0"}`)
	writeFile(t, filepath.Join(root, "marketplace.json"), `{"plugins":[{"name":"tool","source":"./tool"}]}`)
	resolver := &pluginsource.Resolver{
		Cache:   &pluginsource.PackageCache{Root: t.TempDir()},
		Sources: pluginsource.Sources{TempDir: t.TempDir()},
	}
	doc, err := resolver.Sources.Fetch(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := resolver.Sources.OpenSnapshot(t.Context(), doc)
	if err != nil {
		t.Fatal(err)
	}
	record, err := resolver.Resolve(t.Context(), doc, snapshot, doc.Plugins[0])
	if err := errors.Join(err, snapshot.Close()); err != nil {
		t.Fatal(err)
	}
	return MarketplaceInstallRequest{
		Plugin: &MarketplacePluginAcquisition{SourceName: "team", Record: record, Acquirer: resolver},
		Slug:   "team/tool", ExpectedDigest: record.DigestSHA256, PolicyAllowsUnverified: true, AllowUnverified: true,
	}, resolver, root
}

type taggedLifecycleSource struct {
	*lifecycleSource
	commit string
}

func (s *taggedLifecycleSource) LatestVersion(context.Context, string) (string, string, error) {
	return s.latestVersion, s.commit, nil
}

type lifecycleSource struct {
	downloadErr   error
	lastDownload  registrypkg.DownloadOpts
	selectedAsset string
	name          string
	extensionName string
	slug          string
	latestVersion string
	archives      map[string][]byte
	expectedSHA   string
	closeErr      error
	closeCount    int
}

// Invariant: portable install does not create instance data, successful
// remove makes the deterministic key unreachable, and failed deletion either
// quarantines residue or fails the removal.
// Owner: managed extension lifecycle.
// Canonical suite: marketplace managed lifecycle tests.
func TestManagedAgentPluginDataLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should leave data absent at install and remove it with the extension", func(t *testing.T) {
		t.Parallel()
		env := newRegistryTestEnv(t)
		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		root := writeAgentPluginManifestFixture(t)
		manifest, err := LoadManifest(root)
		if err != nil {
			t.Fatalf("LoadManifest() error = %v", err)
		}
		checksum, err := ComputeDirectoryChecksum(root)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum() error = %v", err)
		}
		if err := InstallLocalManaged(homePaths, env.registry, manifest, root, checksum); err != nil {
			t.Fatalf("InstallLocalManaged() error = %v", err)
		}
		dataPath, err := homePaths.ExtensionDataPath(manifest.Name, "", "")
		if err != nil {
			t.Fatalf("ExtensionDataPath() error = %v", err)
		}
		if _, statErr := os.Stat(dataPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Stat(data after install) error = %v, want not-exist", statErr)
		}
		if err := os.MkdirAll(dataPath, 0o700); err != nil {
			t.Fatalf("MkdirAll(data) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(dataPath, "state.db"), []byte("state"), 0o600); err != nil {
			t.Fatalf("WriteFile(data) error = %v", err)
		}
		removed, err := RemoveManagedExtension(t.Context(), homePaths, env.registry, manifest.Name, nil, nil)
		if err != nil {
			t.Fatalf("RemoveManagedExtension() error = %v", err)
		}
		if removed.Status != managedRemoveStatusRemoved {
			t.Fatalf("RemoveManagedExtension() = %#v, want removed", removed)
		}
		if _, statErr := os.Stat(dataPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Stat(data after remove) error = %v, want not-exist", statErr)
		}
	})

	t.Run("Should quarantine residue when direct deletion fails", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		dataPath := filepath.Join(root, "portable")
		if err := os.Mkdir(dataPath, 0o700); err != nil {
			t.Fatalf("Mkdir(data) error = %v", err)
		}
		fixedNow := time.Date(2026, 8, 15, 12, 0, 0, 123, time.UTC)
		staged, err := stageExtensionDataPath(dataPath, extensionDataRemovalOps{
			removeAll: func(string) error { return errors.New("injected delete failure") },
			rename:    os.Rename,
			now:       func() time.Time { return fixedNow },
		})
		if err != nil {
			t.Fatal(err)
		}
		cleanup, err := staged.commit()
		if err == nil || !cleanup.quarantined {
			t.Fatalf("staged data commit = %#v, %v; want quarantined warning", cleanup, err)
		}
		if _, statErr := os.Stat(dataPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Stat(reachable data) error = %v, want not-exist", statErr)
		}
		if _, statErr := os.Stat(cleanup.quarantinePath); statErr != nil {
			t.Fatalf("Stat(quarantine) error = %v", statErr)
		}
	})

	t.Run("Should fail when deletion and quarantine both fail", func(t *testing.T) {
		t.Parallel()
		dataPath := filepath.Join(t.TempDir(), "portable")
		if err := os.Mkdir(dataPath, 0o700); err != nil {
			t.Fatalf("Mkdir(data) error = %v", err)
		}
		_, err := stageExtensionDataPath(dataPath, extensionDataRemovalOps{
			removeAll: func(string) error { return errors.New("injected delete failure") },
			rename:    func(string, string) error { return errors.New("injected quarantine failure") },
			now:       time.Now,
		})
		if err == nil {
			t.Fatalf("stageExtensionDataPath() error = %v; want failure before deletion", err)
		}
		if _, statErr := os.Stat(dataPath); statErr != nil {
			t.Fatalf("Stat(reachable data after failed remove) error = %v", statErr)
		}
	})

	// Invariant: a failed durable retirement restores package and plugin data, even after cancellation.
	// Owner: managed removal transaction; canonical suite: TestManagedAgentPluginDataLifecycle.
	t.Run("Should restore staged data and registry when durable retirement fails", func(t *testing.T) {
		t.Parallel()
		env := newRegistryTestEnv(t)
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		root := writeAgentPluginManifestFixture(t)
		manifest, err := LoadManifest(root)
		if err != nil {
			t.Fatal(err)
		}
		checksum, err := ComputeDirectoryChecksum(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := InstallLocalManaged(homePaths, env.registry, manifest, root, checksum); err != nil {
			t.Fatal(err)
		}
		// The uninstall cascade must not enable a disabled named Profile on rollback.
		financeID := insertActiveRegistryProfile(t, env, "finance")
		marketingID := insertActiveRegistryProfile(t, env, "marketing")
		if err := env.registry.SetEnabledForProfile(manifest.Name, financeID, false); err != nil {
			t.Fatal(err)
		}
		markers := []struct {
			name, profileID string
			created         sql.NullBool
		}{
			{"finance", financeID, sql.NullBool{Bool: true, Valid: true}},
			{"marketing", marketingID, sql.NullBool{Valid: true}},
			{"legacy", insertActiveRegistryProfile(t, env, "legacy"), sql.NullBool{}},
		}
		for _, marker := range markers {
			if _, err := env.db.ExecContext(
				t.Context(),
				`INSERT INTO extension_profile_markers(extension_name, profile_name, created_profile_id, created_at, created_by_extension) VALUES (?, ?, ?, '2026-09-12T00:00:00Z', ?)`,
				manifest.Name,
				marker.name,
				marker.profileID,
				marker.created,
			); err != nil {
				t.Fatal(err)
			}
		}

		dataPath, err := homePaths.ExtensionDataPath(manifest.Name, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dataPath, 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dataPath, "state"), "preserve-on-commit-error")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		reloads := 0
		sentinel := errors.New("durable retirement failed")
		_, err = RemoveManagedExtension(ctx, homePaths, env.registry, manifest.Name, func(ctx context.Context) error {
			reloads++
			if ctx.Err() != nil {
				t.Fatal("rollback reload inherited canceled request")
			}
			if reloads == 2 {
				for id, want := range map[string]bool{financeID: false, marketingID: true} {
					enabled, err := env.registry.IsEnabledForProfile(manifest.Name, id)
					if err != nil || enabled != want {
						t.Fatalf("profile %s changed before rollback publication: enabled=%t err=%v", id, enabled, err)
					}
				}
				for _, marker := range markers {
					var profileID, createdAt string
					var created sql.NullBool
					if err := env.db.QueryRowContext(ctx, `SELECT created_profile_id, created_at, created_by_extension FROM extension_profile_markers WHERE extension_name = ? AND profile_name = ?`, manifest.Name, marker.name).
						Scan(&profileID, &createdAt, &created); err != nil ||
						profileID != marker.profileID ||
						created != marker.created ||
						createdAt != "2026-09-12T00:00:00Z" {
						t.Fatalf(
							"profile %s provenance changed: %q %q %+v %v",
							marker.name,
							profileID,
							createdAt,
							created,
							err,
						)
					}
				}
			}

			return nil
		}, func(context.Context) error {
			if _, err := os.Stat(dataPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("plugin data not staged before commit")
			}
			cancel()
			return sentinel
		})
		if !errors.Is(err, sentinel) || reloads != 2 {
			t.Fatalf("removal=%v reloads=%d", err, reloads)
		}
		if _, err := env.registry.Get(manifest.Name); err != nil {
			t.Fatal(err)
		}
		requireFileContains(t, filepath.Join(dataPath, "state"), "preserve-on-commit-error")
		if _, err := os.Stat(ManagedInstallPath(homePaths, manifest.Name)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should complete removal with quarantined data and allow a clean reinstall", func(t *testing.T) {
		t.Parallel()
		env := newRegistryTestEnv(t)
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		root := writeAgentPluginManifestFixture(t)
		manifest, err := LoadManifest(root)
		if err != nil {
			t.Fatalf("LoadManifest() error = %v", err)
		}
		checksum, err := ComputeDirectoryChecksum(root)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum() error = %v", err)
		}
		if err := InstallLocalManaged(homePaths, env.registry, manifest, root, checksum); err != nil {
			t.Fatalf("InstallLocalManaged() error = %v", err)
		}
		dataPath, err := homePaths.ExtensionDataPath(manifest.Name, "", "")
		if err != nil {
			t.Fatalf("ExtensionDataPath() error = %v", err)
		}
		if err := os.MkdirAll(dataPath, 0o700); err != nil {
			t.Fatalf("MkdirAll(data) error = %v", err)
		}
		writeFile(t, filepath.Join(dataPath, "state"), "old")
		fixedNow := time.Date(2026, 8, 15, 13, 0, 0, 0, time.UTC)
		removed, err := removeManagedExtensionWithDataOps(
			t.Context(),
			homePaths,
			env.registry,
			manifest.Name,
			nil,
			extensionDataRemovalOps{
				removeAll: func(string) error { return errors.New("injected delete failure") },
				rename:    os.Rename,
				now:       func() time.Time { return fixedNow },
			},
			nil,
		)
		if err != nil || len(removed.Warnings) != 1 {
			t.Fatalf("removeManagedExtensionWithDataOps() = %#v, %v; want completed with warning", removed, err)
		}
		if _, statErr := os.Stat(dataPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Stat(reachable data) error = %v, want not-exist", statErr)
		}
		quarantine := fmt.Sprintf("%s.compozy-quarantine-%d", dataPath, fixedNow.UnixNano())
		if _, statErr := os.Stat(quarantine); statErr != nil {
			t.Fatalf("Stat(quarantine) error = %v", statErr)
		}
		if err := InstallLocalManaged(homePaths, env.registry, manifest, root, checksum); err != nil {
			t.Fatalf("InstallLocalManaged(reinstall) error = %v", err)
		}
		if _, statErr := os.Stat(dataPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Stat(data after reinstall) error = %v, want clean absent data", statErr)
		}
	})

	t.Run("Should restore the instance when deletion and quarantine both fail", func(t *testing.T) {
		t.Parallel()
		env := newRegistryTestEnv(t)
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		root := writeAgentPluginManifestFixture(t)
		manifest, err := LoadManifest(root)
		if err != nil {
			t.Fatalf("LoadManifest() error = %v", err)
		}
		checksum, err := ComputeDirectoryChecksum(root)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum() error = %v", err)
		}
		if err := InstallLocalManaged(homePaths, env.registry, manifest, root, checksum); err != nil {
			t.Fatalf("InstallLocalManaged() error = %v", err)
		}
		dataPath, err := homePaths.ExtensionDataPath(manifest.Name, "", "")
		if err != nil {
			t.Fatalf("ExtensionDataPath() error = %v", err)
		}
		if err := os.MkdirAll(dataPath, 0o700); err != nil {
			t.Fatalf("MkdirAll(data) error = %v", err)
		}
		writeFile(t, filepath.Join(dataPath, "state"), "preserve")
		_, err = removeManagedExtensionWithDataOps(
			t.Context(),
			homePaths,
			env.registry,
			manifest.Name,
			nil,
			extensionDataRemovalOps{
				removeAll: func(string) error { return errors.New("injected delete failure") },
				rename:    func(string, string) error { return errors.New("injected quarantine failure") },
				now:       time.Now,
			},
			nil,
		)
		if err == nil {
			t.Fatal("removeManagedExtensionWithDataOps(double failure) error = nil, want failure")
		}
		if _, getErr := env.registry.Get(manifest.Name); getErr != nil {
			t.Fatalf("registry.Get(restored) error = %v", getErr)
		}
		if _, statErr := os.Stat(ManagedInstallPath(homePaths, manifest.Name)); statErr != nil {
			t.Fatalf("Stat(restored install) error = %v", statErr)
		}
		if data, readErr := os.ReadFile(
			filepath.Join(dataPath, "state"),
		); readErr != nil ||
			string(data) != "preserve" {
			t.Fatalf("restored data = %q, %v; want preserve", data, readErr)
		}
	})
}

var _ registrypkg.Source = (*lifecycleSource)(nil)

func (s *lifecycleSource) Name() string {
	if strings.TrimSpace(s.name) == "" {
		return "github"
	}
	return s.name
}

func (s *lifecycleSource) Capabilities() registrypkg.SourceCaps {
	return registrypkg.SourceCaps{Search: true}
}

func (s *lifecycleSource) Search(
	context.Context,
	string,
	registrypkg.SearchOpts,
) ([]registrypkg.Listing, error) {
	return []registrypkg.Listing{
		{
			Slug:    s.packageSlug(),
			Name:    s.packageName(),
			Version: s.latestVersion,
			Source:  s.Name(),
			Type:    registrypkg.PackageTypeExtension,
		},
	}, nil
}

func (s *lifecycleSource) Info(context.Context, string) (*registrypkg.Detail, error) {
	return &registrypkg.Detail{
		Slug:    s.packageSlug(),
		Name:    s.packageName(),
		Version: s.latestVersion,
		Source:  s.Name(),
		Type:    registrypkg.PackageTypeExtension,
	}, nil
}

func (s *lifecycleSource) Download(
	_ context.Context,
	_ string,
	opts registrypkg.DownloadOpts,
) (*registrypkg.DownloadResult, error) {
	s.lastDownload = opts
	if s.downloadErr != nil {
		return nil, s.downloadErr
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = s.latestVersion
	}
	archive := s.archives[version]
	if archive == nil {
		return nil, fmt.Errorf("test source missing version %q", version)
	}
	return &registrypkg.DownloadResult{
		Asset:          s.selectedAsset,
		Reader:         io.NopCloser(bytes.NewReader(archive)),
		Slug:           s.packageSlug(),
		Version:        version,
		ContentSize:    -1,
		ContentType:    "application/gzip",
		ExpectedSHA256: s.expectedSHA,
	}, nil
}

func (s *lifecycleSource) Close() error {
	s.closeCount++
	return s.closeErr
}

func (s *lifecycleSource) packageName() string {
	if strings.TrimSpace(s.extensionName) == "" {
		return "lifecycle-ext"
	}
	return s.extensionName
}

func (s *lifecycleSource) packageSlug() string {
	if strings.TrimSpace(s.slug) == "" {
		return "acme/" + s.packageName()
	}
	return s.slug
}

func testMarketplaceInstallationScope(t *testing.T, scope InstallationScope) {
	t.Helper()
	env := newRegistryTestEnv(t)
	if scope.ProfileID == "marketing" {
		scope.ProfileID = insertActiveRegistryProfile(t, env, "marketing")
	}
	if scope.WorkspaceID != "" {
		if _, err := env.db.ExecContext(t.Context(), `INSERT INTO workspaces
   (id, root_dir, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			scope.WorkspaceID, t.TempDir(), "Scoped install", store.FormatTimestamp(env.installedAt),
			store.FormatTimestamp(env.installedAt)); err != nil {
			t.Fatal(err)
		}
	}
	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := newLifecycleSourceNamed(t, "scoped-package", "github", "1.0.0", "2.0.0")
	source.latestVersion = "1.0.0"
	loader := func(context.Context) ([]registrypkg.Source, error) {
		return []registrypkg.Source{source}, nil
	}
	installed, err := InstallMarketplaceManaged(t.Context(), homePaths, env.registry, loader, MarketplaceInstallRequest{
		Slug: "acme/scoped-package", SourceFilter: "github", Scope: scope,
		PolicyAllowsUnverified: true, AllowUnverified: true,
	})
	if scope.ProfileID == "missing" {
		if err == nil {
			t.Fatal("installation with a missing profile succeeded")
		}
		if _, readErr := env.registry.Get("scoped-package"); !errors.Is(readErr, ErrExtensionNotFound) {
			t.Fatalf("failed install registry row = %v", readErr)
		}
		packagePath, pathErr := ManagedInstallPathChecked(homePaths, "scoped-package")
		if pathErr != nil {
			t.Fatal(pathErr)
		}
		if _, statErr := os.Stat(packagePath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("failed install retained package files: %v", statErr)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	attachments, err := env.registry.Installations(t.Context(), installed.Name)
	if err != nil || len(attachments) != 1 || attachments[0].Scope != scope {
		t.Fatalf("installed attachments = %#v, %v; want only %#v", attachments, err, scope)
	}
	source.latestVersion = "2.0.0"
	updates, err := UpdateMarketplaceManaged(t.Context(), homePaths, env.registry, loader, MarketplaceUpdateRequest{
		Names: []string{installed.Name}, PolicyAllowsUnverified: true, AllowUnverified: true,
	}, nil)
	if err != nil || len(updates) != 1 || updates[0].Status != MarketplaceUpdateStatusUpdated {
		t.Fatalf("scoped update = %#v, %v", updates, err)
	}
	after, err := env.registry.Installations(t.Context(), installed.Name)
	if err != nil || !reflect.DeepEqual(after, attachments) {
		t.Fatalf("updated attachments = %#v, %v; want unchanged %#v", after, err, attachments)
	}
}

func TestMarketplaceLifecycleInstallsUpdatesAndRemovesManagedExtensions(t *testing.T) {
	t.Parallel()

	// Invariant: package acquisition persists exactly its requested attachment and cleans failed scope writes.
	// Owner: managed install lifecycle. Canonical suite: marketplace_lifecycle_test.go.
	for _, scope := range []InstallationScope{
		{}, {ProfileID: "marketing"}, {WorkspaceID: "ws-scoped-install"},
		{ProfileID: "marketing", WorkspaceID: "ws-scoped-install"}, {ProfileID: "missing"},
	} {
		t.Run(
			fmt.Sprintf(
				"Should retain only the requested installation scope %s/%s",
				scope.ProfileID,
				scope.WorkspaceID,
			),
			func(t *testing.T) {
				t.Parallel()
				testMarketplaceInstallationScope(t, scope)
			},
		)
	}
	t.Run(
		"Should refresh a data-named package while preserving its isolated data and reject unsupported schemas",
		func(t *testing.T) {
			t.Parallel()

			homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			env := newRegistryTestEnv(t)
			source := newLifecycleSourceNamed(t, "data", "github", "1.0.0", "2.0.0", "3.0.0")
			source.archives["1.0.0"] = lifecycleAgentPluginTarGz(t, "data", "1.0.0", false, map[string]string{
				"skills/review/SKILL.md": "---\nname: wrong\ndescription: First diagnostic\n---\nBody.\n",
			})
			source.archives["2.0.0"] = lifecycleAgentPluginTarGz(t, "data", "2.0.0", false, map[string]string{
				"skills/review/SKILL.md": "---\nname: review\n---\nMissing description.\n",
			})
			source.archives["3.0.0"] = lifecycleTarGzFiles(t, map[string]string{
				"data/.claude-plugin/plugin.json": `{"$schema":"https://agent-plugins.org/schemas/2.0.0/plugin.schema.json","name":"data","version":"3.0.0"}`,
			})
			loader := func(context.Context) ([]registrypkg.Source, error) {
				return []registrypkg.Source{source}, nil
			}
			source.latestVersion = "1.0.0"
			installed, err := InstallMarketplaceManaged(
				t.Context(),
				homePaths,
				env.registry,
				loader,
				MarketplaceInstallRequest{
					Slug: "acme/data", SourceFilter: "github",
					PolicyAllowsUnverified: true, AllowUnverified: true,
				},
			)
			if err != nil {
				t.Fatalf("InstallMarketplaceManaged(portable) error = %v", err)
			}
			if installed.Format != FormatAgentPlugin || len(installed.IngestDiagnostics) != 1 {
				t.Fatalf("installed portable metadata = %#v, want format and first diagnostic", installed)
			}
			firstDiagnostics := cloneDiagnosticItems(installed.IngestDiagnostics)
			dataPath, err := homePaths.ExtensionDataPath(installed.Name, "", "")
			if err != nil {
				t.Fatalf("ExtensionDataPath() error = %v", err)
			}
			if err := os.MkdirAll(dataPath, 0o700); err != nil {
				t.Fatalf("MkdirAll(data) error = %v", err)
			}
			dataFile := filepath.Join(dataPath, "state.db")
			writeFile(t, dataFile, "portable-state")
			siblingDataPath, err := homePaths.ExtensionDataPath("sibling", "", "")
			if err != nil {
				t.Fatalf("ExtensionDataPath(sibling) error = %v", err)
			}
			if err := os.MkdirAll(siblingDataPath, 0o700); err != nil {
				t.Fatalf("MkdirAll(sibling data) error = %v", err)
			}
			siblingDataFile := filepath.Join(siblingDataPath, "state.db")
			writeFile(t, siblingDataFile, "sibling-state")

			source.latestVersion = "2.0.0"
			updates, err := UpdateMarketplaceManaged(
				t.Context(),
				homePaths,
				env.registry,
				loader,
				MarketplaceUpdateRequest{
					Names: []string{installed.Name}, PolicyAllowsUnverified: true, AllowUnverified: true,
				},
				nil,
			)
			if err != nil || len(updates) != 1 || updates[0].Status != MarketplaceUpdateStatusUpdated {
				t.Fatalf("UpdateMarketplaceManaged(portable) = %#v, %v; want updated", updates, err)
			}
			updated, err := env.registry.Get(installed.Name)
			if err != nil {
				t.Fatalf("registry.Get(updated) error = %v", err)
			}
			if !updated.Enabled || updated.Format != FormatAgentPlugin || len(updated.IngestDiagnostics) != 1 ||
				reflect.DeepEqual(updated.IngestDiagnostics, firstDiagnostics) {
				t.Fatalf("updated portable metadata = %#v, want default-on with replaced diagnostic", updated)
			}
			if data, readErr := os.ReadFile(dataFile); readErr != nil || string(data) != "portable-state" {
				t.Fatalf("portable data after update = %q, %v; want preserved", data, readErr)
			}

			source.latestVersion = "3.0.0"
			_, updateErr := UpdateMarketplaceManaged(
				t.Context(),
				homePaths,
				env.registry,
				loader,
				MarketplaceUpdateRequest{
					Names: []string{installed.Name}, PolicyAllowsUnverified: true, AllowUnverified: true,
				},
				nil,
			)
			if !errors.Is(updateErr, agentplugin.ErrSchemaUnsupported) {
				t.Fatalf(
					"UpdateMarketplaceManaged(unsupported schema) error = %v, want agentplugin.ErrSchemaUnsupported",
					updateErr,
				)
			}
			if !strings.Contains(updateErr.Error(), ".claude-plugin/plugin.json") {
				t.Fatalf("unsupported schema error = %q, want layout path", updateErr)
			}
			retained, err := env.registry.Get(installed.Name)
			if err != nil {
				t.Fatalf("registry.Get(after drift) error = %v", err)
			}
			if retained.RemoteVersion == nil || *retained.RemoteVersion != "2.0.0" ||
				!reflect.DeepEqual(retained.IngestDiagnostics, updated.IngestDiagnostics) {
				t.Fatalf("retained portable metadata = %#v, want version 2 diagnostics", retained)
			}
			if data, readErr := os.ReadFile(dataFile); readErr != nil || string(data) != "portable-state" {
				t.Fatalf("portable data after drift = %q, %v; want preserved", data, readErr)
			}

			if _, err := RemoveManagedExtension(
				t.Context(),
				homePaths,
				env.registry,
				installed.Name,
				nil,
				nil,
			); err != nil {
				t.Fatalf("RemoveManagedExtension(data) error = %v", err)
			}
			if _, statErr := os.Stat(dataPath); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("Stat(data package data after remove) error = %v, want not-exist", statErr)
			}
			if siblingData, readErr := os.ReadFile(
				siblingDataFile,
			); readErr != nil ||
				string(siblingData) != "sibling-state" {
				t.Fatalf("sibling data after data package lifecycle = %q, %v; want untouched", siblingData, readErr)
			}
		},
	)

	t.Run("Should warn for Git branches and accept an explicit ref", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSourceNamed(t, "git-ext", "git", "1.0.0")
		loader := func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil }
		_, err = InstallMarketplaceManaged(t.Context(), home, env.registry, loader, MarketplaceInstallRequest{
			Slug: source.slug, SourceFilter: "git", PolicyAllowsUnverified: true, AllowUnverified: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		req := MarketplaceUpdateRequest{Names: []string{"git-ext"}, CheckOnly: true}
		updates, err := UpdateMarketplaceManaged(t.Context(), home, env.registry, loader, req, nil)
		if err != nil || len(updates) != 1 || len(updates[0].Warnings) != 1 ||
			updates[0].Warnings[0].Code != diagnosticcontract.CodeExtensionUpdateVersionUnknown ||
			updates[0].Status != MarketplaceUpdateStatusCurrent || updates[0].LatestVersion != "" {
			t.Fatalf("branch check = %#v, %v", updates, err)
		}
		req.Version = "HEAD"
		for _, checkOnly := range []bool{true, false} {
			req.CheckOnly = checkOnly
			updates, err = UpdateMarketplaceManaged(t.Context(), home, env.registry, loader, req, nil)
			if err != nil || len(updates) != 1 || len(updates[0].Warnings) != 1 ||
				updates[0].Warnings[0].Code != diagnosticcontract.CodeExtensionUpdateVersionUnknown ||
				updates[0].CurrentVersion != "HEAD" || updates[0].LatestVersion != "" ||
				updates[0].Status != MarketplaceUpdateStatusCurrent {
				t.Fatalf("unresolved HEAD (check=%v) = %#v, %v", checkOnly, updates, err)
			}
		}
		req.CheckOnly = true
		req.Version = "v2.0.0"
		updates, err = UpdateMarketplaceManaged(t.Context(), home, env.registry, loader, req, nil)
		if err != nil || len(updates) != 1 || updates[0].Status != MarketplaceUpdateStatusAvailable {
			t.Fatalf("explicit ref = %#v, %v", updates, err)
		}
	})

	t.Run("Should keep a matching full Git commit current without a warning", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSourceNamed(t, "git-ext", "git", "1.0.0")
		commit := strings.Repeat("b", 40)
		source.archives[commit] = source.archives["1.0.0"]
		loader := func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil }
		installed, err := InstallMarketplaceManaged(t.Context(), home, env.registry, loader, MarketplaceInstallRequest{
			Slug:                   source.slug,
			Version:                commit,
			SourceFilter:           "git",
			PolicyAllowsUnverified: true,
			AllowUnverified:        true,
		})
		if err != nil {
			t.Fatal(err)
		}
		req := MarketplaceUpdateRequest{Names: []string{installed.Name}, Version: commit}
		items, err := UpdateMarketplaceManaged(t.Context(), home, env.registry, loader, req, nil)
		if err != nil || len(items) != 1 || items[0].Status != MarketplaceUpdateStatusCurrent ||
			items[0].LatestVersion != commit || len(items[0].Warnings) != 0 {
			t.Fatalf("pinned update = %+v, %v", items, err)
		}
	})

	t.Run("Should download the selected Git commit and retain the tag as the release version", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		env := newRegistryTestEnv(t)
		source := &taggedLifecycleSource{
			lifecycleSource: newLifecycleSourceNamed(t, "git-ext", "git", "1.0.0", "1.1.0"),
			commit:          strings.Repeat("a", 40),
		}
		loader := func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil }
		installed, err := InstallMarketplaceManaged(t.Context(), home, env.registry, loader, MarketplaceInstallRequest{
			Slug:                   source.slug,
			Version:                "1.0.0",
			SourceFilter:           "git",
			PolicyAllowsUnverified: true,
			AllowUnverified:        true,
		})
		if err != nil {
			t.Fatal(err)
		}
		req := MarketplaceUpdateRequest{
			Names:                  []string{installed.Name},
			PolicyAllowsUnverified: true,
			AllowUnverified:        true,
		}
		items, err := UpdateMarketplaceManaged(t.Context(), home, env.registry, loader, req, nil)
		if err != nil || len(items) != 1 || items[0].Status != MarketplaceUpdateStatusUpdated ||
			items[0].LatestVersion != "1.1.0" || source.lastDownload.GitCommit != source.commit ||
			source.lastDownload.Version != "1.1.0" {
			t.Fatalf("tag update = %+v, download = %+v, error = %v", items, source.lastDownload, err)
		}
		updated, err := env.registry.Get(installed.Name)
		if err != nil || updated.Provenance.ResolvedRef != "1.1.0" {
			t.Fatalf("updated package = %+v, %v", updated, err)
		}
	})

	t.Run("Should retain the original release selection when an update needs an archive", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSource(t, "1.0.0", "1.1.0", "2.0.0")
		loader := func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil }
		installed, err := InstallMarketplaceManaged(t.Context(), home, env.registry, loader, MarketplaceInstallRequest{
			Slug: source.packageSlug(), Version: "1.0.0", PolicyAllowsUnverified: true, AllowUnverified: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		source.downloadErr = registrypkg.NewAssetSelectionError([]string{"linux.tar.gz", "darwin.tar.gz"})
		req := MarketplaceUpdateRequest{
			Names: []string{installed.Name}, Version: "1.1.0", PolicyAllowsUnverified: true, AllowUnverified: true,
		}
		items, err := UpdateMarketplaceManaged(t.Context(), home, env.registry, loader, req, nil)
		if !errors.Is(err, source.downloadErr) || len(items) != 1 || items[0].Status != MarketplaceUpdateStatusFailed ||
			items[0].Error == nil || items[0].Error.SuggestedCommand != "" ||
			!strings.Contains(items[0].Error.Message, "original command") ||
			!strings.Contains(
				items[0].Error.Message,
				"--asset",
			) || !strings.Contains(items[0].Error.Message, "darwin.tar.gz") {
			t.Fatalf("ambiguous selection = %+v, %v", items, err)
		}
		source.downloadErr = nil
		req.Asset = "darwin.tar.gz"
		items, err = UpdateMarketplaceManaged(t.Context(), home, env.registry, loader, req, nil)
		if err != nil || len(items) != 1 || items[0].Status != MarketplaceUpdateStatusUpdated ||
			items[0].LatestVersion != req.Version || source.lastDownload.Asset != req.Asset {
			t.Fatalf("retry = %+v, download = %+v, error = %v", items, source.lastDownload, err)
		}
	})

	t.Run("Should install update and remove managed marketplace extensions", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSource(t, "1.0.0", "2.0.0")
		loader := func(context.Context) ([]registrypkg.Source, error) {
			return []registrypkg.Source{source}, nil
		}

		source.latestVersion = "1.0.0"
		installed, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceInstallRequest{
				Slug: "acme/lifecycle-ext", SourceFilter: "github", Asset: "demo-v1.0.0-darwin.tar.gz",
				PolicyAllowsUnverified: true, AllowUnverified: true,
			},
		)
		if err != nil {
			t.Fatalf("InstallMarketplaceManaged() error = %v", err)
		}
		if !installed.Enabled {
			t.Fatalf("installed.Enabled = false, want default-on")
		}
		if installed.Source != SourceMarketplace ||
			dereferenceOptionalString(installed.RegistrySlug) != "acme/lifecycle-ext" ||
			dereferenceOptionalString(installed.RegistryName) != "github" ||
			dereferenceOptionalString(installed.RemoteVersion) != "1.0.0" {
			t.Fatalf("installed metadata = %#v, want marketplace provenance", installed)
		}
		requireFileContains(t, filepath.Join(ManagedInstallPath(homePaths, "lifecycle-ext"), "VERSION.txt"), "1.0.0")

		if installed.Provenance.Asset != "demo-v1.0.0-darwin.tar.gz" {
			t.Fatalf("saved choice = %q", installed.Provenance.Asset)
		}
		source.selectedAsset = "demo-v2.0.0-darwin.tar.gz"
		source.latestVersion = "2.0.0"
		checks, err := UpdateMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceUpdateRequest{Names: []string{"lifecycle-ext"}, CheckOnly: true},
			nil,
		)
		if err != nil {
			t.Fatalf("UpdateMarketplaceManaged(check) error = %v", err)
		}
		if len(checks) != 1 || checks[0].Status != MarketplaceUpdateStatusAvailable {
			t.Fatalf("UpdateMarketplaceManaged(check) = %#v, want available update", checks)
		}
		requireFileContains(t, filepath.Join(ManagedInstallPath(homePaths, "lifecycle-ext"), "VERSION.txt"), "1.0.0")

		reloads := 0
		_, err = UpdateMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceUpdateRequest{Names: []string{"lifecycle-ext"}},
			nil,
		)
		if !errors.Is(err, ErrExtensionUnverifiedPolicyBlocked) {
			t.Fatalf(
				"UpdateMarketplaceManaged(policy blocked) error = %v, want ErrExtensionUnverifiedPolicyBlocked",
				err,
			)
		}

		updates, err := UpdateMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceUpdateRequest{
				Names: []string{"lifecycle-ext"}, PolicyAllowsUnverified: true, AllowUnverified: true,
			},
			func(context.Context) error {
				reloads++
				return nil
			},
		)
		if err != nil {
			t.Fatalf("UpdateMarketplaceManaged(apply) error = %v", err)
		}
		if len(updates) != 1 || updates[0].Status != MarketplaceUpdateStatusUpdated || reloads != 1 {
			t.Fatalf("UpdateMarketplaceManaged(apply) = %#v reloads=%d, want updated with one reload", updates, reloads)
		}
		requireFileContains(t, filepath.Join(ManagedInstallPath(homePaths, "lifecycle-ext"), "VERSION.txt"), "2.0.0")

		if source.lastDownload.PreviousAsset != installed.Provenance.Asset ||
			source.lastDownload.PreviousVersion != "1.0.0" {
			t.Fatalf("previous archive selection = %#v", source.lastDownload)
		}
		saved, err := env.registry.Get("lifecycle-ext")
		if err != nil || saved.Provenance.Asset != source.selectedAsset {
			t.Fatalf("updated archive = %#v, %v", saved, err)
		}
		// An explicit archive switch applies even if the release version did not change.
		source.selectedAsset = "demo-v2.0.0-linux.tar.gz"
		switchArchive := MarketplaceUpdateRequest{
			Names: []string{"lifecycle-ext"}, Asset: source.selectedAsset, CheckOnly: true,
			PolicyAllowsUnverified: true, AllowUnverified: true,
		}
		checks, err = UpdateMarketplaceManaged(t.Context(), homePaths, env.registry, loader, switchArchive, nil)
		if err != nil || len(checks) != 1 || checks[0].Status != MarketplaceUpdateStatusAvailable {
			t.Fatalf("archive check = %#v, %v", checks, err)
		}
		if source.lastDownload.Asset != "" {
			t.Fatal("check-only request downloaded the replacement archive")
		}
		switchArchive.CheckOnly = false
		updates, err = UpdateMarketplaceManaged(t.Context(), homePaths, env.registry, loader, switchArchive, nil)
		if err != nil || len(updates) != 1 || updates[0].Status != MarketplaceUpdateStatusUpdated ||
			source.lastDownload.Asset != switchArchive.Asset || source.lastDownload.Version != "2.0.0" {
			t.Fatalf("archive switch = %#v, %#v, %v", updates, source.lastDownload, err)
		}
		saved, err = env.registry.Get("lifecycle-ext")
		if err != nil || saved.Provenance.Asset != switchArchive.Asset {
			t.Fatalf("updated archive choice = %#v, %v", saved, err)
		}
		updates, err = UpdateMarketplaceManaged(t.Context(), homePaths, env.registry, loader, switchArchive, nil)
		if err != nil || len(updates) != 1 || updates[0].Status != MarketplaceUpdateStatusCurrent {
			t.Fatalf("unchanged archive = %#v, %v", updates, err)
		}
		removeErr := errors.New("reload failed")
		_, err = RemoveManagedExtension(
			t.Context(), homePaths, env.registry, "lifecycle-ext",
			func(context.Context) error { return removeErr }, nil,
		)
		if !errors.Is(err, removeErr) {
			t.Fatalf("RemoveManagedExtension(reload failure) error = %v, want reload failure", err)
		}
		if _, err := env.registry.Get("lifecycle-ext"); err != nil {
			t.Fatalf("registry.Get(after remove rollback) error = %v, want restored row", err)
		}
		requireFileContains(t, filepath.Join(ManagedInstallPath(homePaths, "lifecycle-ext"), "VERSION.txt"), "2.0.0")

		removed, err := RemoveManagedExtension(t.Context(), homePaths, env.registry, "lifecycle-ext", nil, nil)
		if err != nil {
			t.Fatalf("RemoveManagedExtension() error = %v", err)
		}
		if removed.Status != "removed" {
			t.Fatalf("RemoveManagedExtension() = %#v, want removed status", removed)
		}
		if _, err := env.registry.Get("lifecycle-ext"); !errors.Is(err, ErrExtensionNotFound) {
			t.Fatalf("registry.Get(after remove) error = %v, want ErrExtensionNotFound", err)
		}
		if _, err := os.Stat(ManagedInstallPath(homePaths, "lifecycle-ext")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(managed dir after remove) error = %v, want not exist", err)
		}
	})

	t.Run("Should install a payload whose directories prefix sibling file names", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSource(t, "1.0.0")
		source.archives["1.0.0"] = lifecycleTarGzWithPayload(t, "lifecycle-ext", "1.0.0", map[string]string{
			"docs.md":             "root doc\n",
			"docs-extra.md":       "extra doc\n",
			"docs/guide.md":       "guide\n",
			"docs/nested.md":      "nested doc\n",
			"docs/nested/deep.md": "deep\n",
			"src.d.ts":            "export {}\n",
			"src/index.ts":        "export const identifier = 1\n",
		})
		installed, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil },
			MarketplaceInstallRequest{
				Slug: "acme/lifecycle-ext", SourceFilter: "github",
				PolicyAllowsUnverified: true, AllowUnverified: true,
			},
		)
		if err != nil {
			t.Fatalf("InstallMarketplaceManaged() error = %v", err)
		}
		installDir := ManagedInstallPath(homePaths, "lifecycle-ext")
		verified, err := ComputeDirectoryChecksum(installDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(%q) error = %v", installDir, err)
		}
		if installed.Checksum != verified {
			t.Fatalf(
				"installed.Checksum = %q, want %q recomputed from %q",
				installed.Checksum,
				verified,
				installDir,
			)
		}
	})

	t.Run("Should close the registry source before moving an installation into place", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		closeErr := errors.New("registry close failed")
		source := newLifecycleSource(t, "1.0.0")
		source.closeErr = closeErr
		_, err = InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			func(context.Context) ([]registrypkg.Source, error) {
				return []registrypkg.Source{source}, nil
			},
			MarketplaceInstallRequest{
				Slug: "acme/lifecycle-ext", PolicyAllowsUnverified: true, AllowUnverified: true,
			},
		)
		if !errors.Is(err, closeErr) {
			t.Fatalf("InstallMarketplaceManaged() error = %v, want source close failure", err)
		}
		if got, want := source.closeCount, 1; got != want {
			t.Fatalf("source close count = %d, want %d", got, want)
		}
		if _, statErr := os.Stat(ManagedInstallPath(homePaths, "lifecycle-ext")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("os.Stat(managed install) error = %v, want not-exist", statErr)
		}
	})

	t.Run("Should keep removal committed when backup cleanup partially fails", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSource(t, "1.0.0")
		installed, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil },
			MarketplaceInstallRequest{
				Slug: "acme/lifecycle-ext", PolicyAllowsUnverified: true, AllowUnverified: true,
			},
		)
		if err != nil {
			t.Fatalf("InstallMarketplaceManaged() error = %v", err)
		}
		installDir, err := InstalledExtensionDir(installed)
		if err != nil {
			t.Fatalf("InstalledExtensionDir() error = %v", err)
		}
		change, err := stageExtensionDirRemoval(installDir)
		if err != nil {
			t.Fatalf("stageExtensionDirRemoval() error = %v", err)
		}
		if err := env.registry.Uninstall(installed.Name); err != nil {
			t.Fatalf("registry.Uninstall() error = %v", err)
		}
		manifestPath := filepath.Join(change.backupDir, manifestTOMLFileName)
		cleanupErr := errors.New("forced partial backup cleanup failure")
		change.removeBackup = func(string) error {
			if removeErr := os.Remove(manifestPath); removeErr != nil {
				return errors.Join(cleanupErr, removeErr)
			}
			return cleanupErr
		}

		result := finalizeManagedExtensionRemoval(installed.Name, installDir, change)
		if result.Status != "removed" || result.Name != installed.Name {
			t.Fatalf("finalizeManagedExtensionRemoval() = %#v, want committed removal", result)
		}
		if len(result.Warnings) != 1 ||
			result.Warnings[0].Code != diagnosticcontract.CodeExtensionRemoveCleanupFailed {
			t.Fatalf("removal warnings = %#v, want cleanup warning", result.Warnings)
		}
		if _, getErr := env.registry.Get(installed.Name); !errors.Is(getErr, ErrExtensionNotFound) {
			t.Fatalf("registry.Get(removed extension) error = %v, want ErrExtensionNotFound", getErr)
		}
		if _, statErr := os.Stat(installDir); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("os.Stat(removed install dir) error = %v, want not exist", statErr)
		}
		if _, statErr := os.Stat(change.backupDir); statErr != nil {
			t.Fatalf("os.Stat(backup residue) error = %v, want retained residue", statErr)
		}
		if _, statErr := os.Stat(manifestPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("os.Stat(partially removed manifest) error = %v, want not exist", statErr)
		}
	})
}

func TestMarketplaceLifecycleRollsBackFailedUpdateReload(t *testing.T) {
	t.Parallel()

	t.Run("Should roll back failed update reloads", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSource(t, "1.0.0", "2.0.0")
		loader := func(context.Context) ([]registrypkg.Source, error) {
			return []registrypkg.Source{source}, nil
		}

		source.latestVersion = "1.0.0"
		if _, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceInstallRequest{
				Slug: "acme/lifecycle-ext", PolicyAllowsUnverified: true, AllowUnverified: true,
			},
		); err != nil {
			t.Fatalf("InstallMarketplaceManaged() error = %v", err)
		}
		source.latestVersion = "2.0.0"

		reloadErr := errors.New("reload rejected update")
		var reloaded []string
		_, err = UpdateMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceUpdateRequest{
				Names:                  []string{"lifecycle-ext"},
				PolicyAllowsUnverified: true,
				AllowUnverified:        true,
				ReloadCandidate:        func(_ context.Context, name string) error { reloaded = append(reloaded, name); return reloadErr },
			},
			func(context.Context) error {
				return reloadErr
			},
		)
		if !errors.Is(err, reloadErr) {
			t.Fatalf("UpdateMarketplaceManaged(reload failure) error = %v, want reload rejection", err)
		}

		if !reflect.DeepEqual(reloaded, []string{"lifecycle-ext", "lifecycle-ext"}) {
			t.Fatalf("candidate and compensating reload targets = %v", reloaded)
		}

		info, err := env.registry.Get("lifecycle-ext")
		if err != nil {
			t.Fatalf("registry.Get(after update rollback) error = %v", err)
		}
		if info.Version != "1.0.0" || dereferenceOptionalString(info.RemoteVersion) != "1.0.0" {
			t.Fatalf("registry info after rollback = %#v, want original version", info)
		}
		requireFileContains(t, filepath.Join(ManagedInstallPath(homePaths, "lifecycle-ext"), "VERSION.txt"), "1.0.0")
	})
}

func TestMarketplaceLifecycleReportsCommittedBatchUpdatesBeforeLaterFailure(t *testing.T) {
	t.Parallel()

	// Invariant: every selected package participates in a batch; committed successes survive failures in either order.
	// Owner: managed update coordinator; canonical suite: TestMarketplaceLifecycleReportsCommittedBatchUpdatesBeforeLaterFailure.
	for _, selection := range []struct {
		name        string
		all         bool
		names       []string
		failedFirst bool
	}{
		{name: "Should return committed updates in an all-package partial failure", all: true},
		{name: "Should process every distinct named package before reporting partial failure", names: []string{"a-good", "a-good", "z-bad"}},
		{name: "Should update later selected packages after an earlier failure", names: []string{"z-bad", "a-good", "z-bad"}, failedFirst: true},
	} {
		t.Run(selection.name, func(t *testing.T) {
			t.Parallel()

			homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			env := newRegistryTestEnv(t)
			good := newLifecycleSourceNamed(t, "a-good", "good-registry", "1.0.0", "2.0.0")
			bad := newLifecycleSourceNamed(t, "z-bad", "bad-registry", "1.0.0", "2.0.0")
			loader := func(context.Context) ([]registrypkg.Source, error) {
				return []registrypkg.Source{good, bad}, nil
			}

			for _, source := range []*lifecycleSource{good, bad} {
				source.latestVersion = "1.0.0"
				if _, err := InstallMarketplaceManaged(
					t.Context(),
					homePaths,
					env.registry,
					loader,
					MarketplaceInstallRequest{
						Slug:                   source.packageSlug(),
						SourceFilter:           source.Name(),
						PolicyAllowsUnverified: true,
						AllowUnverified:        true,
					},
				); err != nil {
					t.Fatalf("InstallMarketplaceManaged(%s) error = %v", source.packageName(), err)
				}
				source.latestVersion = "2.0.0"
			}
			bad.archives["2.0.0"] = lifecycleTarGzNamed(t, "wrong-identity", "2.0.0")

			var reloaded []string
			updates, err := UpdateMarketplaceManaged(
				t.Context(),
				homePaths,
				env.registry,
				loader,
				MarketplaceUpdateRequest{
					All:                    selection.all,
					Names:                  selection.names,
					PolicyAllowsUnverified: true,
					AllowUnverified:        true,
					ReloadCandidate: func(_ context.Context, name string) error {
						reloaded = append(reloaded, name)
						if name != "a-good" {
							return fmt.Errorf("unrelated broken target %q included in reload", name)
						}
						return nil
					},
				},
				nil,
			)

			batchErr, batchErrMatched := errors.AsType[*MarketplaceUpdateBatchError](err)
			if !batchErrMatched {
				t.Fatalf("UpdateMarketplaceManaged() error = %T %v, want *MarketplaceUpdateBatchError", err, err)
			}
			if !errors.Is(err, ErrManifestInvalid) {
				t.Fatalf("UpdateMarketplaceManaged() error = %v, want ErrManifestInvalid identity failure", err)
			}
			if len(updates) != 2 {
				t.Fatalf("UpdateMarketplaceManaged() updates = %#v, want an outcome for each distinct target", updates)
			}
			goodIndex, badIndex := 0, 1
			if selection.failedFirst {
				goodIndex, badIndex = 1, 0
			}
			if updates[goodIndex].Name != "a-good" || updates[goodIndex].Status != MarketplaceUpdateStatusUpdated ||
				updates[badIndex].Name != "z-bad" || updates[badIndex].Status != MarketplaceUpdateStatusFailed ||
				updates[badIndex].Error == nil || updates[badIndex].Error.Code != diagnosticcontract.CodeExtensionUpdateFailed ||
				strings.Contains(updates[badIndex].Error.Message, "wrong-identity") {
				t.Fatalf("UpdateMarketplaceManaged() updates = %#v, want ordered success and redacted failure", updates)
			}

			if batchErr.FailedName != "z-bad" || len(batchErr.Completed) != 2 ||
				!reflect.DeepEqual(batchErr.Completed, updates) {
				t.Fatalf("MarketplaceUpdateBatchError = %#v, want z-bad after committed a-good", batchErr)
			}
			if !reflect.DeepEqual(reloaded, []string{"a-good"}) {
				t.Fatalf("reloaded targets = %v, want [a-good]", reloaded)
			}

			for name, version := range map[string]string{"a-good": "2.0.0", "z-bad": "1.0.0"} {
				info, getErr := env.registry.Get(name)
				if getErr != nil {
					t.Fatalf("registry.Get(%s) error = %v", name, getErr)
				}
				if info.Version != version {
					t.Fatalf("registry.Get(%s).Version = %q, want %q", name, info.Version, version)
				}
				requireFileContains(t, filepath.Join(ManagedInstallPath(homePaths, name), "VERSION.txt"), version)
			}
		})
	}
}

func TestMarketplaceLifecycleReportsPostCommitCleanupFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		target      string
		wantBackups int
		configure   func(*MarketplaceUpdateRequest, error)
	}{
		{
			name:   "Should preserve backup residue after backup cleanup fails",
			target: marketplaceUpdateCleanupBackup, wantBackups: 1,
			configure: func(req *MarketplaceUpdateRequest, cleanupErr error) {
				req.commitChange = func(*stagedExtensionDirChange) error { return cleanupErr }
			},
		},
		{
			name:   "Should preserve the committed update after staging cleanup fails",
			target: marketplaceUpdateCleanupStaging,
			configure: func(req *MarketplaceUpdateRequest, cleanupErr error) {
				req.removeStaging = func(string) error { return cleanupErr }
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertMarketplacePostCommitCleanupFailure(t, tt.target, tt.wantBackups, tt.configure)
		})
	}
}

func assertMarketplacePostCommitCleanupFailure(
	t *testing.T,
	target string,
	wantBackups int,
	configure func(*MarketplaceUpdateRequest, error),
) {
	t.Helper()
	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	env := newRegistryTestEnv(t)
	source := newLifecycleSource(t, "1.0.0", "2.0.0")
	loader := func(context.Context) ([]registrypkg.Source, error) {
		return []registrypkg.Source{source}, nil
	}
	source.latestVersion = "1.0.0"
	if _, err := InstallMarketplaceManaged(
		t.Context(),
		homePaths,
		env.registry,
		loader,
		MarketplaceInstallRequest{
			Slug: "acme/lifecycle-ext", PolicyAllowsUnverified: true, AllowUnverified: true,
		},
	); err != nil {
		t.Fatalf("InstallMarketplaceManaged() error = %v", err)
	}
	source.latestVersion = "2.0.0"
	cleanupErr := errors.New("post-commit cleanup denied")
	reloads := 0
	req := MarketplaceUpdateRequest{
		Names: []string{"lifecycle-ext"}, PolicyAllowsUnverified: true, AllowUnverified: true,
	}
	configure(&req, cleanupErr)

	updates, err := UpdateMarketplaceManaged(
		t.Context(),
		homePaths,
		env.registry,
		loader,
		req,
		func(context.Context) error {
			reloads++
			return nil
		},
	)
	if err != nil {
		t.Fatalf("UpdateMarketplaceManaged() error = %v, want committed update with warning", err)
	}
	if len(updates) != 1 || updates[0].Status != MarketplaceUpdateStatusUpdated {
		t.Fatalf("UpdateMarketplaceManaged() = %#v, want updated result", updates)
	}
	if len(updates[0].Warnings) != 1 ||
		updates[0].Warnings[0].Code != diagnosticcontract.CodeExtensionUpdateCleanupFailed ||
		updates[0].Warnings[0].Evidence["cleanup_target"] != target {
		t.Fatalf("UpdateMarketplaceManaged().Warnings = %#v, want %s cleanup diagnostic", updates[0].Warnings, target)
	}
	if reloads != 1 {
		t.Fatalf("reload calls = %d, want 1 successful activation", reloads)
	}
	info, err := env.registry.Get("lifecycle-ext")
	if err != nil {
		t.Fatalf("registry.Get() error = %v", err)
	}
	if info.Version != "2.0.0" {
		t.Fatalf("registry version = %q, want committed 2.0.0", info.Version)
	}
	installDir := ManagedInstallPath(homePaths, "lifecycle-ext")
	requireFileContains(t, filepath.Join(installDir, "VERSION.txt"), "2.0.0")
	backups, err := filepath.Glob(installDir + ".compozy-backup-*")
	if err != nil {
		t.Fatalf("filepath.Glob(backup) error = %v", err)
	}
	if len(backups) != wantBackups {
		t.Fatalf("backup paths = %#v, want %d", backups, wantBackups)
	}
}

func TestMarketplaceLifecycleValidatesSourcesAndInputs(t *testing.T) {
	t.Parallel()

	t.Run("Should validate marketplace sources and lifecycle inputs", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSource(t, "1.0.0")

		primary := newLifecycleSource(t, "1.0.0")
		secondary := newLifecycleSource(t, "1.0.0")
		secondary.name = "secondary"
		filtered, err := LoadMarketplaceSources(t.Context(), func(context.Context) ([]registrypkg.Source, error) {
			return []registrypkg.Source{primary, secondary}, nil
		}, "github")
		if err != nil {
			t.Fatalf("LoadMarketplaceSources(filter) error = %v", err)
		}
		if len(filtered) != 1 || filtered[0].Name() != "github" {
			t.Fatalf("LoadMarketplaceSources(filter) = %#v, want github source", filtered)
		}
		if secondary.closeCount != 1 {
			t.Fatalf("secondary source close count = %d, want 1", secondary.closeCount)
		}

		if _, err := LoadMarketplaceSources(t.Context(), func(context.Context) ([]registrypkg.Source, error) {
			return []registrypkg.Source{primary}, nil
		}, "missing"); err == nil {
			t.Fatal("LoadMarketplaceSources(missing filter) error = nil, want failure")
		}
		closeErr := errors.New("close failed")
		closing := newLifecycleSource(t, "1.0.0")
		closing.closeErr = closeErr
		if _, err := LoadMarketplaceSources(t.Context(), func(context.Context) ([]registrypkg.Source, error) {
			return []registrypkg.Source{closing}, errors.New("loader failed")
		}, ""); !errors.Is(err, closeErr) {
			t.Fatalf("LoadMarketplaceSources(loader close failure) error = %v, want close failure joined", err)
		}

		if _, err := InstalledExtensionDir(
			&ExtensionInfo{Name: "bad", ManifestPath: "relative/extension.toml"},
		); err == nil {
			t.Fatal("InstalledExtensionDir(relative) error = nil, want failure")
		}
		if _, err := InstalledExtensionDir(
			&ExtensionInfo{Name: "bad", ManifestPath: filepath.Join(t.TempDir(), "README.md")},
		); err == nil {
			t.Fatal("InstalledExtensionDir(non-manifest) error = nil, want failure")
		}

		loader := func(context.Context) ([]registrypkg.Source, error) {
			return []registrypkg.Source{source}, nil
		}
		source.latestVersion = "1.0.0"
		if _, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceInstallRequest{Slug: "acme/lifecycle-ext", AllowUnverified: true},
		); !errors.Is(err, ErrExtensionUnverifiedPolicyBlocked) {
			t.Fatalf(
				"InstallMarketplaceManaged(policy blocked) error = %v, want ErrExtensionUnverifiedPolicyBlocked",
				err,
			)
		}
		if _, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceInstallRequest{Slug: "acme/lifecycle-ext", PolicyAllowsUnverified: true},
		); !errors.Is(err, ErrExtensionChecksumUnverified) {
			t.Fatalf("InstallMarketplaceManaged(unconfirmed) error = %v, want ErrExtensionChecksumUnverified", err)
		}
		if _, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceInstallRequest{
				Slug: "acme/lifecycle-ext", PolicyAllowsUnverified: true, AllowUnverified: true,
			},
		); err != nil {
			t.Fatalf("InstallMarketplaceManaged() error = %v", err)
		}
		if _, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceInstallRequest{
				Slug: "acme/lifecycle-ext", PolicyAllowsUnverified: true, AllowUnverified: true,
			},
		); !errors.Is(err, ErrExtensionExists) {
			t.Fatalf("InstallMarketplaceManaged(duplicate) error = %v, want ErrExtensionExists", err)
		}

		current, err := UpdateMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceUpdateRequest{Names: []string{"lifecycle-ext"}},
			func(context.Context) error {
				return errors.New("reload should not run for current extension")
			},
		)
		if err != nil {
			t.Fatalf("UpdateMarketplaceManaged(current) error = %v", err)
		}
		if len(current) != 1 || current[0].Status != MarketplaceUpdateStatusCurrent {
			t.Fatalf("UpdateMarketplaceManaged(current) = %#v, want current status", current)
		}
		allCurrent, err := UpdateMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceUpdateRequest{All: true},
			nil,
		)
		if err != nil {
			t.Fatalf("UpdateMarketplaceManaged(all current) error = %v", err)
		}
		if len(allCurrent) != 1 || allCurrent[0].Status != MarketplaceUpdateStatusCurrent {
			t.Fatalf("UpdateMarketplaceManaged(all current) = %#v, want one current marketplace extension", allCurrent)
		}

		source.latestVersion = "2.0.0"
		source.archives["2.0.0"] = lifecycleTarGzNamed(t, "renamed-ext", "2.0.0")
		if _, err := UpdateMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceUpdateRequest{
				Names: []string{"lifecycle-ext"}, PolicyAllowsUnverified: true, AllowUnverified: true,
			},
			nil,
		); err == nil || !strings.Contains(err.Error(), "identity mismatch") {
			t.Fatalf("UpdateMarketplaceManaged(identity mismatch) error = %v, want identity mismatch", err)
		}

		if _, err := UpdateMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceUpdateRequest{},
			nil,
		); err == nil {
			t.Fatal("UpdateMarketplaceManaged(missing name) error = nil, want failure")
		}
	})
}

func TestMarketplaceLifecycleVerifiesCuratedArchiveDigest(t *testing.T) {
	t.Parallel()

	// Invariant: reinstall uses one validated acquisition, rejects foreign identity and restores the complete prior record on publication failure.
	// Owner: managed package transaction. Canonical suite: curated archive lifecycle.
	for _, scenario := range []string{"same origin", "display alias", "unclassified association", "foreign source", "foreign entry", "completion failure"} {
		t.Run("Should preserve acquisition identity during reinstall with "+scenario, func(t *testing.T) {
			t.Parallel()
			testCuratedPreparedReinstall(t, scenario)
		})
	}

	// Invariant: pinned inspection reads declarations without installation consent or managed writes.
	// Owner: extension acquisition. Canonical suite: curated archive lifecycle tests.
	t.Run("Should inspect a community HTTPS package without installing it", func(t *testing.T) {
		t.Parallel()
		manifest := `name = "inspect-kit"
version = "1.0.0"
description = "Inspection fixture"
min_compozy_version = "0.5.0"
[[inputs]]
id = "debug"
prompt = "Debug"
type = "boolean"
default = false
binding = { type = "url_query", name = "debug" }
[resources.mcp_servers.remote]
transport = "http"
url = "https://mcp.example.test/private?debug=false&key=canary"
default_scope = "workspace"
[resources.mcp_servers.remote.auth]
method = "oauth"
registration = "dynamic"
`
		archive := lifecycleTarGzWithPayload(t, "inspect-kit", "1.0.0", map[string]string{"extension.toml": manifest})
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if _, err := w.Write(archive); err != nil {
				t.Errorf("write inspection archive: %v", err)
			}
		}))
		defer server.Close()
		paths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		req := MarketplaceInstallRequest{
			Slug: "team/inspect-kit", ArtifactHTTPClient: server.Client(),
			Trust: &MarketplaceTrustEvidence{
				CatalogEntryID: "inspect-kit", Version: "1.0.0",
				ArchiveDigestSHA256: lifecycleArchiveDigest(archive),
				ArtifactURL:         server.URL + "/inspect-kit.tar.gz", RegistryTier: ExtensionRegistryTierCommunity,
			},
		}
		detail, err := InspectMarketplacePackage(t.Context(), paths, req, "marketing")
		if err != nil {
			t.Fatal(err)
		}
		if detail.Contents.MCPServers != 1 || len(detail.MCPServers) != 1 || len(detail.Inputs) != 1 {
			t.Fatalf("detail = %#v", detail)
		}
		mcp := detail.MCPServers[0]
		if mcp.Name != "remote" || mcp.Owner != "extension:inspect-kit" || mcp.Profile != "marketing" ||
			mcp.Scope != "workspace" || mcp.Launch != "https://mcp.example.test" || mcp.Status != "" ||
			mcp.RuntimeName != "" || mcp.Auth == nil || mcp.Auth.Registration != "dynamic" {
			t.Fatalf("MCP summary = %#v", mcp)
		}
		if detail.Inputs[0].ID != "debug" || string(detail.Inputs[0].Default) != "false" {
			t.Fatalf("inputs = %#v", detail.Inputs)
		}
		if _, err := os.Stat(ManagedInstallPath(paths, "inspect-kit")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("inspection installed managed files: %v", err)
		}
		req.Trust.ArchiveDigestSHA256 = strings.Repeat("a", 64)
		_, err = InspectMarketplacePackage(t.Context(), paths, req, "marketing")
		if !errors.Is(err, ErrExtensionSourceChanged) {
			t.Fatalf("changed artifact = %v", err)
		}
	})

	// Invariant: the approved catalog digest is checked before acquisition, then enforced against downloaded bytes.
	// Owner: extension acquisition. Canonical suite: curated archive lifecycle tests.
	t.Run("Should reject a changed listing before loading a registry source", func(t *testing.T) {
		t.Parallel()
		paths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		env := newRegistryTestEnv(t)
		loaded := false
		_, err = PrepareMarketplaceManagedInstall(
			t.Context(),
			paths,
			env.registry,
			func(context.Context) ([]registrypkg.Source, error) {
				loaded = true
				return nil, errors.New("must not acquire")
			},
			MarketplaceInstallRequest{
				Slug:           "acme/lifecycle-ext",
				ExpectedDigest: strings.Repeat("a", 64),
				Trust: &MarketplaceTrustEvidence{
					CatalogEntryID:      "lifecycle-ext",
					Version:             "1.0.0",
					ArchiveDigestSHA256: strings.Repeat("b", 64),
					RegistryTier:        ExtensionRegistryTierOfficial,
				},
			},
		)
		changed, ok := errors.AsType[*SourceChangedError](err)
		if !ok || changed.ListedDigest != strings.Repeat("a", 64) || changed.FetchedDigest != strings.Repeat("b", 64) {
			t.Fatalf("changed listing error = %v", err)
		}
		if loaded {
			t.Fatal("changed listing loaded an acquisition source")
		}
		if _, err := env.registry.Get("lifecycle-ext"); !errors.Is(err, ErrExtensionNotFound) {
			t.Fatalf("changed listing wrote registry: %v", err)
		}
	})
	t.Run("Should reject acquired bytes that differ from the approved digest", func(t *testing.T) {
		t.Parallel()
		paths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSource(t, "1.0.0")
		approved := strings.Repeat("a", 64)
		_, err = PrepareMarketplaceManagedInstall(
			t.Context(),
			paths,
			env.registry,
			func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil },
			MarketplaceInstallRequest{
				Slug:           "acme/lifecycle-ext",
				ExpectedDigest: approved,
				Trust: &MarketplaceTrustEvidence{
					CatalogEntryID:      "lifecycle-ext",
					Version:             "1.0.0",
					ArchiveDigestSHA256: approved,
					RegistryTier:        ExtensionRegistryTierOfficial,
				},
			},
		)
		changed, ok := errors.AsType[*SourceChangedError](err)
		if !ok || changed.ListedDigest != approved ||
			changed.FetchedDigest != lifecycleArchiveDigest(source.archives["1.0.0"]) {
			t.Fatalf("changed bytes error = %v", err)
		}
		if !errors.Is(err, ErrExtensionArchiveDigestMismatch) {
			t.Fatalf("legacy archive mismatch identity was lost: %v", err)
		}
		if _, err := os.Stat(ManagedInstallPath(paths, "lifecycle-ext")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("changed bytes wrote managed files: %v", err)
		}
	})

	t.Run("Should install and update a curated HTTPS artifact without registry fallback", func(t *testing.T) {
		t.Parallel()

		archives := map[string][]byte{
			"/repository-orientation-v1.0.0.tar.gz": lifecycleTarGzNamed(t, "repository-orientation", "1.0.0"),
			"/repository-orientation-v1.1.0.tar.gz": lifecycleTarGzNamed(t, "repository-orientation", "1.1.0"),
		}
		artifactClient := &http.Client{
			Transport: lifecycleArtifactRoundTripper(func(request *http.Request) (*http.Response, error) {
				archive, ok := archives[request.URL.Path]
				if !ok {
					return lifecycleArtifactResponse(request, http.StatusNotFound, nil), nil
				}
				return lifecycleArtifactResponse(request, http.StatusOK, archive), nil
			}),
		}

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		loader := func(context.Context) ([]registrypkg.Source, error) {
			return nil, errors.New("registry fallback must not run for a curated artifact")
		}
		v1 := &MarketplaceTrustEvidence{
			CatalogEntryID:      "repository-orientation",
			Version:             "1.0.0",
			ArchiveDigestSHA256: lifecycleArchiveDigest(archives["/repository-orientation-v1.0.0.tar.gz"]),
			RegistryTier:        ExtensionRegistryTierOfficial,
			ArtifactURL:         "https://artifacts.example.test/repository-orientation-v1.0.0.tar.gz",
			Repository:          "https://github.com/compozy/compozy",
		}
		installed, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceInstallRequest{
				Slug: "compozy/repository-orientation", Trust: v1, ArtifactHTTPClient: artifactClient,
			},
		)
		if err != nil {
			t.Fatalf("InstallMarketplaceManaged() error = %v", err)
		}
		if got := dereferenceOptionalString(installed.RegistryName); got != MarketplaceCatalogRegistryName {
			t.Fatalf("installed registry = %q, want %q", got, MarketplaceCatalogRegistryName)
		}
		if installed.Provenance.SourceURL != v1.Repository {
			t.Fatalf("installed source URL = %q, want %q", installed.Provenance.SourceURL, v1.Repository)
		}

		if installed.Provenance.SourceName != "compozy-catalog" ||
			installed.Provenance.SourceRef != "catalog:compozy" ||
			installed.Provenance.EntryID != v1.CatalogEntryID {
			t.Fatalf("installed origin = %#v, want catalog acquisition identity", installed.Provenance)
		}

		v2 := &MarketplaceTrustEvidence{
			CatalogEntryID:      "repository-orientation",
			Version:             "1.1.0",
			ArchiveDigestSHA256: lifecycleArchiveDigest(archives["/repository-orientation-v1.1.0.tar.gz"]),
			RegistryTier:        ExtensionRegistryTierOfficial,
			ArtifactURL:         "https://artifacts.example.test/repository-orientation-v1.1.0.tar.gz",
			Repository:          v1.Repository,
		}
		updates, err := UpdateMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			loader,
			MarketplaceUpdateRequest{
				Names: []string{"repository-orientation"}, ArtifactHTTPClient: artifactClient,
				ResolveTrust: func(_ context.Context, slug string, version string) (*MarketplaceTrustEvidence, error) {
					if slug != "compozy/repository-orientation" || version != "" {
						t.Fatalf("ResolveTrust(%q, %q), want catalog latest lookup", slug, version)
					}
					return v2, nil
				},
			},
			nil,
		)
		if err != nil {
			t.Fatalf("UpdateMarketplaceManaged() error = %v", err)
		}
		if len(updates) != 1 || updates[0].Status != MarketplaceUpdateStatusUpdated ||
			updates[0].LatestVersion != "1.1.0" {
			t.Fatalf("UpdateMarketplaceManaged() = %#v, want curated v1.1.0 update", updates)
		}
		info, err := env.registry.Get("repository-orientation")
		if err != nil {
			t.Fatalf("registry.Get() error = %v", err)
		}
		if info.Version != "1.1.0" || info.Provenance.ArchiveDigestSHA256 != v2.ArchiveDigestSHA256 {
			t.Fatalf("updated extension = %#v, want catalog-pinned v1.1.0", info)
		}

		if info.Provenance.SourceRef != "catalog:compozy" || info.Provenance.EntryID != v2.CatalogEntryID {
			t.Fatalf("updated origin = %#v, want persisted catalog acquisition identity", info.Provenance)
		}
	})

	t.Run("Should install a matching curated archive without unverified consent", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSource(t, "1.0.0")
		archiveDigest := lifecycleArchiveDigest(source.archives["1.0.0"])

		installed, err := InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil },
			MarketplaceInstallRequest{
				Slug: "acme/lifecycle-ext",
				Trust: &MarketplaceTrustEvidence{
					CatalogEntryID:      "lifecycle-ext-v1",
					Version:             "1.0.0",
					ArchiveDigestSHA256: archiveDigest,
					RegistryTier:        ExtensionRegistryTierOfficial,
				},
			},
		)
		if err != nil {
			t.Fatalf("InstallMarketplaceManaged() error = %v", err)
		}
		if !installed.Provenance.ChecksumVerified || installed.Provenance.AllowUnverified {
			t.Fatalf("installed provenance = %#v, want verified without unverified consent", installed.Provenance)
		}
		if installed.Provenance.CatalogEntryID != "lifecycle-ext-v1" ||
			installed.Provenance.ArchiveDigestSHA256 != archiveDigest ||
			installed.Provenance.RegistryTier != ExtensionRegistryTierOfficial {
			t.Fatalf("installed provenance = %#v, want curated catalog identity", installed.Provenance)
		}
		if len(installed.Provenance.Warnings) != 0 {
			t.Fatalf("installed warnings = %#v, want none", installed.Provenance.Warnings)
		}
	})

	t.Run("Should reject a curated digest mismatch even with unverified consent", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		env := newRegistryTestEnv(t)
		source := newLifecycleSource(t, "1.0.0")

		_, err = InstallMarketplaceManaged(
			t.Context(),
			homePaths,
			env.registry,
			func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil },
			MarketplaceInstallRequest{
				Slug:            "acme/lifecycle-ext",
				AllowUnverified: true,
				Trust: &MarketplaceTrustEvidence{
					CatalogEntryID:      "lifecycle-ext-v1",
					Version:             "1.0.0",
					ArchiveDigestSHA256: strings.Repeat("0", sha256.Size*2),
					RegistryTier:        ExtensionRegistryTierOfficial,
				},
			},
		)
		if !errors.Is(err, ErrExtensionArchiveDigestMismatch) {
			t.Fatalf("InstallMarketplaceManaged() error = %v, want ErrExtensionArchiveDigestMismatch", err)
		}
		if !strings.Contains(err.Error(), "lifecycle-ext-v1") || !strings.Contains(err.Error(), "1.0.0") {
			t.Fatalf("InstallMarketplaceManaged() error = %v, want entry and version identity", err)
		}
		if _, statErr := os.Stat(ManagedInstallPath(homePaths, "lifecycle-ext")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("os.Stat(managed install) error = %v, want not-exist", statErr)
		}
	})

	t.Run("Should enforce unverified catalog publisher policy and consent on install", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name         string
			policyAllows bool
			allow        bool
			wantErr      error
		}{
			{
				name:    "Should block without policy or consent",
				wantErr: ErrExtensionUnverifiedPolicyBlocked,
			},
			{
				name:    "Should block despite consent when policy forbids",
				allow:   true,
				wantErr: ErrExtensionUnverifiedPolicyBlocked,
			},
			{
				name:         "Should require consent when policy allows",
				policyAllows: true,
				wantErr:      ErrExtensionChecksumUnverified,
			},
			{
				name:         "Should install with policy and consent",
				policyAllows: true,
				allow:        true,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
				if err != nil {
					t.Fatalf("ResolveHomePathsFrom() error = %v", err)
				}
				env := newRegistryTestEnv(t)
				source := newLifecycleSource(t, "1.0.0")
				archiveDigest := lifecycleArchiveDigest(source.archives["1.0.0"])

				installed, err := InstallMarketplaceManaged(
					t.Context(),
					homePaths,
					env.registry,
					func(context.Context) ([]registrypkg.Source, error) { return []registrypkg.Source{source}, nil },
					MarketplaceInstallRequest{
						Slug:                   "acme/lifecycle-ext",
						PolicyAllowsUnverified: tt.policyAllows,
						AllowUnverified:        tt.allow,
						Trust: &MarketplaceTrustEvidence{
							CatalogEntryID:      "lifecycle-ext-v1",
							Version:             "1.0.0",
							ArchiveDigestSHA256: archiveDigest,
							RegistryTier:        ExtensionRegistryTierUnverified,
						},
					},
				)
				if tt.wantErr != nil {
					if !errors.Is(err, tt.wantErr) {
						t.Fatalf("InstallMarketplaceManaged() error = %v, want %v", err, tt.wantErr)
					}
					_, statErr := os.Stat(ManagedInstallPath(homePaths, "lifecycle-ext"))
					if !errors.Is(statErr, os.ErrNotExist) {
						t.Fatalf("os.Stat(managed install) error = %v, want not-exist", statErr)
					}
					return
				}
				if err != nil {
					t.Fatalf("InstallMarketplaceManaged() error = %v", err)
				}
				if installed == nil {
					t.Fatal("InstallMarketplaceManaged() installed = nil")
				}
				assertUnverifiedCatalogProvenance(t, installed.Provenance)
			})
		}
	})

	t.Run("Should enforce unverified catalog publisher policy and consent on update", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name         string
			policyAllows bool
			allow        bool
			wantErr      error
		}{
			{
				name:    "Should block without policy or consent",
				wantErr: ErrExtensionUnverifiedPolicyBlocked,
			},
			{
				name:    "Should block despite consent when policy forbids",
				allow:   true,
				wantErr: ErrExtensionUnverifiedPolicyBlocked,
			},
			{
				name:         "Should require consent when policy allows",
				policyAllows: true,
				wantErr:      ErrExtensionChecksumUnverified,
			},
			{
				name:         "Should update with policy and consent",
				policyAllows: true,
				allow:        true,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
				if err != nil {
					t.Fatalf("ResolveHomePathsFrom() error = %v", err)
				}
				env := newRegistryTestEnv(t)
				source := newLifecycleSource(t, "1.0.0", "2.0.0")
				loader := func(context.Context) ([]registrypkg.Source, error) {
					return []registrypkg.Source{source}, nil
				}
				source.latestVersion = "1.0.0"
				if _, err := InstallMarketplaceManaged(
					t.Context(),
					homePaths,
					env.registry,
					loader,
					MarketplaceInstallRequest{
						Slug: "acme/lifecycle-ext",
						Trust: &MarketplaceTrustEvidence{
							CatalogEntryID:      "lifecycle-ext-v1",
							Version:             "1.0.0",
							ArchiveDigestSHA256: lifecycleArchiveDigest(source.archives["1.0.0"]),
							RegistryTier:        ExtensionRegistryTierOfficial,
						},
					},
				); err != nil {
					t.Fatalf("InstallMarketplaceManaged() error = %v", err)
				}
				source.latestVersion = "2.0.0"

				updates, err := UpdateMarketplaceManaged(
					t.Context(),
					homePaths,
					env.registry,
					loader,
					MarketplaceUpdateRequest{
						Names:                  []string{"lifecycle-ext"},
						PolicyAllowsUnverified: tt.policyAllows,
						AllowUnverified:        tt.allow,
						ResolveTrust: func(context.Context, string, string) (*MarketplaceTrustEvidence, error) {
							return &MarketplaceTrustEvidence{
								CatalogEntryID:      "lifecycle-ext-v2",
								Version:             "2.0.0",
								ArchiveDigestSHA256: lifecycleArchiveDigest(source.archives["2.0.0"]),
								RegistryTier:        ExtensionRegistryTierUnverified,
							}, nil
						},
					},
					nil,
				)
				if tt.wantErr != nil {
					if !errors.Is(err, tt.wantErr) {
						t.Fatalf("UpdateMarketplaceManaged() error = %v, want %v", err, tt.wantErr)
					}
					info, getErr := env.registry.Get("lifecycle-ext")
					if getErr != nil {
						t.Fatalf("registry.Get() error = %v", getErr)
					}
					if info.Version != "1.0.0" {
						t.Fatalf("registry version = %q, want 1.0.0", info.Version)
					}
					return
				}
				if err != nil {
					t.Fatalf("UpdateMarketplaceManaged() error = %v", err)
				}
				if len(updates) != 1 || updates[0].Status != MarketplaceUpdateStatusUpdated {
					t.Fatalf("UpdateMarketplaceManaged() = %#v, want one updated result", updates)
				}
				info, err := env.registry.Get("lifecycle-ext")
				if err != nil {
					t.Fatalf("registry.Get() error = %v", err)
				}
				assertUnverifiedCatalogProvenance(t, info.Provenance)
			})
		}
	})
}

func TestMarketplaceLifecycleKeepsGitHubSidecarsIntegrityOnly(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name        string
		withSidecar bool
		wantMatched bool
	}{
		{name: "Should require consent without a digest sidecar"},
		{name: "Should require identical consent with a matching digest sidecar", withSidecar: true, wantMatched: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			env := newRegistryTestEnv(t)
			source := newLifecycleSource(t, "1.0.0")
			if testCase.withSidecar {
				source.expectedSHA = lifecycleArchiveDigest(source.archives["1.0.0"])
			}
			loader := func(context.Context) ([]registrypkg.Source, error) {
				return []registrypkg.Source{source}, nil
			}

			_, err = InstallMarketplaceManaged(
				t.Context(),
				homePaths,
				env.registry,
				loader,
				MarketplaceInstallRequest{
					Slug: "acme/lifecycle-ext", PolicyAllowsUnverified: true,
				},
			)
			if !errors.Is(err, ErrExtensionChecksumUnverified) {
				t.Fatalf(
					"InstallMarketplaceManaged(without consent) error = %v, want ErrExtensionChecksumUnverified",
					err,
				)
			}

			installed, err := InstallMarketplaceManaged(
				t.Context(),
				homePaths,
				env.registry,
				loader,
				MarketplaceInstallRequest{
					Slug: "acme/lifecycle-ext", PolicyAllowsUnverified: true, AllowUnverified: true,
				},
			)
			if err != nil {
				t.Fatalf("InstallMarketplaceManaged(with consent) error = %v", err)
			}
			provenance := installed.Provenance
			if provenance.DigestMatched != testCase.wantMatched || provenance.ChecksumVerified ||
				provenance.RegistryTier != ExtensionRegistryTierUnverified || !provenance.AllowUnverified {
				t.Fatalf("installed provenance = %#v, want integrity-only sidecar with unverified consent", provenance)
			}
		})
	}
}

func assertUnverifiedCatalogProvenance(t *testing.T, provenance ExtensionProvenance) {
	t.Helper()

	if !provenance.ChecksumVerified || provenance.RegistryTier != ExtensionRegistryTierUnverified ||
		!provenance.AllowUnverified {
		t.Fatalf("provenance = %#v, want digest-verified unverified-publisher consent", provenance)
	}
	if len(provenance.Warnings) != 1 ||
		provenance.Warnings[0].Code != diagnosticcontract.CodeExtensionRegistryTierUnverified {
		t.Fatalf("provenance warnings = %#v, want unverified publisher diagnostic", provenance.Warnings)
	}
	if decision := extensionTrustDecision(provenance); decision != ExtensionTrustDecisionAllowedUnverified {
		t.Fatalf("extensionTrustDecision() = %q, want %q", decision, ExtensionTrustDecisionAllowedUnverified)
	}
}

func TestMarketplaceTrustDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("Should project pre-install trust from registry tier and live policy", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name            string
			tier            string
			policyAllows    bool
			wantDecision    string
			wantWarningCode string
		}{
			{
				name:         "Should trust a digest-pinned official catalog entry",
				tier:         ExtensionRegistryTierOfficial,
				wantDecision: ExtensionTrustDecisionVerified,
			},
			{
				name:            "Should block an unverified tier when policy forbids it",
				tier:            ExtensionRegistryTierUnverified,
				wantDecision:    ExtensionTrustDecisionBlocked,
				wantWarningCode: diagnosticcontract.CodeExtensionRegistryTierUnverified,
			},
			{
				name:            "Should require confirmation for an unverified tier when policy allows it",
				tier:            ExtensionRegistryTierUnverified,
				policyAllows:    true,
				wantDecision:    ExtensionTrustDecisionAllowedUnverified,
				wantWarningCode: diagnosticcontract.CodeExtensionRegistryTierUnverified,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				report, err := MarketplaceEntryTrustReport(MarketplaceTrustEvidence{
					CatalogEntryID: "extension.acme.catalog",
					Version:        "1.0.0",
					ArchiveDigestSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" +
						"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
					RegistryTier: tt.tier,
				}, tt.policyAllows)
				if err != nil {
					t.Fatalf("MarketplaceEntryTrustReport() error = %v", err)
				}
				if report.Decision != tt.wantDecision || report.RegistryTier != tt.tier ||
					report.ChecksumVerified || report.AllowUnverified != tt.policyAllows {
					t.Fatalf("MarketplaceEntryTrustReport() = %#v", report)
				}
				if tt.wantWarningCode == "" {
					if len(report.Warnings) != 0 {
						t.Fatalf("MarketplaceEntryTrustReport().Warnings = %#v, want none", report.Warnings)
					}
					return
				}
				if len(report.Warnings) != 1 || report.Warnings[0].Code != tt.wantWarningCode {
					t.Fatalf(
						"MarketplaceEntryTrustReport().Warnings = %#v, want code %q",
						report.Warnings,
						tt.wantWarningCode,
					)
				}
			})
		}
	})

	t.Run("Should preserve the typed policy diagnostic across error inspection", func(t *testing.T) {
		t.Parallel()

		err := ValidateUnverifiedSideLoad(" acme/blocked ", " local ", false, true)
		if !errors.Is(err, ErrExtensionUnverifiedPolicyBlocked) {
			t.Fatalf("ValidateUnverifiedSideLoad() error = %v, want ErrExtensionUnverifiedPolicyBlocked", err)
		}

		blocked, blockedMatched := errors.AsType[*ExtensionPolicyBlockedError](err)
		if !blockedMatched {
			t.Fatalf("ValidateUnverifiedSideLoad() error = %T, want *ExtensionPolicyBlockedError", err)
		}
		if blocked.Error() != "extension: unverified install blocked by policy: acme/blocked" {
			t.Fatalf("ExtensionPolicyBlockedError.Error() = %q", blocked.Error())
		}
		item := blocked.DiagnosticItem()
		if item.Code != diagnosticcontract.CodeExtensionUnverifiedPolicyBlocked ||
			item.SuggestedCommand != "compozy config set extensions.trust.allow_unverified true" {
			t.Fatalf("ExtensionPolicyBlockedError.DiagnosticItem() = %#v", item)
		}
		if got := item.Evidence["settings_path"]; got != "/settings/extensions" {
			t.Fatalf("ExtensionPolicyBlockedError.DiagnosticItem().Evidence[settings_path] = %v", got)
		}
		if err := ValidateUnverifiedSideLoad("acme/allowed", "local", true, true); err != nil {
			t.Fatalf("ValidateUnverifiedSideLoad(allowed) error = %v", err)
		}
	})

	t.Run("Should append one safe install cleanup warning per operation", func(t *testing.T) {
		t.Parallel()

		warnings := appendExtensionInstallCleanupWarnings(
			[]diagnosticcontract.DiagnosticItem{{Code: diagnosticcontract.CodeExtensionRegistryTierUnverified}},
			" acme/lifecycle-ext ",
			[]registrypkg.CleanupDiagnostic{
				{Operation: registrypkg.CleanupOperationStream},
				{Operation: registrypkg.CleanupOperationStream},
			},
		)
		if len(warnings) != 2 {
			t.Fatalf("appendExtensionInstallCleanupWarnings() = %#v, want trust + cleanup warnings", warnings)
		}
		cleanup := warnings[1]
		if cleanup.Code != diagnosticcontract.CodeExtensionInstallCleanupFailed ||
			cleanup.Evidence[marketplaceInstallCleanupOperation] != string(registrypkg.CleanupOperationStream) ||
			cleanup.Evidence["slug"] != "acme/lifecycle-ext" {
			t.Fatalf("cleanup warning = %#v, want safe operation evidence", cleanup)
		}
	})

	t.Run("Should reject incomplete curated evidence before download", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name  string
			trust MarketplaceTrustEvidence
			want  string
		}{
			{name: "Should require catalog entry identity", want: "entry id is required"},
			{
				name: "Should require version", want: "version is required",
				trust: MarketplaceTrustEvidence{CatalogEntryID: "extension.acme.curated"},
			},
			{
				name: "Should require archive digest", want: "archive digest is required",
				trust: MarketplaceTrustEvidence{CatalogEntryID: "extension.acme.curated", Version: "1.0.0"},
			},
			{
				name: "Should require registry tier", want: "registry tier is required",
				trust: MarketplaceTrustEvidence{
					CatalogEntryID: "extension.acme.curated", Version: "1.0.0", ArchiveDigestSHA256: "digest",
				},
			},
			{
				name: "Should reject unsupported registry tier", want: `registry tier "partner" is unsupported`,
				trust: MarketplaceTrustEvidence{
					CatalogEntryID: "extension.acme.curated", Version: "1.0.0",
					ArchiveDigestSHA256: "digest", RegistryTier: "partner",
				},
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				if err := tt.trust.validate("acme/curated"); err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("MarketplaceTrustEvidence.validate() error = %v, want %q", err, tt.want)
				}
			})
		}
	})

	t.Run("Should preserve curated digest mismatch identity and diagnostics", func(t *testing.T) {
		t.Parallel()

		cause := &registrypkg.ArchiveDigestMismatchError{ExpectedSHA256: "expected", ActualSHA256: "actual"}
		err := wrapCuratedDigestMismatch(cause, &MarketplaceTrustEvidence{
			CatalogEntryID: " extension.acme.curated ", Version: " 1.0.0 ",
		})
		if !errors.Is(err, ErrExtensionArchiveDigestMismatch) || !errors.Is(err, registrypkg.ErrArchiveDigestMismatch) {
			t.Fatalf("wrapCuratedDigestMismatch() error = %v, want both digest mismatch identities", err)
		}

		mismatch, mismatchMatched := errors.AsType[*ExtensionArchiveDigestMismatchError](err)
		if !mismatchMatched {
			t.Fatalf("wrapCuratedDigestMismatch() error = %T, want *ExtensionArchiveDigestMismatchError", err)
		}
		if errors.Unwrap(mismatch) != cause {
			t.Fatalf(
				"errors.Unwrap(ExtensionArchiveDigestMismatchError) = %v, want original mismatch",
				errors.Unwrap(mismatch),
			)
		}
		if !strings.Contains(mismatch.Error(), `entry "extension.acme.curated" version "1.0.0"`) {
			t.Fatalf("ExtensionArchiveDigestMismatchError.Error() = %q", mismatch.Error())
		}
		if item := mismatch.DiagnosticItem(); item.Code != diagnosticcontract.CodeExtensionArchiveDigestMismatch {
			t.Fatalf("ExtensionArchiveDigestMismatchError.DiagnosticItem() = %#v", item)
		}
		var nilMismatch *ExtensionArchiveDigestMismatchError
		if !errors.Is(nilMismatch, ErrExtensionArchiveDigestMismatch) || errors.Is(nilMismatch, cause) {
			t.Fatalf("errors.Is(nil mismatch) did not preserve nil-safe sentinel matching")
		}
	})
}

func newLifecycleSource(t *testing.T, versions ...string) *lifecycleSource {
	t.Helper()
	return newLifecycleSourceNamed(t, "lifecycle-ext", "github", versions...)
}

func newLifecycleSourceNamed(
	t *testing.T,
	extensionName string,
	registryName string,
	versions ...string,
) *lifecycleSource {
	t.Helper()

	archives := make(map[string][]byte, len(versions))
	for _, version := range versions {
		archives[version] = lifecycleTarGzNamed(t, extensionName, version)
	}
	return &lifecycleSource{
		name:          registryName,
		extensionName: extensionName,
		slug:          "acme/" + extensionName,
		latestVersion: versions[len(versions)-1],
		archives:      archives,
	}
}

func lifecycleTarGzNamed(t *testing.T, name string, version string) []byte {
	t.Helper()
	return lifecycleTarGzWithPayload(t, name, version, nil)
}

func lifecycleTarGzWithPayload(
	t *testing.T,
	name string,
	version string,
	payload map[string]string,
) []byte {
	t.Helper()

	files := map[string]string{
		path.Join(name, "extension.toml"): strings.Replace(
			registryManifestTOML(name, registryManifestOptions{}),
			`version = "0.2.1"`,
			fmt.Sprintf(`version = %q`, version),
			1,
		),
		path.Join(name, "VERSION.txt"): version + "\n",
	}
	for relativePath, content := range payload {
		files[path.Join(name, relativePath)] = content
	}
	return lifecycleTarGzFiles(t, files)
}

func lifecycleAgentPluginTarGz(
	t *testing.T,
	name string,
	version string,
	clientLayout bool,
	payload map[string]string,
) []byte {
	t.Helper()
	prefix := name
	if clientLayout {
		prefix = path.Join(name, ".claude-plugin")
	}
	files := map[string]string{
		path.Join(prefix, agentPluginManifestFileName): fmt.Sprintf(
			`{"$schema":%q,"name":%q,"version":%q}`,
			agentplugin.PluginSchemaID,
			name,
			version,
		),
	}
	for relativePath, content := range payload {
		files[path.Join(name, relativePath)] = content
	}
	return lifecycleTarGzFiles(t, files)
}

func lifecycleTarGzFiles(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	for name, content := range files {
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tarWriter.WriteHeader(header); err != nil {
			t.Fatalf("tarWriter.WriteHeader(%q) error = %v", name, err)
		}
		if _, err := tarWriter.Write([]byte(content)); err != nil {
			t.Fatalf("tarWriter.Write(%q) error = %v", name, err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatalf("tarWriter.Close() error = %v", err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatalf("gzipWriter.Close() error = %v", err)
	}
	return buffer.Bytes()
}

func lifecycleArchiveDigest(archive []byte) string {
	digest := sha256.Sum256(archive)
	return hex.EncodeToString(digest[:])
}

type lifecycleArtifactRoundTripper func(*http.Request) (*http.Response, error)

func (f lifecycleArtifactRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func lifecycleArtifactResponse(
	request *http.Request,
	status int,
	body []byte,
) *http.Response {
	return &http.Response{
		Body:       io.NopCloser(bytes.NewReader(body)),
		Header:     http.Header{"Content-Type": []string{"application/gzip"}},
		Request:    request,
		Status:     http.StatusText(status),
		StatusCode: status,
	}
}

func requireFileContains(t *testing.T, path string, want string) {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v", path, err)
	}
	if !strings.Contains(string(content), want) {
		t.Fatalf("file %q = %q, want contains %q", path, string(content), want)
	}
}

func testCuratedPreparedReinstall(t *testing.T, scenario string) {
	t.Helper()
	ctx := t.Context()
	env := newRegistryTestEnv(t)
	paths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	archives := map[string][]byte{
		"/1.tar.gz": lifecycleTarGzNamed(t, "reinstall-kit", "1.0.0"),
		"/2.tar.gz": lifecycleTarGzNamed(t, "reinstall-kit", "2.0.0"),
	}
	var acquisitions atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acquisitions.Add(1)
		if _, err := w.Write(archives[r.URL.Path]); err != nil {
			t.Errorf("write archive: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	request := MarketplaceInstallRequest{Slug: "team/reinstall-kit", ArtifactHTTPClient: server.Client(),
		Trust: &MarketplaceTrustEvidence{CatalogEntryID: "reinstall-kit", Version: "1.0.0",
			ArchiveDigestSHA256: lifecycleArchiveDigest(archives["/1.tar.gz"]),
			ArtifactURL:         server.URL + "/1.tar.gz", RegistryTier: ExtensionRegistryTierCommunity,
		},
	}
	installed, err := InstallMarketplaceManaged(ctx, paths, env.registry, nil, request)
	if err != nil {
		t.Fatal(err)
	}
	provenance := installed.Provenance
	switch scenario {
	case "display alias":
		provenance.SourceName = "renamed-local-alias"
	case "unclassified association":
		provenance.SourceRef, provenance.EntryID, provenance.CatalogEntryID, provenance.SourceName = "", "", "", ""
	case "foreign source":
		provenance.SourceRef = "https://example.com/another-catalog"
	case "foreign entry":
		provenance.EntryID = "another-entry"
	}
	manifest, err := LoadManifest(ManagedInstallPath(paths, installed.Name))
	if err != nil {
		t.Fatal(err)
	}
	if err := env.registry.Install(manifest, ManagedInstallPath(paths, installed.Name), installed.Checksum,
		WithInstallSource(SourceMarketplace), WithInstallReplaceExisting(), WithInstallProvenance(provenance),
		WithInstallRegistryMetadata("team/reinstall-kit", marketplacepkg.CompozyCatalogSource, "1.0.0"),
	); err != nil {
		t.Fatal(err)
	}
	installed, err = env.registry.Get(installed.Name)
	if err != nil {
		t.Fatal(err)
	}
	attachments, err := env.registry.Installations(ctx, installed.Name)
	if err != nil {
		t.Fatal(err)
	}
	request.Trust = &MarketplaceTrustEvidence{CatalogEntryID: "reinstall-kit", Version: "2.0.0",
		ArchiveDigestSHA256: lifecycleArchiveDigest(archives["/2.tar.gz"]),
		ArtifactURL:         server.URL + "/2.tar.gz", RegistryTier: ExtensionRegistryTierCommunity,
	}
	prepared, err := PrepareMarketplaceManagedInstall(ctx, paths, env.registry, nil, request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := prepared.Close(); err != nil {
			t.Error(err)
		}
	})
	candidateCommitted, restored, reloads := false, false, 0
	completionErr := errors.New("completion persistence unavailable")
	_, err = prepared.Reinstall(ctx, installed, nil,
		func(ExtensionInfo, *Manifest) error { candidateCommitted = true; return nil },
		func(context.Context, ExtensionInfo) error { restored = true; return nil },
		func(context.Context) error { reloads++; return nil },
		func(context.Context) error {
			if scenario == "completion failure" {
				return completionErr
			}
			return nil
		},
	)
	failed := scenario == "foreign source" || scenario == "foreign entry" || scenario == "completion failure"
	switch {
	case scenario == "foreign source" || scenario == "foreign entry":
		conflict, ok := errors.AsType[*ExtensionNameConflictError](err)
		if !ok || !errors.Is(err, ErrExtensionNameConflict) ||
			conflict.InstalledOrigin.SourceRef != provenance.SourceRef ||
			conflict.InstalledOrigin.EntryID != provenance.EntryID ||
			candidateCommitted ||
			reloads != 0 {
			t.Fatalf(
				"foreign acquisition reached mutation: %v, committed=%v reloads=%d",
				err,
				candidateCommitted,
				reloads,
			)
		}
	case scenario == "completion failure":
		if !errors.Is(err, completionErr) || !candidateCommitted || !restored || reloads != 2 {
			t.Fatalf(
				"completion rollback = %v, committed=%v restored=%v reloads=%d",
				err,
				candidateCommitted,
				restored,
				reloads,
			)
		}
	case err != nil:
		t.Fatal(err)
	}
	actual, err := env.registry.Get(installed.Name)
	if err != nil {
		t.Fatal(err)
	}
	expectedVersion := "2.0.0"
	if failed {
		expectedVersion = "1.0.0"
		expected := *installed
		if scenario == "completion failure" {
			// A restored package is a new lifecycle owner; stale cleanup must not act on it.
			if actual.lifecycleToken == installed.lifecycleToken || actual.lifecycleToken == "" {
				t.Fatal("rollback did not replace the lifecycle owner token")
			}
			expected.lifecycleToken = actual.lifecycleToken
		}
		if !reflect.DeepEqual(*actual, expected) {
			t.Fatal("failed reinstall changed the persisted package before-image")
		}
	} else if actual.Provenance.SourceRef != marketplacepkg.CompozyCatalogRef || actual.Provenance.EntryID != "reinstall-kit" {
		t.Fatalf("reinstall origin = %#v", actual.Provenance)
	}
	manifest, err = LoadManifest(ManagedInstallPath(paths, installed.Name))
	if err != nil || manifest.Version != expectedVersion {
		t.Fatalf("installed manifest = %#v, %v", manifest, err)
	}
	afterAttachments, err := env.registry.Installations(ctx, installed.Name)
	if err != nil || !reflect.DeepEqual(afterAttachments, attachments) {
		t.Fatalf("attachments changed: %v", err)
	}
	if acquisitions.Load() != 2 {
		t.Fatalf("reinstall reacquired its artifact: %d requests", acquisitions.Load())
	}
}

// Invariant: permanent removal commits the row delete with its tombstone, and any later failure restores the
// row and directory and clears the tombstone only once the row is back (Safety Invariant 1, UT-004).
// Owner: managed-removal rollback suite. Canonical suite: this file, next to RemoveManagedExtension tests.
func TestRemoveBuiltinPermanentlyCompensation(t *testing.T) {
	t.Run(
		"Should restore the row and install directory and leave no tombstone when the commit fails",
		func(t *testing.T) {
			env := newRegistryTestEnv(t)
			homePaths := seedBundledRegistryRow(t, env)
			commitErr := errors.New("commit failed")

			_, err := RemoveBuiltinPermanently(
				t.Context(), homePaths, env.registry, builtinPermanentTestName, "operator", nil,
				func(context.Context) error { return commitErr },
			)
			if !errors.Is(err, commitErr) {
				t.Fatalf("RemoveBuiltinPermanently(commit failure) error = %v, want commit failure", err)
			}
			info, err := env.registry.Get(builtinPermanentTestName)
			if err != nil || info.Source != SourceBundled {
				t.Fatalf("Get(after compensated removal) = %#v, %v; want the bundled row restored", info, err)
			}
			requireBuiltinDirExists(t, homePaths)
			tombstoned, err := env.registry.Tombstoned(t.Context(), builtinPermanentTestName)
			if err != nil || tombstoned {
				t.Fatalf("Tombstoned() = %v, %v; want false, nil after compensation", tombstoned, err)
			}
		},
	)

	t.Run("Should clear the tombstone once a reload failure restores the row", func(t *testing.T) {
		env := newRegistryTestEnv(t)
		homePaths := seedBundledRegistryRow(t, env)
		reloadErr := errors.New("reload failed")
		reloads := 0

		// Only the forward reload fails. The compensation's reload succeeds, so the restore completes.
		_, err := RemoveBuiltinPermanently(
			t.Context(), homePaths, env.registry, builtinPermanentTestName, "operator",
			func(context.Context) error {
				reloads++
				if reloads == 1 {
					return reloadErr
				}
				return nil
			}, nil,
		)
		if !errors.Is(err, reloadErr) {
			t.Fatalf("RemoveBuiltinPermanently(reload failure) error = %v, want reload failure", err)
		}
		if errors.Is(err, ErrExtensionRemovalCompensationFailed) {
			t.Fatalf("RemoveBuiltinPermanently(reload failure) error = %v, want a completed compensation", err)
		}
		if reloads != 2 {
			t.Fatalf("reload calls = %d, want 2: the forward reload and the compensation reload", reloads)
		}
		if _, err := env.registry.Get(builtinPermanentTestName); err != nil {
			t.Fatalf("Get(after reload compensation) error = %v, want the row restored", err)
		}
		requireBuiltinDirExists(t, homePaths)
		tombstoned, err := env.registry.Tombstoned(t.Context(), builtinPermanentTestName)
		if err != nil || tombstoned {
			t.Fatalf("Tombstoned() = %v, %v; want false, nil once the row is back", tombstoned, err)
		}
	})

	t.Run("Should commit the row delete, the tombstone, and the directory removal together", func(t *testing.T) {
		env := newRegistryTestEnv(t)
		homePaths := seedBundledRegistryRow(t, env)

		result, err := RemoveBuiltinPermanently(
			t.Context(), homePaths, env.registry, builtinPermanentTestName, "operator", nil, nil,
		)
		if err != nil {
			t.Fatalf("RemoveBuiltinPermanently() error = %v", err)
		}
		if result.Status != "removed" {
			t.Fatalf("RemoveBuiltinPermanently() status = %q, want removed", result.Status)
		}
		if _, err := env.registry.Get(builtinPermanentTestName); !errors.Is(err, ErrExtensionNotFound) {
			t.Fatalf("Get(after commit) error = %v, want ErrExtensionNotFound", err)
		}
		if _, err := os.Stat(ManagedInstallPath(homePaths, builtinPermanentTestName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(install dir after commit) error = %v, want not exist", err)
		}
		tombstones, err := env.registry.ListTombstones(t.Context())
		if err != nil || len(tombstones) != 1 || tombstones[0].RemovedBy != "operator" {
			t.Fatalf("ListTombstones() = %#v, %v; want one tombstone removed by operator", tombstones, err)
		}
	})

	t.Run("Should refuse a non-bundled row before staging or touching its directory", func(t *testing.T) {
		env := newRegistryTestEnv(t)
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		dir := seedMarketplaceRegistryRow(t, env, "dev-cycle")

		_, err = RemoveBuiltinPermanently(t.Context(), homePaths, env.registry, "dev-cycle", "operator", nil, nil)
		if !errors.Is(err, ErrExtensionNotBuiltin) {
			t.Fatalf("RemoveBuiltinPermanently(marketplace) error = %v, want ErrExtensionNotBuiltin", err)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("os.Stat(marketplace dir) error = %v, want the directory untouched", err)
		}
		if _, err := env.registry.Get("dev-cycle"); err != nil {
			t.Fatalf("Get(dev-cycle) error = %v, want the row untouched", err)
		}
	})

	t.Run(
		"Should keep the removal and its tombstone and name the restore path when compensation fails",
		func(t *testing.T) {
			env := newRegistryTestEnv(t)
			homePaths := seedBundledRegistryRow(t, env)
			reloadErr := errors.New("reload failed")
			reloads := 0

			_, err := RemoveBuiltinPermanently(
				t.Context(), homePaths, env.registry, builtinPermanentTestName, "operator",
				func(context.Context) error {
					// Only the forward reload corrupts the backup. The rollback restores the backup before the
					// reconciliation reload, so a second corruption would find no staged backup to break.
					reloads++
					if reloads == 1 {
						corruptStagedRemovalBackup(t, ManagedInstallPath(homePaths, builtinPermanentTestName))
					}
					return reloadErr
				}, nil,
			)
			if !errors.Is(err, ErrExtensionBuiltinRemovalCompensationFailed) ||
				!errors.Is(err, ErrExtensionRemovalCompensationFailed) {
				t.Fatalf(
					"RemoveBuiltinPermanently(compensation failure) error = %v, want both compensation sentinels",
					err,
				)
			}
			if !errors.Is(err, reloadErr) {
				t.Fatalf(
					"RemoveBuiltinPermanently(compensation failure) error = %v, want the reload cause in the chain",
					err,
				)
			}
			if !strings.Contains(err.Error(), "compozy extension restore "+builtinPermanentTestName) {
				t.Fatalf("RemoveBuiltinPermanently(compensation failure) error = %q, want the restore command", err)
			}
			if _, err := env.registry.Get(builtinPermanentTestName); !errors.Is(err, ErrExtensionNotFound) {
				t.Fatalf(
					"Get(after failed compensation) error = %v, want ErrExtensionNotFound: the row stays removed",
					err,
				)
			}
			tombstoned, err := env.registry.Tombstoned(t.Context(), builtinPermanentTestName)
			if err != nil || !tombstoned {
				t.Fatalf(
					"Tombstoned() = %v, %v; want true, nil: the committed removal keeps its tombstone",
					tombstoned,
					err,
				)
			}
			requireBuiltinDirAbsent(t, homePaths)
		},
	)

	t.Run(
		"Should remove the reinstalled row and keep the tombstone when the reload fails after the tombstone clear",
		func(t *testing.T) {
			env := newRegistryTestEnv(t)
			homePaths := seedBundledRegistryRow(t, env)
			reloadErr := errors.New("reload failed")

			// Every reload fails, so the compensation reaches its reload after the reinstall has cleared the tombstone.
			_, err := RemoveBuiltinPermanently(
				t.Context(), homePaths, env.registry, builtinPermanentTestName, "operator",
				func(context.Context) error { return reloadErr }, nil,
			)
			if !errors.Is(err, ErrExtensionBuiltinRemovalCompensationFailed) ||
				!errors.Is(err, ErrExtensionRemovalCompensationFailed) {
				t.Fatalf(
					"RemoveBuiltinPermanently(post-clear failure) error = %v, want both compensation sentinels",
					err,
				)
			}
			if !errors.Is(err, reloadErr) {
				t.Fatalf("RemoveBuiltinPermanently(post-clear failure) error = %v, want the reload cause", err)
			}
			if !strings.Contains(err.Error(), "compozy extension restore "+builtinPermanentTestName) {
				t.Fatalf("RemoveBuiltinPermanently(post-clear failure) error = %q, want the restore command", err)
			}
			if _, err := env.registry.Get(builtinPermanentTestName); !errors.Is(err, ErrExtensionNotFound) {
				t.Fatalf(
					"Get(after post-clear failure) error = %v, want ErrExtensionNotFound: the row must not stay installed",
					err,
				)
			}
			if _, err := os.Stat(
				ManagedInstallPath(homePaths, builtinPermanentTestName),
			); !errors.Is(
				err,
				os.ErrNotExist,
			) {
				t.Fatalf("os.Stat(install dir after post-clear failure) error = %v, want not exist", err)
			}
			tombstoned, err := env.registry.Tombstoned(t.Context(), builtinPermanentTestName)
			if err != nil || !tombstoned {
				t.Fatalf(
					"Tombstoned() = %v, %v; want true, nil: the failed compensation must keep the tombstone",
					tombstoned,
					err,
				)
			}
		},
	)

	t.Run(
		"Should reconcile the runtime after a failed compensation has removed the row and directory",
		func(t *testing.T) {
			env := newRegistryTestEnv(t)
			homePaths := seedBundledRegistryRow(t, env)
			reloadErr := errors.New("reload failed")
			reloads := 0
			reconciledRowGone := false
			reconciledDirGone := false

			_, err := RemoveBuiltinPermanently(
				t.Context(), homePaths, env.registry, builtinPermanentTestName, "operator",
				func(context.Context) error {
					reloads++
					if reloads == 1 {
						corruptStagedRemovalBackup(t, ManagedInstallPath(homePaths, builtinPermanentTestName))
						return reloadErr
					}
					// The second reload reconciles the runtime, so it must observe the cleaned removed state.
					_, getErr := env.registry.Get(builtinPermanentTestName)
					reconciledRowGone = errors.Is(getErr, ErrExtensionNotFound)
					_, statErr := os.Stat(ManagedInstallPath(homePaths, builtinPermanentTestName))
					reconciledDirGone = errors.Is(statErr, os.ErrNotExist)
					return nil
				}, nil,
			)
			if !errors.Is(err, ErrExtensionBuiltinRemovalCompensationFailed) ||
				!errors.Is(err, ErrExtensionRemovalCompensationFailed) {
				t.Fatalf(
					"RemoveBuiltinPermanently(compensation failure) error = %v, want both compensation sentinels",
					err,
				)
			}
			if reloads != 2 {
				t.Fatalf("reload calls = %d, want 2: the forward reload and the reconciliation reload", reloads)
			}
			if !reconciledRowGone || !reconciledDirGone {
				t.Fatalf(
					"reconciliation reload saw row gone = %v, directory gone = %v; want both before it runs",
					reconciledRowGone,
					reconciledDirGone,
				)
			}
			tombstoned, err := env.registry.Tombstoned(t.Context(), builtinPermanentTestName)
			if err != nil || !tombstoned {
				t.Fatalf("Tombstoned() = %v, %v; want true, nil after reconciliation", tombstoned, err)
			}
		},
	)

	t.Run(
		"Should join a failed reconciliation reload with the compensation error and keep both sentinels",
		func(t *testing.T) {
			env := newRegistryTestEnv(t)
			homePaths := seedBundledRegistryRow(t, env)
			forwardErr := errors.New("forward reload failed")
			reconcileErr := errors.New("reconciliation reload failed")
			reloads := 0

			_, err := RemoveBuiltinPermanently(
				t.Context(), homePaths, env.registry, builtinPermanentTestName, "operator",
				func(context.Context) error {
					reloads++
					if reloads == 1 {
						corruptStagedRemovalBackup(t, ManagedInstallPath(homePaths, builtinPermanentTestName))
						return forwardErr
					}
					return reconcileErr
				}, nil,
			)
			if !errors.Is(err, ErrExtensionBuiltinRemovalCompensationFailed) ||
				!errors.Is(err, ErrExtensionRemovalCompensationFailed) {
				t.Fatalf(
					"RemoveBuiltinPermanently(reconcile failure) error = %v, want both compensation sentinels",
					err,
				)
			}
			if !errors.Is(err, forwardErr) || !errors.Is(err, reconcileErr) {
				t.Fatalf(
					"RemoveBuiltinPermanently(reconcile failure) error = %v, want the forward and reconcile causes",
					err,
				)
			}
			if _, err := env.registry.Get(builtinPermanentTestName); !errors.Is(err, ErrExtensionNotFound) {
				t.Fatalf("Get(after reconcile failure) error = %v, want ErrExtensionNotFound", err)
			}
			requireBuiltinDirAbsent(t, homePaths)
			tombstoned, err := env.registry.Tombstoned(t.Context(), builtinPermanentTestName)
			if err != nil || !tombstoned {
				t.Fatalf("Tombstoned() = %v, %v; want true, nil: the removal keeps its tombstone", tombstoned, err)
			}
		},
	)

	t.Run("Should wrap a non-permanent compensation failure with the generic sentinel only", func(t *testing.T) {
		env := newRegistryTestEnv(t)
		homePaths := seedBundledRegistryRow(t, env)

		_, err := RemoveManagedExtension(
			t.Context(), homePaths, env.registry, builtinPermanentTestName,
			func(context.Context) error {
				corruptStagedRemovalBackup(t, ManagedInstallPath(homePaths, builtinPermanentTestName))
				return errors.New("reload failed")
			}, nil,
		)
		if !errors.Is(err, ErrExtensionRemovalCompensationFailed) {
			t.Fatalf(
				"RemoveManagedExtension(compensation failure) error = %v, want ErrExtensionRemovalCompensationFailed",
				err,
			)
		}
		if errors.Is(err, ErrExtensionBuiltinRemovalCompensationFailed) {
			t.Fatal("RemoveManagedExtension(compensation failure) reported the built-in sentinel without a tombstone")
		}
	})
}

func requireBuiltinDirExists(t *testing.T, homePaths compozyconfig.HomePaths) {
	t.Helper()
	if _, err := os.Stat(ManagedInstallPath(homePaths, builtinPermanentTestName)); err != nil {
		t.Fatalf("os.Stat(built-in install dir) error = %v, want the directory present", err)
	}
}

func requireBuiltinDirAbsent(t *testing.T, homePaths compozyconfig.HomePaths) {
	t.Helper()
	if _, err := os.Stat(ManagedInstallPath(homePaths, builtinPermanentTestName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("os.Stat(built-in install dir) error = %v, want the directory absent", err)
	}
}

// corruptStagedRemovalBackup breaks the manifest of the staged removal backup. It is called from a reload
// callback, which runs after the row delete and the directory staging, so the compensation's reinstall fails on
// the state a real compensation failure starts from.
func corruptStagedRemovalBackup(t *testing.T, installDir string) {
	t.Helper()
	parent := filepath.Dir(installDir)
	prefix := filepath.Base(installDir) + ".compozy-backup-"
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatalf("os.ReadDir(%q) error = %v", parent, err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		manifestPath := filepath.Join(parent, entry.Name(), manifestTOMLFileName)
		if err := os.WriteFile(manifestPath, []byte("name = [\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(staged manifest) error = %v", err)
		}
		return
	}
	t.Fatalf("no staged removal backup for %q in %q", installDir, parent)
}
