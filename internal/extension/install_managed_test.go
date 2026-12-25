package extensionpkg

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/testutil"
)

var _ LifecycleRegistry = (*recordingManagedInstallRegistry)(nil)

// Invariant: install planning names only declarations that will be created,
// carries their credential asks, and apply binds pre-existing profiles without
// seeding them or changing activation.
// Owner: extension managed-install declared-profile pipeline.
// Canonical suite: managed install tests.
func TestDeclaredProfileInstallPlanAndApply(t *testing.T) {
	t.Parallel()
	t.Run("Should reconcile declared profiles and preserve existing values", func(t *testing.T) {
		t.Parallel()
		testDeclaredProfileInstallPlanAndApply(t)
	})
	t.Run("Should report binding when an operator creates the profile after planning", func(t *testing.T) {
		t.Parallel()
		manager := &declaredProfileManagerStub{
			profiles: make(map[string]profilepkg.Profile),
			markers:  make(map[string]bool),
			beforeCreate: func(profiles map[string]profilepkg.Profile) {
				profiles["shared"] = profilepkg.Profile{
					ID: "operator-profile", Name: "shared", Color: "#112233",
					State: profilepkg.StateActive, CreatedAt: time.Unix(1, 0).UTC(),
				}
			},
		}
		results, err := ApplyDeclaredProfiles(t.Context(), manager, &Manifest{
			Name: "kit", Profiles: []ManifestProfile{{Name: "shared", Color: "#445566"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != 1 || results[0].Created || !results[0].Bound ||
			results[0].Profile.ID != "operator-profile" || results[0].Profile.Color != "#112233" {
			t.Fatalf("ApplyDeclaredProfiles(concurrent create) = %#v, want unchanged bound profile", results)
		}
	})
}

func testDeclaredProfileInstallPlanAndApply(t *testing.T) {
	t.Helper()

	manager := &declaredProfileManagerStub{
		profiles: map[string]profilepkg.Profile{
			"existing": {
				ID:    "pf-existing",
				Name:  "existing",
				Color: "#8e8eb5",
				Icon:  "circle",
				State: profilepkg.StateActive,
			},
		},
		markers: make(map[string]bool),
	}
	manifest := &Manifest{Name: "growth-kit", Profiles: []ManifestProfile{
		{
			Name: "growth", Color: "#5fbf85", Icon: "chart-line",
			Defaults:    ManifestProfileDefaults{Agent: "growth-analyst"},
			Credentials: []ManifestProfileCredential{{Provider: "openai", Slot: "api_key"}},
		},
		{Name: "existing", Color: "#e0635a", Icon: "flame"},
	}}
	plan, err := BuildDeclaredProfilePlan(t.Context(), manager, manifest)
	if err != nil {
		t.Fatalf("BuildDeclaredProfilePlan() error = %v", err)
	}
	if len(plan.Profiles) != 2 || !plan.Profiles[0].Create || len(plan.Profiles[0].NeedsSetup) != 1 ||
		plan.Profiles[1].Create {
		t.Fatalf("BuildDeclaredProfilePlan() = %#v, want create growth and bind existing", plan)
	}
	results, err := ApplyDeclaredProfiles(t.Context(), manager, manifest)
	if err != nil {
		t.Fatalf("ApplyDeclaredProfiles() error = %v", err)
	}
	if len(results) != 2 || !results[0].Created || results[0].Bound || results[1].Created || !results[1].Bound {
		t.Fatalf("ApplyDeclaredProfiles() = %#v, want created then bound", results)
	}
	if manager.profiles["existing"].Color != "#8e8eb5" || manager.profiles["existing"].Icon != "circle" {
		t.Fatalf("existing profile mutated to %#v", manager.profiles["existing"])
	}
	if manager.lastSeed.Defaults.Agent != "growth-analyst" || len(manager.lastSeed.CredentialAsks) != 1 {
		t.Fatalf("created seed = %#v, want defaults and credential ask", manager.lastSeed)
	}
}

type declaredProfileManagerStub struct {
	profiles     map[string]profilepkg.Profile
	markers      map[string]bool
	creations    map[string]string
	lastSeed     profilepkg.DeclaredSeed
	beforeCreate func(map[string]profilepkg.Profile)
}

func (s *declaredProfileManagerStub) CreateDeclared(
	_ context.Context,
	in profilepkg.DeclaredInput,
) (profilepkg.Profile, error) {
	if s.beforeCreate != nil {
		s.beforeCreate(s.profiles)
	}
	key := in.Extension + "\x00" + in.Name
	if s.markers[key] {
		return s.profiles[in.Name], nil
	}
	s.markers[key] = true
	if existing, ok := s.profiles[in.Name]; ok {
		return existing, nil
	}
	s.lastSeed = in.Seed
	created := profilepkg.Profile{
		ID: "pf-" + in.Name, Name: in.Name, Color: in.Seed.Color, Icon: in.Seed.Icon,
		State: profilepkg.StateActive, CreatedAt: time.Now().UTC(),
	}
	s.profiles[in.Name] = created
	if s.creations == nil {
		s.creations = make(map[string]string)
	}
	s.creations[key] = created.ID
	return created, nil
}

func (s *declaredProfileManagerStub) HasDeclaredCreation(
	_ context.Context,
	extension, name, profileID string,
) (bool, error) {
	return profileID != "" && s.creations[extension+"\x00"+name] == profileID, nil
}

func (s *declaredProfileManagerStub) GetByName(_ context.Context, name string) (profilepkg.Profile, error) {
	profile, ok := s.profiles[name]
	if !ok {
		return profilepkg.Profile{}, profilepkg.ErrNotFound
	}
	return profile, nil
}

func (s *declaredProfileManagerStub) HasDeclaredMarker(
	_ context.Context,
	extension, name string,
) (bool, error) {
	return s.markers[extension+"\x00"+name], nil
}

type managedInstallRegistryStub struct {
	getFn     func(string) (*ExtensionInfo, error)
	installFn func(*Manifest, string, string, ...InstallOption) error
}

type managedInstallReconcileRegistryStub struct {
	infos []ExtensionInfo
	err   error
}

func (s managedInstallReconcileRegistryStub) List() ([]ExtensionInfo, error) {
	return append([]ExtensionInfo(nil), s.infos...), s.err
}

func (s managedInstallRegistryStub) Get(name string) (*ExtensionInfo, error) {
	if s.getFn != nil {
		return s.getFn(name)
	}
	return nil, ErrExtensionNotFound
}

func (s managedInstallRegistryStub) List() ([]ExtensionInfo, error) {
	return nil, nil
}

func (s managedInstallRegistryStub) Disable(string) error { return nil }

func (s managedInstallRegistryStub) Uninstall(string) error { return nil }

func (s managedInstallRegistryStub) Install(
	manifest *Manifest,
	path string,
	checksum string,
	opts ...InstallOption,
) error {
	if s.installFn != nil {
		return s.installFn(manifest, path, checksum, opts...)
	}
	return nil
}

func TestManagedInstallHelpers(t *testing.T) {
	t.Parallel()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if got := ManagedInstallRoot(homePaths); got == "" {
		t.Fatal("ManagedInstallRoot() returned empty path")
	}
	if got, want := ManagedInstallPath(
		homePaths,
		" test-ext ",
	), filepath.Join(
		homePaths.HomeDir,
		managedInstallDirName,
		"test-ext",
	); got != want {
		t.Fatalf("ManagedInstallPath() = %q, want %q", got, want)
	}
	if got, err := ManagedInstallPathChecked(homePaths, " test-ext "); err != nil || got != filepath.Join(
		homePaths.HomeDir,
		managedInstallDirName,
		"test-ext",
	) {
		t.Fatalf("ManagedInstallPathChecked() = %q, %v; want contained path", got, err)
	}
	for _, name := range []string{"../escape", "nested/name", `nested\name`, ".", "..", "marketplace", "/abs"} {
		t.Run("Should reject unsafe name "+name, func(t *testing.T) {
			t.Parallel()

			if got, err := ManagedInstallPathChecked(homePaths, name); err == nil {
				t.Fatalf("ManagedInstallPathChecked(%q) = %q, nil; want error", name, got)
			}
		})
	}

	stagingDir, err := NewManagedInstallStagingDir(homePaths)
	if err != nil {
		t.Fatalf("NewManagedInstallStagingDir() error = %v", err)
	}
	if _, err := os.Stat(stagingDir); err != nil {
		t.Fatalf("os.Stat(stagingDir) error = %v", err)
	}
	if err := os.RemoveAll(stagingDir); err != nil {
		t.Fatalf("os.RemoveAll(stagingDir) error = %v", err)
	}
}

func TestReconcileManagedExtensionArtifacts(t *testing.T) {
	t.Parallel()

	t.Run("Should restore committed artifacts and remove managed residues", func(t *testing.T) {
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		root := ManagedInstallRoot(homePaths)
		registered := filepath.Join(root, "registered")
		backup := registered + managedInstallBackupMarker + "1755280000000000000"
		orphan := filepath.Join(root, "orphan")
		retired := filepath.Join(root, "dev-cycle")
		staging := filepath.Join(root, managedInstallStagingPrefix+"interrupted")
		for _, path := range []string{registered, backup, orphan, retired, staging, homePaths.ExtensionDataRoot} {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatalf("MkdirAll(%q) error = %v", path, err)
			}
		}
		writeFile(t, filepath.Join(registered, manifestTOMLFileName), "candidate")
		writeFile(t, filepath.Join(backup, manifestTOMLFileName), "committed")
		writeFile(t, filepath.Join(orphan, manifestTOMLFileName), "orphan")
		writeFile(t, filepath.Join(retired, "state"), "preserved-retired-package")
		writeFile(t, filepath.Join(staging, "partial"), "staged")
		dataSentinel := filepath.Join(homePaths.ExtensionDataRoot, "registered", "state")
		if err := os.MkdirAll(filepath.Dir(dataSentinel), 0o755); err != nil {
			t.Fatalf("MkdirAll(data sentinel) error = %v", err)
		}
		writeFile(t, dataSentinel, "preserve")
		quarantine := filepath.Join(homePaths.ExtensionDataRoot, "removed.compozy-quarantine-1755280000000000000")
		if err := os.MkdirAll(quarantine, 0o755); err != nil {
			t.Fatalf("MkdirAll(quarantine) error = %v", err)
		}
		writeFile(t, filepath.Join(quarantine, "state"), "residue")
		committedChecksum, err := ComputeDirectoryChecksum(backup)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(backup) error = %v", err)
		}
		registry := managedInstallReconcileRegistryStub{infos: []ExtensionInfo{{
			Name:         "registered",
			ManifestPath: filepath.Join(registered, manifestTOMLFileName),
			Checksum:     committedChecksum,
		}}}

		if err := ReconcileManagedExtensionArtifacts(homePaths, registry, slog.New(slog.DiscardHandler)); err != nil {
			t.Fatalf("ReconcileManagedExtensionArtifacts() error = %v", err)
		}
		retiredData, err := os.ReadFile(filepath.Join(retired, "state"))
		if err != nil || string(retiredData) != "preserved-retired-package" {
			t.Fatalf("retired package lost on next boot: %q, %v", retiredData, err)
		}

		content, err := os.ReadFile(filepath.Join(registered, manifestTOMLFileName))
		if err != nil || string(content) != "committed" {
			t.Fatalf("registered artifact = %q, %v; want restored committed bytes", content, err)
		}
		for _, removed := range []string{backup, orphan, staging} {
			if _, statErr := os.Lstat(removed); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("orphan %q stat error = %v, want not exists", removed, statErr)
			}
		}
		assertManagedOrphan(t, homePaths, "orphan", manifestTOMLFileName, "orphan")
		if _, statErr := os.Lstat(quarantine); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("quarantine stat error = %v, want startup sweep removal", statErr)
		}
		data, err := os.ReadFile(dataSentinel)
		if err != nil || string(data) != "preserve" {
			t.Fatalf("extension data = %q, %v; want preserved", data, err)
		}
	})
}

func TestReconcileManagedExtensionArtifactsRejectsEscapedRoot(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("directory symlink setup is platform-specific")
	}
	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	outside := t.TempDir()
	sentinel := filepath.Join(outside, "sentinel")
	writeFile(t, sentinel, "preserve")
	if err := os.Symlink(outside, ManagedInstallRoot(homePaths)); err != nil {
		t.Fatalf("Symlink(managed root) error = %v", err)
	}
	if err := ReconcileManagedExtensionArtifacts(
		homePaths, managedInstallReconcileRegistryStub{}, slog.New(slog.DiscardHandler),
	); err == nil ||
		!strings.Contains(err.Error(), "escapes home") {
		t.Fatalf("ReconcileManagedExtensionArtifacts(symlink root) error = %v, want containment failure", err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "preserve" {
		t.Fatalf("outside sentinel = %q, %v; want preserved", data, err)
	}
}

func TestReconcileManagedExtensionArtifactsRejectsBackupLookalikes(t *testing.T) {
	t.Parallel()

	t.Run("Should not restore a non-generated backup suffix", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		root := ManagedInstallRoot(homePaths)
		registered := filepath.Join(root, "registered")
		lookalike := registered + managedInstallBackupMarker + "interrupted"
		for _, path := range []string{registered, lookalike} {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatalf("MkdirAll(%q) error = %v", path, err)
			}
		}
		writeFile(t, filepath.Join(registered, manifestTOMLFileName), "candidate")
		writeFile(t, filepath.Join(lookalike, manifestTOMLFileName), "lookalike")
		if err := ReconcileManagedExtensionArtifacts(homePaths, managedInstallReconcileRegistryStub{
			infos: []ExtensionInfo{{
				Name: "registered", ManifestPath: filepath.Join(registered, manifestTOMLFileName), Checksum: "expected",
			}},
		}, slog.New(slog.DiscardHandler)); err != nil {
			t.Fatalf("ReconcileManagedExtensionArtifacts() error = %v", err)
		}
		content, err := os.ReadFile(filepath.Join(registered, manifestTOMLFileName))
		if err != nil || string(content) != "candidate" {
			t.Fatalf("registered artifact = %q, %v; want candidate untouched", content, err)
		}
		if _, err := os.Lstat(lookalike); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("lookalike stat error = %v, want moved aside as an orphan", err)
		}
		assertManagedOrphan(t, homePaths, filepath.Base(lookalike), manifestTOMLFileName, "lookalike")
	})
}

// Suite: managed extension reconciliation
// Invariant: one folder that the pass cannot match never stops the daemon, and
// the pass never deletes content that the installer did not create.
// Boundary IN: ReconcileManagedExtensionArtifacts and ListManagedOrphans.
// Boundary OUT: the doctor report and the extension runtime.
func TestReconcileManagedExtensionArtifactsKeepsUnmatchedContent(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T, folders ...string) compozyconfig.HomePaths {
		t.Helper()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		for _, folder := range folders {
			path := filepath.Join(ManagedInstallRoot(homePaths), folder)
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatalf("MkdirAll(%q) error = %v", path, err)
			}
			writeFile(t, filepath.Join(path, "state"), folder)
		}
		return homePaths
	}
	reconcile := func(t *testing.T, homePaths compozyconfig.HomePaths, infos ...ExtensionInfo) {
		t.Helper()
		if err := ReconcileManagedExtensionArtifacts(
			homePaths, managedInstallReconcileRegistryStub{infos: infos}, slog.New(slog.DiscardHandler),
		); err != nil {
			t.Fatalf("ReconcileManagedExtensionArtifacts() error = %v", err)
		}
	}
	assertState := func(t *testing.T, homePaths compozyconfig.HomePaths, folder string) {
		t.Helper()
		content, err := os.ReadFile(filepath.Join(ManagedInstallRoot(homePaths), folder, "state"))
		if err != nil || string(content) != folder {
			t.Fatalf("folder %q = %q, %v; want its content untouched", folder, content, err)
		}
	}

	t.Run("Should keep the installed folder when no artifact matches the registry", func(t *testing.T) {
		t.Parallel()

		backup := "registered" + managedInstallBackupMarker + "1755280000000000000"
		homePaths := setup(t, "registered", backup)
		reconcile(t, homePaths, ExtensionInfo{
			Name:         "registered",
			ManifestPath: filepath.Join(ManagedInstallRoot(homePaths), "registered", manifestTOMLFileName),
			Checksum:     "checksum-of-neither",
		})

		assertState(t, homePaths, "registered")
		if _, err := os.Lstat(filepath.Join(ManagedInstallRoot(homePaths), backup)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("backup stat error = %v, want moved aside", err)
		}
		assertManagedOrphan(t, homePaths, "registered", "state", backup)
	})

	t.Run("Should not touch the files of an extension with an unreadable registry row", func(t *testing.T) {
		t.Parallel()

		backup := "unreadable" + managedInstallBackupMarker + "1755280000000000000"
		homePaths := setup(t, "unreadable", backup)
		reconcile(t, homePaths, ExtensionInfo{Name: "unreadable", ManifestPath: "relative/extension.toml"})

		assertState(t, homePaths, "unreadable")
		assertState(t, homePaths, backup)
	})

	t.Run("Should delete a moved folder only after the retention time", func(t *testing.T) {
		t.Parallel()

		now := time.Now().UTC()
		recent := managedInstallOrphanPrefix + "recent-" + strconv.FormatInt(now.Add(-time.Hour).UnixNano(), 10)
		expired := managedInstallOrphanPrefix + "expired-" +
			strconv.FormatInt(now.Add(-ManagedOrphanRetention-time.Hour).UnixNano(), 10)
		foreign := managedInstallOrphanPrefix + "without-time"
		homePaths := setup(t, recent, expired, foreign)
		reconcile(t, homePaths)

		assertState(t, homePaths, recent)
		assertState(t, homePaths, foreign)
		if _, err := os.Lstat(filepath.Join(ManagedInstallRoot(homePaths), expired)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expired orphan stat error = %v, want not exists", err)
		}
	})
}

func assertManagedOrphan(
	t *testing.T, homePaths compozyconfig.HomePaths, name string, file string, content string,
) {
	t.Helper()

	orphans, err := ListManagedOrphans(homePaths)
	if err != nil {
		t.Fatalf("ListManagedOrphans() error = %v", err)
	}
	if len(orphans) != 1 || orphans[0].Name != name {
		t.Fatalf("ListManagedOrphans() = %#v, want one folder %q", orphans, name)
	}
	data, err := os.ReadFile(filepath.Join(orphans[0].Path, file))
	if err != nil || string(data) != content {
		t.Fatalf("moved folder content = %q, %v; want %q", data, err, content)
	}
}

func TestRemoveManagedInstallContainment(t *testing.T) {
	t.Parallel()

	t.Run("Should remove a contained managed install", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		target, err := ManagedInstallPathChecked(homePaths, "test-ext")
		if err != nil {
			t.Fatalf("ManagedInstallPathChecked() error = %v", err)
		}
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(target) error = %v", err)
		}
		if err := RemoveManagedInstall(homePaths, "test-ext"); err != nil {
			t.Fatalf("RemoveManagedInstall() error = %v", err)
		}
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Lstat(target) error = %v, want not exists", err)
		}
	})

	t.Run("Should reject a managed install symlink that resolves outside the root", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		root := ManagedInstallRoot(homePaths)
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(root) error = %v", err)
		}
		outside := t.TempDir()
		sentinel := filepath.Join(outside, "sentinel")
		if err := os.WriteFile(sentinel, []byte("preserve"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(sentinel) error = %v", err)
		}
		target, err := ManagedInstallPathChecked(homePaths, "test-ext")
		if err != nil {
			t.Fatalf("ManagedInstallPathChecked() error = %v", err)
		}
		if err := os.Symlink(outside, target); err != nil {
			t.Fatalf("os.Symlink(outside, target) error = %v", err)
		}
		if err := RemoveManagedInstall(homePaths, "test-ext"); err == nil {
			t.Fatal("RemoveManagedInstall() error = nil, want containment refusal")
		}
		if got, err := os.ReadFile(sentinel); err != nil || string(got) != "preserve" {
			t.Fatalf("os.ReadFile(sentinel) = %q, %v; want preserved", got, err)
		}
	})
}

func TestInstallLocalManagedRejectsUnsafeManifestName(t *testing.T) {
	t.Parallel()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	registry := managedInstallRegistryStub{
		installFn: func(*Manifest, string, string, ...InstallOption) error {
			t.Fatal("Install should not be called for unsafe managed extension names")
			return nil
		},
	}

	err = InstallLocalManaged(
		homePaths,
		registry,
		&Manifest{Name: "../escape", Version: "1.0.0"},
		filepath.Join(t.TempDir(), "missing-source"),
		"sha256:unused",
	)
	if err == nil {
		t.Fatal("InstallLocalManaged() error = nil, want unsafe name rejection")
	}
	escapedPath := filepath.Join(homePaths.HomeDir, "..", "escape")
	if _, statErr := os.Stat(escapedPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("os.Stat(%q) error = %v, want not exists", escapedPath, statErr)
	}
}

func TestCopyInstallTreeRejectsEmptyPaths(t *testing.T) {
	t.Parallel()

	t.Run("Should reject an empty source directory", func(t *testing.T) {
		t.Parallel()

		err := copyInstallTree(" ", filepath.Join(t.TempDir(), "target"))
		if err == nil || !strings.Contains(err.Error(), "source directory is required") {
			t.Fatalf("copyInstallTree(empty source) error = %v, want required source", err)
		}
	})

	t.Run("Should reject an empty target directory", func(t *testing.T) {
		t.Parallel()

		err := copyInstallTree(t.TempDir(), " ")
		if err == nil || !strings.Contains(err.Error(), "target directory is required") {
			t.Fatalf("copyInstallTree(empty target) error = %v, want required target", err)
		}
	})
}

func TestCopyInstallTreeMaterializesSymlinkTargets(t *testing.T) {
	t.Parallel()

	sourceDir := filepath.Join(t.TempDir(), "source")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(source) error = %v", err)
	}

	internalDir := filepath.Join(sourceDir, "vendor", "extension-sdk")
	if err := os.MkdirAll(filepath.Join(internalDir, "bin"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(internal) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(internalDir, "package.json"),
		[]byte("{\"name\":\"@compozy/extension-sdk\"}\n"),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(package.json) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(internalDir, "bin", "tsc"),
		[]byte("#!/usr/bin/env node\n"),
		0o755,
	); err != nil {
		t.Fatalf("os.WriteFile(tsc) error = %v", err)
	}

	if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules", "@compozy"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(node_modules/@compozy) error = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules", ".bin"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(node_modules/.bin) error = %v", err)
	}
	if err := os.Symlink(
		filepath.Join(sourceDir, "vendor", "extension-sdk"),
		filepath.Join(sourceDir, "node_modules", "@compozy", "extension-sdk"),
	); err != nil {
		t.Skipf("os.Symlink(directory) unavailable: %v", err)
	}
	if err := os.Symlink(
		filepath.Join(sourceDir, "vendor", "extension-sdk", "bin", "tsc"),
		filepath.Join(sourceDir, "node_modules", ".bin", "tsc"),
	); err != nil {
		t.Skipf("os.Symlink(file) unavailable: %v", err)
	}

	targetDir := filepath.Join(t.TempDir(), "target")
	if err := copyInstallTree(sourceDir, targetDir); err != nil {
		t.Fatalf("copyInstallTree() error = %v", err)
	}

	copiedDir := filepath.Join(targetDir, "node_modules", "@compozy", "extension-sdk")
	info, err := os.Lstat(copiedDir)
	if err != nil {
		t.Fatalf("os.Lstat(%q) error = %v", copiedDir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("copied sdk dir mode = %v, want materialized directory", info.Mode())
	}
	if !info.IsDir() {
		t.Fatalf("copied sdk dir IsDir() = false, want true")
	}
	if _, err := os.Stat(filepath.Join(copiedDir, "package.json")); err != nil {
		t.Fatalf("os.Stat(copied package.json) error = %v", err)
	}

	copiedFile := filepath.Join(targetDir, "node_modules", ".bin", "tsc")
	fileInfo, err := os.Lstat(copiedFile)
	if err != nil {
		t.Fatalf("os.Lstat(%q) error = %v", copiedFile, err)
	}
	if fileInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("copied tsc mode = %v, want materialized file", fileInfo.Mode())
	}
	if fileInfo.IsDir() {
		t.Fatalf("copied tsc IsDir() = true, want file")
	}
	content, err := os.ReadFile(copiedFile)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v", copiedFile, err)
	}
	if string(content) != "#!/usr/bin/env node\n" {
		t.Fatalf("copied tsc content = %q, want script payload", string(content))
	}
}

func TestCopyInstallTreeRetainsResolvedSymlinkAuthority(t *testing.T) {
	t.Parallel()

	sourceDir := filepath.Join(t.TempDir(), "source")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(source) error = %v", err)
	}
	safePath := filepath.Join(sourceDir, "safe.txt")
	if err := os.WriteFile(safePath, []byte("safe"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(safe) error = %v", err)
	}
	outsidePath := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outsidePath, []byte("outside-secret"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(outside) error = %v", err)
	}
	linkPath := filepath.Join(sourceDir, "link.txt")
	if err := os.Symlink("safe.txt", linkPath); err != nil {
		t.Skipf("os.Symlink(internal) unavailable: %v", err)
	}

	var swapErr error
	targetDir := filepath.Join(t.TempDir(), "target")
	err := copyInstallTreeWithHooks(sourceDir, targetDir, installCopyHooks{
		afterSymlinkResolve: func() {
			if err := os.Remove(linkPath); err != nil {
				swapErr = fmt.Errorf("remove resolved symlink: %w", err)
				return
			}
			if err := os.Symlink(outsidePath, linkPath); err != nil {
				swapErr = fmt.Errorf("replace resolved symlink: %w", err)
			}
		},
	})
	if swapErr != nil {
		t.Fatalf("symlink swap error = %v", swapErr)
	}
	if err != nil {
		t.Fatalf("copyInstallTreeWithHooks() error = %v", err)
	}
	copied, err := os.ReadFile(filepath.Join(targetDir, "link.txt"))
	if err != nil {
		t.Fatalf("os.ReadFile(copied link) error = %v", err)
	}
	if string(copied) != "safe" {
		t.Fatalf("copied link = %q, want originally resolved in-root bytes", copied)
	}
}

func TestCopyInstallTreeCopiesDeclaredRuntimeNodeModulesOnly(t *testing.T) {
	t.Parallel()

	sourceDir := filepath.Join(t.TempDir(), "source")
	if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules", "@compozy"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(source node_modules) error = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules", "@types"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(source @types) error = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules", ".bin"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(source .bin) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(sourceDir, "package.json"),
		[]byte(
			"{\"dependencies\":{\"@compozy/extension-sdk\":\"workspace:*\",\"@compozy/extension-utils\":\"workspace:*\"},\"devDependencies\":{\"@types/node\":\"^25.5.2\",\"typescript\":\"^6.0.2\"}}\n",
		),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(source package.json) error = %v", err)
	}

	runtimePackageDir := filepath.Join(sourceDir, "vendor", "extension-sdk")
	if err := os.MkdirAll(filepath.Join(runtimePackageDir, "dist"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(runtime package) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(runtimePackageDir, "package.json"),
		[]byte("{\"name\":\"@compozy/extension-sdk\",\"main\":\"./dist/index.js\"}\n"),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(runtime package.json) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(runtimePackageDir, "dist", "index.js"),
		[]byte("export const runtime = true;\n"),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(runtime dist) error = %v", err)
	}
	runtimeUtilsDir := filepath.Join(sourceDir, "vendor", "extension-utils")
	if err := os.MkdirAll(runtimeUtilsDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(runtime utils) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(runtimeUtilsDir, "package.json"),
		[]byte("{\"name\":\"@compozy/extension-utils\"}\n"),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(runtime utils package.json) error = %v", err)
	}

	typescriptDir := filepath.Join(t.TempDir(), "typescript")
	if err := os.MkdirAll(filepath.Join(typescriptDir, "bin"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(typescript) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(typescriptDir, "bin", "tsc"),
		[]byte("#!/usr/bin/env node\n"),
		0o755,
	); err != nil {
		t.Fatalf("os.WriteFile(tsc) error = %v", err)
	}

	nodeTypesDir := filepath.Join(t.TempDir(), "node-types")
	if err := os.MkdirAll(nodeTypesDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(node types) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(nodeTypesDir, "index.d.ts"), []byte("export {};\n"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(node types) error = %v", err)
	}

	if err := os.Symlink(
		runtimePackageDir,
		filepath.Join(sourceDir, "node_modules", "@compozy", "extension-sdk"),
	); err != nil {
		t.Skipf("os.Symlink(runtime dependency) unavailable: %v", err)
	}
	if err := os.Symlink(
		runtimeUtilsDir,
		filepath.Join(sourceDir, "node_modules", "@compozy", "extension-utils"),
	); err != nil {
		t.Skipf("os.Symlink(second runtime dependency) unavailable: %v", err)
	}
	if err := os.Symlink(typescriptDir, filepath.Join(sourceDir, "node_modules", "typescript")); err != nil {
		t.Skipf("os.Symlink(dev dependency) unavailable: %v", err)
	}
	if err := os.Symlink(nodeTypesDir, filepath.Join(sourceDir, "node_modules", "@types", "node")); err != nil {
		t.Skipf("os.Symlink(dev dependency) unavailable: %v", err)
	}
	if err := os.Symlink(
		filepath.Join(typescriptDir, "bin", "tsc"),
		filepath.Join(sourceDir, "node_modules", ".bin", "tsc"),
	); err != nil {
		t.Skipf("os.Symlink(dev binary) unavailable: %v", err)
	}

	targetDir := filepath.Join(t.TempDir(), "target")
	if err := copyInstallTree(sourceDir, targetDir); err != nil {
		t.Fatalf("copyInstallTree() error = %v", err)
	}

	copiedRuntimeDir := filepath.Join(targetDir, "node_modules", "@compozy", "extension-sdk")
	info, err := os.Lstat(copiedRuntimeDir)
	if err != nil {
		t.Fatalf("os.Lstat(%q) error = %v", copiedRuntimeDir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("copied runtime dir mode = %v, want materialized directory", info.Mode())
	}
	if _, err := os.Stat(filepath.Join(copiedRuntimeDir, "package.json")); err != nil {
		t.Fatalf("os.Stat(copied runtime package.json) error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(copiedRuntimeDir, "dist", "index.js")); err != nil {
		t.Fatalf("os.Stat(copied runtime dist) error = %v", err)
	}
	if _, err := os.Stat(
		filepath.Join(targetDir, "node_modules", "@compozy", "extension-utils", "package.json"),
	); err != nil {
		t.Fatalf("os.Stat(copied second scoped runtime package) error = %v", err)
	}

	if _, err := os.Stat(filepath.Join(targetDir, "node_modules", "typescript")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("os.Stat(copied dev dependency) error = %v, want not exists", err)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "node_modules", "@types")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("os.Stat(copied dev types) error = %v, want not exists", err)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "node_modules", ".bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("os.Stat(copied dev bin) error = %v, want not exists", err)
	}
}

func TestCopyInstallTreeRejectsRuntimeDependencySymlinkOutsideSourceRoot(t *testing.T) {
	t.Parallel()

	sourceDir := filepath.Join(t.TempDir(), "source")
	if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules"), 0o755); err != nil {
		t.Fatalf("os.MkdirAll(source node_modules) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(sourceDir, "package.json"),
		[]byte("{\"dependencies\":{\"escape\":\"1.0.0\"}}\n"),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(source package.json) error = %v", err)
	}

	outsideDir := filepath.Join(t.TempDir(), "escape")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(outside) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(outside package.json) error = %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(sourceDir, "node_modules", "escape")); err != nil {
		t.Skipf("os.Symlink(runtime dependency) unavailable: %v", err)
	}

	err := copyInstallTree(sourceDir, filepath.Join(t.TempDir(), "target"))
	if err == nil {
		t.Fatal("copyInstallTree() error = nil, want symlink escape rejection")
	}
	if !strings.Contains(err.Error(), "reject runtime dependency symlink") {
		t.Fatalf("copyInstallTree() error = %v, want runtime dependency symlink rejection", err)
	}
}

func TestInstallLocalManaged(t *testing.T) {
	t.Parallel()

	for _, boundary := range []managedInstallBoundary{
		managedInstallBoundaryStaged,
		managedInstallBoundaryFinalMoved,
	} {
		t.Run("Should leave no visible state after interruption at "+string(boundary), func(t *testing.T) {
			t.Parallel()

			sourceDir := t.TempDir()
			writeFile(t, filepath.Join(sourceDir, manifestTOMLFileName), "[extension]\nname = \"interrupted-ext\"\n")
			checksum, err := ComputeDirectoryChecksum(sourceDir)
			if err != nil {
				t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
			}
			homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			installCalls := 0
			registry := managedInstallRegistryStub{installFn: func(
				*Manifest,
				string,
				string,
				...InstallOption,
			) error {
				installCalls++
				return nil
			}}
			interruption := errors.New("injected interruption")
			err = InstallLocalManaged(
				homePaths,
				registry,
				&Manifest{Name: "interrupted-ext"},
				sourceDir,
				checksum,
				withManagedInstallBoundaryObserver(func(current managedInstallBoundary) error {
					if current == boundary {
						return interruption
					}
					return nil
				}),
			)
			if !errors.Is(err, interruption) {
				t.Fatalf("InstallLocalManaged(interrupted) error = %v, want %v", err, interruption)
			}
			if installCalls != 0 {
				t.Fatalf("registry install calls after interruption = %d, want zero", installCalls)
			}
			finalDir := ManagedInstallPath(homePaths, "interrupted-ext")
			if _, statErr := os.Stat(finalDir); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("final dir after interruption stat error = %v, want not exists", statErr)
			}

			if err := InstallLocalManaged(
				homePaths,
				registry,
				&Manifest{Name: "interrupted-ext"},
				sourceDir,
				checksum,
			); err != nil {
				t.Fatalf("InstallLocalManaged(retry) error = %v", err)
			}
			if installCalls != 1 {
				t.Fatalf("registry install calls after retry = %d, want one", installCalls)
			}
		})
	}

	t.Run("Should use the installed checksum for materialized symlinks", func(t *testing.T) {
		t.Parallel()

		sourceDir := filepath.Join(t.TempDir(), "source")
		if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules"), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(source) error = %v", err)
		}

		internalFile := filepath.Join(sourceDir, "vendor", "external.js")
		if err := os.MkdirAll(filepath.Dir(internalFile), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(vendor) error = %v", err)
		}
		if err := os.WriteFile(internalFile, []byte("export const value = 1;\n"), 0o644); err != nil {
			t.Fatalf("os.WriteFile(internal) error = %v", err)
		}
		if err := os.Symlink(internalFile, filepath.Join(sourceDir, "node_modules", "external.js")); err != nil {
			t.Skipf("os.Symlink(file) unavailable: %v", err)
		}

		sourceChecksum, err := ComputeDirectoryChecksum(sourceDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
		}
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := &recordingManagedInstallRegistry{}
		manifest := &Manifest{Name: "symlink-ext"}

		if err := InstallLocalManaged(homePaths, registry, manifest, sourceDir, sourceChecksum); err != nil {
			t.Fatalf("InstallLocalManaged() error = %v", err)
		}

		finalDir := ManagedInstallPath(homePaths, manifest.Name)
		finalChecksum, err := ComputeDirectoryChecksum(finalDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(final) error = %v", err)
		}
		if got := registry.installedChecksum; got != finalChecksum {
			t.Fatalf("registry installed checksum = %q, want %q", got, finalChecksum)
		}
		if finalChecksum == sourceChecksum {
			t.Fatalf(
				"final checksum = %q, want checksum different from source symlink tree %q",
				finalChecksum,
				sourceChecksum,
			)
		}
	})

	t.Run("Should keep managed installs enabled by default", func(t *testing.T) {
		t.Parallel()

		sourceDir := t.TempDir()
		writeFile(t, filepath.Join(sourceDir, manifestTOMLFileName), "[extension]\nname = \"inert-ext\"\n")
		sourceChecksum, err := ComputeDirectoryChecksum(sourceDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
		}
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := &recordingManagedInstallRegistry{}

		if err := InstallLocalManaged(
			homePaths,
			registry,
			&Manifest{Name: "inert-ext"},
			sourceDir,
			sourceChecksum,
		); err != nil {
			t.Fatalf("InstallLocalManaged() error = %v", err)
		}
		if !registry.installedEnabled {
			t.Fatal("registry installed enabled = false, want default-on")
		}
	})

	t.Run("Should honor an explicit enabled state", func(t *testing.T) {
		t.Parallel()

		sourceDir := t.TempDir()
		writeFile(t, filepath.Join(sourceDir, manifestTOMLFileName), "[extension]\nname = \"enabled-ext\"\n")
		sourceChecksum, err := ComputeDirectoryChecksum(sourceDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
		}
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := &recordingManagedInstallRegistry{}

		if err := InstallLocalManaged(
			homePaths,
			registry,
			&Manifest{Name: "enabled-ext"},
			sourceDir,
			sourceChecksum,
			WithInstallEnabled(true),
		); err != nil {
			t.Fatalf("InstallLocalManaged() error = %v", err)
		}
		if !registry.installedEnabled {
			t.Fatal("registry installed enabled = false, want explicit enabled state")
		}
	})
}

func TestInstallLocalManagedNormalizesProvidedChecksum(t *testing.T) {
	t.Parallel()

	sourceDir := filepath.Join(t.TempDir(), "source")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(source) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(sourceDir, "extension.toml"),
		[]byte("name = \"checksum-ext\"\nversion = \"1.0.0\"\nmin_compozy_version = \"0.1.0\"\n"),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(extension.toml) error = %v", err)
	}

	sourceChecksum, err := ComputeDirectoryChecksum(sourceDir)
	if err != nil {
		t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
	}

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	registry := &recordingManagedInstallRegistry{}
	manifest := &Manifest{Name: "checksum-ext"}

	if err := InstallLocalManaged(
		homePaths,
		registry,
		manifest,
		sourceDir,
		"  "+strings.ToUpper(sourceChecksum)+"  ",
	); err != nil {
		t.Fatalf("InstallLocalManaged(normalized checksum) error = %v", err)
	}
}

func TestInstallLocalManagedRejectsExistingOrFailedInstall(t *testing.T) {
	t.Parallel()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}

	existingSourceDir := filepath.Join(t.TempDir(), "existing-source")
	if err := os.MkdirAll(existingSourceDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(existing source) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(existingSourceDir, "extension.toml"),
		[]byte("name = \"existing-ext\"\nversion = \"1.0.0\"\nmin_compozy_version = \"0.1.0\"\n"),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(existing extension.toml) error = %v", err)
	}

	err = InstallLocalManaged(homePaths, managedInstallRegistryStub{
		getFn: func(string) (*ExtensionInfo, error) {
			return &ExtensionInfo{Name: "existing-ext"}, nil
		},
	}, &Manifest{Name: "existing-ext"}, existingSourceDir, "checksum-ignored")
	if err == nil {
		t.Fatal("InstallLocalManaged(existing) error = nil, want non-nil")
	}

	failingSourceDir := filepath.Join(t.TempDir(), "failing-source")
	if err := os.MkdirAll(failingSourceDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(failing source) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(failingSourceDir, "extension.toml"),
		[]byte("name = \"failing-ext\"\nversion = \"1.0.0\"\nmin_compozy_version = \"0.1.0\"\n"),
		0o644,
	); err != nil {
		t.Fatalf("os.WriteFile(failing extension.toml) error = %v", err)
	}
	sourceChecksum, err := ComputeDirectoryChecksum(failingSourceDir)
	if err != nil {
		t.Fatalf("ComputeDirectoryChecksum(failing source) error = %v", err)
	}

	installErr := errors.New("install failed")
	err = InstallLocalManaged(homePaths, managedInstallRegistryStub{
		getFn: func(string) (*ExtensionInfo, error) {
			return nil, ErrExtensionNotFound
		},
		installFn: func(*Manifest, string, string, ...InstallOption) error {
			return installErr
		},
	}, &Manifest{Name: "failing-ext"}, failingSourceDir, sourceChecksum)
	if !errors.Is(err, installErr) {
		t.Fatalf("InstallLocalManaged(failing) error = %v, want %v", err, installErr)
	}
	if !strings.Contains(err.Error(), `extension: persist managed extension "failing-ext"`) {
		t.Fatalf("InstallLocalManaged(failing) error = %v, want wrapped registry install failure", err)
	}
	if _, statErr := os.Stat(ManagedInstallPath(homePaths, "failing-ext")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("failed install path stat error = %v, want not exists", statErr)
	}
}

func TestInstallLocalManagedReplace(t *testing.T) {
	t.Parallel()

	t.Run("Should replace the installed version and update the recorded checksum", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := &replaceManagedInstallRegistry{}
		name := "replace-ext"

		firstChecksum := installReplaceFixture(t, homePaths, registry, name, "1.0.0")
		secondChecksum := installReplaceFixture(t, homePaths, registry, name, "2.0.0",
			WithInstallReplaceExisting())

		if !registry.installedReplace {
			t.Fatal("registry replace flag = false, want replace install")
		}
		finalDir := ManagedInstallPath(homePaths, name)
		installedChecksum, err := ComputeDirectoryChecksum(finalDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(final) error = %v", err)
		}
		if installedChecksum != secondChecksum || installedChecksum == firstChecksum {
			t.Fatalf("installed checksum = %q, want replaced checksum %q (previous %q)",
				installedChecksum, secondChecksum, firstChecksum)
		}
		if registry.installedChecksum != installedChecksum {
			t.Fatalf("recorded checksum = %q, want %q", registry.installedChecksum, installedChecksum)
		}
		manifest, err := LoadManifest(finalDir)
		if err != nil {
			t.Fatalf("LoadManifest(replaced) error = %v", err)
		}
		if manifest.Version != "2.0.0" {
			t.Fatalf("replaced manifest version = %q, want 2.0.0", manifest.Version)
		}
		assertNoManagedInstallBackups(t, homePaths, name)
	})

	t.Run("Should keep the previous version installed when the registry persist fails", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := &replaceManagedInstallRegistry{}
		name := "replace-fail-ext"
		firstChecksum := installReplaceFixture(t, homePaths, registry, name, "1.0.0")
		previous := *registry.info

		registry.installErr = errors.New("persist failed")
		secondDir := writeReplaceFixture(t, name, "2.0.0")
		secondChecksum, err := ComputeDirectoryChecksum(secondDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(second) error = %v", err)
		}
		err = InstallLocalManaged(
			homePaths,
			registry,
			&Manifest{Name: name, Version: "2.0.0"},
			secondDir,
			secondChecksum,
			WithInstallReplaceExisting(),
		)
		if err == nil || !strings.Contains(err.Error(), "persist failed") {
			t.Fatalf("InstallLocalManaged(replace failure) error = %v, want persist failure", err)
		}
		registry.installErr = nil

		finalDir := ManagedInstallPath(homePaths, name)
		installedChecksum, err := ComputeDirectoryChecksum(finalDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(restored) error = %v", err)
		}
		if installedChecksum != firstChecksum {
			t.Fatalf("restored checksum = %q, want previous %q", installedChecksum, firstChecksum)
		}
		manifest, err := LoadManifest(finalDir)
		if err != nil {
			t.Fatalf("LoadManifest(restored) error = %v", err)
		}
		if manifest.Version != "1.0.0" {
			t.Fatalf("restored manifest version = %q, want 1.0.0", manifest.Version)
		}
		if registry.info == nil || registry.info.Checksum != previous.Checksum {
			t.Fatalf("registry record after failure = %#v, want previous %#v", registry.info, previous)
		}
		entries, err := os.ReadDir(finalDir)
		if err != nil {
			t.Fatalf("os.ReadDir(restored) error = %v", err)
		}
		if len(entries) == 0 {
			t.Fatal("restored install directory is empty")
		}
		assertNoManagedInstallBackups(t, homePaths, name)
	})

	t.Run("Should install normally when replace runs with nothing installed", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := &replaceManagedInstallRegistry{}
		checksum := installReplaceFixture(
			t, homePaths, registry, "replace-fresh-ext", "1.0.0",
			WithInstallReplaceExisting(),
		)

		if !registry.installedReplace {
			t.Fatal("registry replace flag = false, want replace install")
		}
		if registry.installedChecksum != checksum {
			t.Fatalf("recorded checksum = %q, want %q", registry.installedChecksum, checksum)
		}
		if _, err := LoadManifest(ManagedInstallPath(homePaths, "replace-fresh-ext")); err != nil {
			t.Fatalf("LoadManifest(fresh replace) error = %v", err)
		}
		assertNoManagedInstallBackups(t, homePaths, "replace-fresh-ext")
	})

	t.Run("Should reject a second install without replace", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := &replaceManagedInstallRegistry{}
		name := "replace-guard-ext"
		installReplaceFixture(t, homePaths, registry, name, "1.0.0")

		secondDir := writeReplaceFixture(t, name, "2.0.0")
		secondChecksum, err := ComputeDirectoryChecksum(secondDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(second) error = %v", err)
		}
		err = InstallLocalManaged(
			homePaths, registry, &Manifest{Name: name, Version: "2.0.0"}, secondDir, secondChecksum,
		)
		if !errors.Is(err, ErrExtensionExists) {
			t.Fatalf("InstallLocalManaged(duplicate) error = %v, want ErrExtensionExists", err)
		}
		manifest, err := LoadManifest(ManagedInstallPath(homePaths, name))
		if err != nil {
			t.Fatalf("LoadManifest(unchanged) error = %v", err)
		}
		if manifest.Version != "1.0.0" {
			t.Fatalf("manifest version after rejected duplicate = %q, want 1.0.0", manifest.Version)
		}
	})
}

// Invariant: a local replacement publishes through the published reinstall transaction,
// so the previous directory stays available until the caller's completion step succeeds
// and a marketplace-owned name is never rewritten as a local bundle.
// Owner: extension managed-install replacement transaction.
// Canonical suite: TestInstallLocalManagedReplaceTransaction.
func TestInstallLocalManagedReplaceTransaction(t *testing.T) {
	t.Parallel()

	newHome := func(t *testing.T) compozyconfig.HomePaths {
		t.Helper()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		return homePaths
	}
	prepareReplacement := func(
		t *testing.T, homePaths compozyconfig.HomePaths, registry *replaceManagedInstallRegistry, name string,
	) (*PreparedLocalManagedInstall, string) {
		t.Helper()
		sourceDir := writeReplaceFixture(t, name, "2.0.0")
		checksum, err := ComputeDirectoryChecksum(sourceDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
		}
		prepared, err := PrepareLocalManagedInstall(
			homePaths,
			registry,
			&Manifest{Name: name, Version: "2.0.0"},
			sourceDir,
			checksum,
			WithInstallReplaceExisting(),
		)
		if err != nil {
			t.Fatalf("PrepareLocalManagedInstall() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := prepared.Close(); closeErr != nil {
				t.Errorf("prepared.Close() error = %v", closeErr)
			}
		})
		return prepared, sourceDir
	}

	t.Run("Should keep the staged backup until the completion step succeeds", func(t *testing.T) {
		t.Parallel()

		homePaths := newHome(t)
		registry := &replaceManagedInstallRegistry{}
		name := "replace-transaction-ext"
		firstChecksum := installReplaceFixture(t, homePaths, registry, name, "1.0.0")
		prepared, _ := prepareReplacement(t, homePaths, registry, name)
		installed, err := registry.Get(name)
		if err != nil {
			t.Fatalf("registry.Get() error = %v", err)
		}

		completeErr := errors.New("completion failed")
		_, err = prepared.Reinstall(
			t.Context(),
			installed,
			nil,
			nil,
			nil,
			nil,
			func(context.Context) error {
				if !hasManagedInstallBackup(t, homePaths, name) {
					t.Error("backup directory was removed before the completion step")
				}
				return completeErr
			},
		)
		if !errors.Is(err, completeErr) {
			t.Fatalf("Reinstall() error = %v, want %v", err, completeErr)
		}

		finalDir := ManagedInstallPath(homePaths, name)
		installedChecksum, err := ComputeDirectoryChecksum(finalDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(restored) error = %v", err)
		}
		if installedChecksum != firstChecksum {
			t.Fatalf("restored checksum = %q, want previous %q", installedChecksum, firstChecksum)
		}
		manifest, err := LoadManifest(finalDir)
		if err != nil {
			t.Fatalf("LoadManifest(restored) error = %v", err)
		}
		if manifest.Version != "1.0.0" {
			t.Fatalf("restored manifest version = %q, want 1.0.0", manifest.Version)
		}
		if registry.info == nil || registry.info.Version != "1.0.0" {
			t.Fatalf("registry record after completion failure = %#v, want version 1.0.0", registry.info)
		}
		assertNoManagedInstallBackups(t, homePaths, name)
	})

	t.Run("Should drop the staged backup after a clean replacement", func(t *testing.T) {
		t.Parallel()

		homePaths := newHome(t)
		registry := &replaceManagedInstallRegistry{}
		name := "replace-transaction-clean-ext"
		installReplaceFixture(t, homePaths, registry, name, "1.0.0")
		prepared, _ := prepareReplacement(t, homePaths, registry, name)
		installed, err := registry.Get(name)
		if err != nil {
			t.Fatalf("registry.Get() error = %v", err)
		}

		completed := false
		if _, err := prepared.Reinstall(
			t.Context(),
			installed,
			nil,
			nil,
			nil,
			nil,
			func(context.Context) error {
				completed = true
				return nil
			},
		); err != nil {
			t.Fatalf("Reinstall() error = %v", err)
		}
		if !completed {
			t.Fatal("completion step did not run")
		}
		manifest, err := LoadManifest(ManagedInstallPath(homePaths, name))
		if err != nil {
			t.Fatalf("LoadManifest(replaced) error = %v", err)
		}
		if manifest.Version != "2.0.0" {
			t.Fatalf("replaced manifest version = %q, want 2.0.0", manifest.Version)
		}
		assertNoManagedInstallBackups(t, homePaths, name)
	})

	t.Run("Should refuse to replace a marketplace-owned name with a local bundle", func(t *testing.T) {
		t.Parallel()

		homePaths := newHome(t)
		name := "replace-marketplace-ext"
		registry := &replaceManagedInstallRegistry{info: &ExtensionInfo{
			Name: name, Version: "1.0.0",
			ManifestPath: filepath.Join(ManagedInstallPath(homePaths, name), manifestTOMLFileName),
			Checksum:     "marketplace-checksum",
			Source:       SourceMarketplace,
			Enabled:      true,
			Provenance: ExtensionProvenance{
				InstalledFrom: ExtensionInstalledFromMarketplace,
				SourceRef:     "acme/tool-ext",
				EntryID:       "entry-tool-ext",
				SourceName:    "curated",
			},
		}}
		sourceDir := writeReplaceFixture(t, name, "2.0.0")
		checksum, err := ComputeDirectoryChecksum(sourceDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
		}

		err = InstallLocalManaged(
			homePaths, registry, &Manifest{Name: name, Version: "2.0.0"}, sourceDir, checksum,
			WithInstallReplaceExisting(),
		)
		if !errors.Is(err, ErrExtensionNameConflict) {
			t.Fatalf("InstallLocalManaged(marketplace replace) error = %v, want ErrExtensionNameConflict", err)
		}
		if registry.info.Source != SourceMarketplace || registry.info.Version != "1.0.0" {
			t.Fatalf("marketplace record rewritten: %#v", registry.info)
		}
		if !strings.EqualFold(registry.info.Provenance.SourceRef, "acme/tool-ext") {
			t.Fatalf("marketplace provenance rewritten: %#v", registry.info.Provenance)
		}
	})

	t.Run("Should refuse to replace a bundled package with a local bundle", func(t *testing.T) {
		t.Parallel()

		homePaths := newHome(t)
		name := "replace-bundled-ext"
		registry := &replaceManagedInstallRegistry{info: &ExtensionInfo{
			Name: name, Version: "1.0.0",
			ManifestPath: filepath.Join(ManagedInstallPath(homePaths, name), manifestTOMLFileName),
			Checksum:     "bundled-checksum",
			Source:       SourceBundled,
			Enabled:      true,
		}}
		sourceDir := writeReplaceFixture(t, name, "2.0.0")
		checksum, err := ComputeDirectoryChecksum(sourceDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
		}

		err = InstallLocalManaged(
			homePaths, registry, &Manifest{Name: name, Version: "2.0.0"}, sourceDir, checksum,
			WithInstallReplaceExisting(),
		)
		if !errors.Is(err, ErrExtensionExists) {
			t.Fatalf("InstallLocalManaged(bundled replace) error = %v, want ErrExtensionExists", err)
		}
	})
}

// Invariant: a prepared local bundle is revalidated against the prepared checksum immediately
// before it is staged, so a source that changed while the caller waited for the package lock
// fails with a checksum mismatch instead of publishing bytes the caller never approved.
// Owner: extension local install preparation.
// Canonical suite: TestInstallLocalManagedRefusesStaleSource.
func TestInstallLocalManagedRefusesStaleSource(t *testing.T) {
	t.Parallel()

	newHome := func(t *testing.T) compozyconfig.HomePaths {
		t.Helper()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		return homePaths
	}

	t.Run("Should refuse a fresh commit from a source changed after preparation", func(t *testing.T) {
		t.Parallel()

		homePaths := newHome(t)
		registry := &replaceManagedInstallRegistry{}
		name := "stale-commit-ext"
		sourceDir := writeReplaceFixture(t, name, "1.0.0")
		checksum, err := ComputeDirectoryChecksum(sourceDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
		}
		prepared, err := PrepareLocalManagedInstall(
			homePaths,
			registry,
			&Manifest{Name: name, Version: "1.0.0"},
			sourceDir,
			checksum,
		)
		if err != nil {
			t.Fatalf("PrepareLocalManagedInstall() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := prepared.Close(); closeErr != nil {
				t.Errorf("prepared.Close() error = %v", closeErr)
			}
		})
		writeFile(t, filepath.Join(sourceDir, "bundle.txt"), "changed after preparation\n")

		if err := prepared.Commit(); !errors.Is(err, ErrExtensionChecksumMismatch) {
			t.Fatalf("Commit() error = %v, want %v", err, ErrExtensionChecksumMismatch)
		}
		if _, err := os.Stat(ManagedInstallPath(homePaths, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("managed install path after refused commit error = %v, want not exist", err)
		}
		if registry.info != nil {
			t.Fatalf("registry record after refused commit = %#v, want none", registry.info)
		}
	})

	t.Run("Should refuse a replacement from a source changed after preparation", func(t *testing.T) {
		t.Parallel()

		homePaths := newHome(t)
		registry := &replaceManagedInstallRegistry{}
		name := "stale-replace-ext"
		firstChecksum := installReplaceFixture(t, homePaths, registry, name, "1.0.0")

		sourceDir := writeReplaceFixture(t, name, "2.0.0")
		checksum, err := ComputeDirectoryChecksum(sourceDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
		}
		prepared, err := PrepareLocalManagedInstall(
			homePaths,
			registry,
			&Manifest{Name: name, Version: "2.0.0"},
			sourceDir,
			checksum,
			WithInstallReplaceExisting(),
		)
		if err != nil {
			t.Fatalf("PrepareLocalManagedInstall() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := prepared.Close(); closeErr != nil {
				t.Errorf("prepared.Close() error = %v", closeErr)
			}
		})
		installed, err := registry.Get(name)
		if err != nil {
			t.Fatalf("registry.Get() error = %v", err)
		}
		writeFile(t, filepath.Join(sourceDir, "bundle.txt"), "changed after preparation\n")

		if _, err := prepared.Reinstall(t.Context(), installed, nil, nil, nil, nil, nil); !errors.Is(
			err,
			ErrExtensionChecksumMismatch,
		) {
			t.Fatalf("Reinstall() error = %v, want %v", err, ErrExtensionChecksumMismatch)
		}

		finalDir := ManagedInstallPath(homePaths, name)
		installedChecksum, err := ComputeDirectoryChecksum(finalDir)
		if err != nil {
			t.Fatalf("ComputeDirectoryChecksum(installed) error = %v", err)
		}
		if installedChecksum != firstChecksum {
			t.Fatalf("installed checksum after refused replacement = %q, want previous %q",
				installedChecksum, firstChecksum)
		}
		manifest, err := LoadManifest(finalDir)
		if err != nil {
			t.Fatalf("LoadManifest(installed) error = %v", err)
		}
		if manifest.Version != "1.0.0" {
			t.Fatalf("installed manifest version after refused replacement = %q, want 1.0.0",
				manifest.Version)
		}
		if registry.info == nil || registry.info.Version != "1.0.0" ||
			registry.info.Checksum != firstChecksum {
			t.Fatalf("registry record after refused replacement = %#v, want version 1.0.0", registry.info)
		}
		assertNoManagedInstallBackups(t, homePaths, name)
	})
}

func hasManagedInstallBackup(t *testing.T, homePaths compozyconfig.HomePaths, name string) bool {
	t.Helper()

	entries, err := os.ReadDir(ManagedInstallRoot(homePaths))
	if err != nil {
		t.Fatalf("os.ReadDir(managed root) error = %v", err)
	}
	found := false
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), name+managedInstallBackupMarker) {
			found = true
		}
	}
	return found
}

func installReplaceFixture(
	t *testing.T,
	homePaths compozyconfig.HomePaths,
	registry *replaceManagedInstallRegistry,
	name string,
	version string,
	opts ...InstallOption,
) string {
	t.Helper()

	sourceDir := writeReplaceFixture(t, name, version)
	checksum, err := ComputeDirectoryChecksum(sourceDir)
	if err != nil {
		t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
	}
	if err := InstallLocalManaged(
		homePaths, registry, &Manifest{Name: name, Version: version}, sourceDir, checksum, opts...,
	); err != nil {
		t.Fatalf("InstallLocalManaged(%s) error = %v", version, err)
	}
	return checksum
}

func writeReplaceFixture(t *testing.T, name string, version string) string {
	t.Helper()

	sourceDir := filepath.Join(t.TempDir(), "source-"+version)
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(source) error = %v", err)
	}
	writeFile(
		t,
		filepath.Join(sourceDir, manifestTOMLFileName),
		fmt.Sprintf(
			"[extension]\nname = %q\nversion = %q\nmin_compozy_version = \"0.5.0\"\n",
			name,
			version,
		),
	)
	return sourceDir
}

func assertNoManagedInstallBackups(t *testing.T, homePaths compozyconfig.HomePaths, name string) {
	t.Helper()

	entries, err := os.ReadDir(ManagedInstallRoot(homePaths))
	if err != nil {
		t.Fatalf("os.ReadDir(managed root) error = %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), name+managedInstallBackupMarker) {
			t.Fatalf("leftover managed install backup %q", entry.Name())
		}
	}
}

type replaceManagedInstallRegistry struct {
	info              *ExtensionInfo
	installedChecksum string
	installedReplace  bool
	installErr        error
}

func (r *replaceManagedInstallRegistry) Get(string) (*ExtensionInfo, error) {
	if r.info == nil {
		return nil, ErrExtensionNotFound
	}
	return r.info, nil
}

func (r *replaceManagedInstallRegistry) List() ([]ExtensionInfo, error) {
	if r.info == nil {
		return nil, nil
	}
	return []ExtensionInfo{*r.info}, nil
}

func (r *replaceManagedInstallRegistry) Disable(string) error { return nil }

func (r *replaceManagedInstallRegistry) Uninstall(string) error { return nil }

func (r *replaceManagedInstallRegistry) Install(
	manifest *Manifest,
	path string,
	checksum string,
	opts ...InstallOption,
) error {
	config := installConfig{}
	applyInstallOptions(&config, opts...)
	if r.installErr != nil {
		return r.installErr
	}
	r.installedChecksum = checksum
	r.installedReplace = config.replaceExisting
	r.info = &ExtensionInfo{
		Name:         manifest.Name,
		Version:      manifest.Version,
		ManifestPath: filepath.Join(path, manifestTOMLFileName),
		Checksum:     checksum,
		Source:       SourceUser,
		Enabled:      true,
	}
	return nil
}

func TestCopyInstallTreeRejectsSymlinkDirectoryCycles(t *testing.T) {
	t.Parallel()

	sourceDir := filepath.Join(t.TempDir(), "source")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(source) error = %v", err)
	}
	if err := os.Symlink(".", filepath.Join(sourceDir, "loop")); err != nil {
		t.Skipf("os.Symlink(directory) unavailable: %v", err)
	}

	targetDir := filepath.Join(t.TempDir(), "target")
	err := copyInstallTree(sourceDir, targetDir)
	if err == nil {
		t.Fatal("copyInstallTree() error = nil, want symlink cycle failure")
	}
	if !strings.Contains(err.Error(), "symlink directory cycle detected") {
		t.Fatalf("copyInstallTree() error = %v, want symlink cycle context", err)
	}
}

func TestCopyInstallTreeRejectsSymlinkTargetsOutsideSourceRoot(t *testing.T) {
	t.Parallel()

	t.Run("ShouldRejectExternalDirectoryTargets", func(t *testing.T) {
		t.Parallel()

		sourceDir := filepath.Join(t.TempDir(), "source")
		if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules"), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(source) error = %v", err)
		}

		externalDir := filepath.Join(t.TempDir(), "external-sdk")
		if err := os.MkdirAll(externalDir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(external) error = %v", err)
		}
		if err := os.Symlink(externalDir, filepath.Join(sourceDir, "node_modules", "sdk")); err != nil {
			t.Skipf("os.Symlink(directory) unavailable: %v", err)
		}

		err := copyInstallTree(sourceDir, filepath.Join(t.TempDir(), "target"))
		if err == nil {
			t.Fatal("copyInstallTree() error = nil, want symlink escape failure")
		}
		if !strings.Contains(err.Error(), "escapes source root") {
			t.Fatalf("copyInstallTree() error = %v, want escape context", err)
		}
	})

	t.Run("ShouldRejectExternalFileTargets", func(t *testing.T) {
		t.Parallel()

		sourceDir := filepath.Join(t.TempDir(), "source")
		if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules"), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(source) error = %v", err)
		}

		externalFile := filepath.Join(t.TempDir(), "external.js")
		if err := os.WriteFile(externalFile, []byte("export const value = 1;\n"), 0o644); err != nil {
			t.Fatalf("os.WriteFile(external) error = %v", err)
		}
		if err := os.Symlink(externalFile, filepath.Join(sourceDir, "node_modules", "external.js")); err != nil {
			t.Skipf("os.Symlink(file) unavailable: %v", err)
		}

		err := copyInstallTree(sourceDir, filepath.Join(t.TempDir(), "target"))
		if err == nil {
			t.Fatal("copyInstallTree() error = nil, want symlink escape failure")
		}
		if !strings.Contains(err.Error(), "escapes source root") {
			t.Fatalf("copyInstallTree() error = %v, want escape context", err)
		}
	})
}

func TestInstallLocalManagedWrapsPhaseErrors(t *testing.T) {
	t.Parallel()

	t.Run("ShouldWrapSourceChecksumFailures", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}

		err = InstallLocalManaged(
			homePaths,
			&recordingManagedInstallRegistry{},
			&Manifest{Name: "missing-ext"},
			filepath.Join(t.TempDir(), "missing"),
			"checksum",
		)
		if err == nil || !strings.Contains(err.Error(), "extension: compute source checksum") {
			t.Fatalf("InstallLocalManaged() error = %v, want wrapped source checksum failure", err)
		}
	})
}

type recordingManagedInstallRegistry struct {
	installedChecksum string
	installedEnabled  bool
	installErr        error
}

func (*recordingManagedInstallRegistry) Get(string) (*ExtensionInfo, error) {
	return nil, ErrExtensionNotFound
}

func (*recordingManagedInstallRegistry) List() ([]ExtensionInfo, error) { return nil, nil }

func (*recordingManagedInstallRegistry) Disable(string) error { return nil }

func (*recordingManagedInstallRegistry) Uninstall(string) error { return nil }

func (r *recordingManagedInstallRegistry) Install(
	_ *Manifest,
	_ string,
	checksum string,
	opts ...InstallOption,
) error {
	r.installedChecksum = checksum
	config := installConfig{enabled: true}
	applyInstallOptions(&config, opts...)
	r.installedEnabled = config.enabled
	if r.installErr != nil {
		return r.installErr
	}
	return nil
}

// Invariant: bundled enrollment never enrolls a tombstoned built-in. A tombstoned name gets no row,
// no staged or installed files, and keeps its tombstone; a non-bundled row under the same name is
// left as it is. A non-tombstoned built-in still enrolls as bundled and enabled.
// Owner: extension bundled enrollment gate (InstallBundledExtension).
// Canonical suite: managed install tests.
func TestInstallBundledExtensionSkipsTombstonedName(t *testing.T) {
	withDaemonVersion(t, "0.6.0")

	const name = "spec-cycle"
	bundledFS := fstest.MapFS{
		manifestTOMLFileName: {Data: []byte(registryManifestTOML(name, registryManifestOptions{}))},
	}
	newHome := func(t *testing.T) compozyconfig.HomePaths {
		t.Helper()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		return homePaths
	}

	t.Run("Should skip a tombstoned built-in without a row, files, or a cleared tombstone", func(t *testing.T) {
		env := newRegistryTestEnv(t)
		homePaths := newHome(t)
		ctx := testutil.Context(t)
		if _, err := env.registry.Tombstone(ctx, name, "operator"); err != nil {
			t.Fatalf("Tombstone() error = %v", err)
		}

		if err := InstallBundledExtension(
			homePaths,
			env.registry,
			BundledInstallSpec{Name: name, FS: bundledFS},
		); err != nil {
			t.Fatalf("InstallBundledExtension(tombstoned) error = %v, want nil", err)
		}
		if _, err := env.registry.Get(name); !errors.Is(err, ErrExtensionNotFound) {
			t.Fatalf("Get(tombstoned) error = %v, want ErrExtensionNotFound", err)
		}
		if _, err := os.Stat(ManagedInstallPath(homePaths, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("managed install dir stat error = %v, want not exist", err)
		}
		entries, err := os.ReadDir(ManagedInstallRoot(homePaths))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("ReadDir(managed install root) error = %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("managed install root entries = %d, want none (no staging residue)", len(entries))
		}
		tombstoned, err := env.registry.Tombstoned(ctx, name)
		if err != nil || !tombstoned {
			t.Fatalf("Tombstoned() = %v, %v; want true, nil: the gate must not clear the tombstone", tombstoned, err)
		}
	})

	// Positive controls: a gate that blocked every built-in would fail these.
	for _, control := range []struct {
		title      string
		tombstones []string
	}{
		{title: "Should enroll a built-in when no tombstone exists"},
		{title: "Should enroll a built-in when only another built-in is tombstoned", tombstones: []string{"open-design"}},
	} {
		t.Run(control.title, func(t *testing.T) {
			env := newRegistryTestEnv(t)
			homePaths := newHome(t)
			ctx := testutil.Context(t)
			for _, tombstoned := range control.tombstones {
				if _, err := env.registry.Tombstone(ctx, tombstoned, "operator"); err != nil {
					t.Fatalf("Tombstone(%q) error = %v", tombstoned, err)
				}
			}

			if err := InstallBundledExtension(
				homePaths,
				env.registry,
				BundledInstallSpec{Name: name, FS: bundledFS},
			); err != nil {
				t.Fatalf("InstallBundledExtension() error = %v, want nil", err)
			}
			info, err := env.registry.Get(name)
			if err != nil {
				t.Fatalf("Get() error = %v", err)
			}
			if info.Source != SourceBundled || !info.Enabled {
				t.Fatalf("Get() source = %q enabled = %v, want bundled and enabled", info.Source, info.Enabled)
			}
			if _, err := os.Stat(ManagedInstallPath(homePaths, name)); err != nil {
				t.Fatalf("managed install dir stat error = %v, want present", err)
			}
		})
	}

	t.Run("Should leave a non-bundled row under a tombstoned name untouched", func(t *testing.T) {
		env := newRegistryTestEnv(t)
		homePaths := newHome(t)
		ctx := testutil.Context(t)
		if _, err := env.registry.Tombstone(ctx, name, "operator"); err != nil {
			t.Fatalf("Tombstone() error = %v", err)
		}
		operatorDir, operatorManifest, operatorChecksum := createRegistryTestExtension(
			t,
			name,
			registryManifestOptions{},
		)
		if err := env.registry.Install(operatorManifest, operatorDir, operatorChecksum); err != nil {
			t.Fatalf("Install(operator row) error = %v", err)
		}

		if err := InstallBundledExtension(
			homePaths,
			env.registry,
			BundledInstallSpec{Name: name, FS: bundledFS},
		); err != nil {
			t.Fatalf("InstallBundledExtension(over operator row) error = %v, want nil", err)
		}
		info, err := env.registry.Get(name)
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if info.Source == SourceBundled || info.Checksum != operatorChecksum {
			t.Fatalf("Get() source = %q checksum = %q, want the operator row unchanged", info.Source, info.Checksum)
		}
	})
}
