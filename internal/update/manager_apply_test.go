package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	goselfupdate "github.com/creativeprojects/go-selfupdate/update"
)

func TestRuntimeInstallPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		base     string
		original string
	}{
		{"Should recover the Unix install path", siblingBackupPath("compozy", time.Unix(1, 0)), "compozy"},
		{"Should recover the Windows executable name", siblingBackupPath("compozy.exe", time.Unix(1, 0)), "compozy.exe"},
		{"Should leave a visible filename intact", "compozy.compozy-backup-123", "compozy.compozy-backup-123"},
		{"Should leave a non-timestamp filename intact", ".compozy.compozy-backup-label", ".compozy.compozy-backup-label"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, tc.base)
			if got, want := RuntimeInstallPath(path), filepath.Join(dir, tc.original); got != want {
				t.Fatalf("RuntimeInstallPath(%q) = %q, want %q", path, got, want)
			}
		})
	}
}

func TestManagerFinalize(t *testing.T) {
	t.Parallel()
	t.Run("Should remove the copies that earlier failed updates of this binary kept", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		target := filepath.Join(dir, compozyBinaryName)
		own := siblingBackupPath(target, time.Unix(200, 0))
		older := siblingBackupPath(target, time.Unix(100, 0))
		kept := []string{
			target,
			siblingBackupPath(target, time.Unix(300, 0)),
			siblingBackupPath(filepath.Join(dir, "other"), time.Unix(100, 0)),
		}
		for _, path := range append([]string{own, older}, kept...) {
			if err := os.WriteFile(path, []byte("runtime"), 0o700); err != nil {
				t.Fatalf("WriteFile(%q) error = %v", path, err)
			}
		}
		if err := (&Manager{}).Finalize(AppliedBinary{TargetPath: target, BackupPath: own}); err != nil {
			t.Fatalf("Finalize() error = %v", err)
		}
		for _, path := range []string{own, older} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("stat %q error = %v, want a removed copy", path, err)
			}
		}
		for _, path := range kept {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("stat %q error = %v, want an unrelated file kept", path, err)
			}
		}
	})
}

func TestManagerApplyRelease(t *testing.T) {
	t.Run("Should rewrite desktop provenance to the replacement binary identity", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		binaryPath := filepath.Join(homePaths.BinDir, compozyBinaryName)
		if err := os.MkdirAll(homePaths.BinDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(bin) error = %v", err)
		}
		if err := os.WriteFile(binaryPath, []byte("replacement-runtime"), 0o700); err != nil {
			t.Fatalf("WriteFile(binary) error = %v", err)
		}
		metadata := DesktopProvenanceMetadata{
			AppVersion: "1.0.0-beta.1", Channel: "beta", RuntimeVersion: "1.0.0-beta.1",
		}
		if err := rewriteDesktopProvenance(homePaths, binaryPath, metadata); err != nil {
			t.Fatalf("rewriteDesktopProvenance() error = %v", err)
		}
		if !isDesktopAppInstall(homePaths.HomeDir, binaryPath, runtimeOSLinux) {
			t.Fatal("isDesktopAppInstall() = false after provenance rewrite")
		}
		marker, err := readDesktopProvenance(homePaths.DesktopProvenanceFile)
		if err != nil {
			t.Fatalf("readDesktopProvenance() error = %v", err)
		}
		if marker.AppVersion != metadata.AppVersion || marker.Channel != metadata.Channel ||
			marker.RuntimeVersion != metadata.RuntimeVersion {
			t.Fatalf("desktop provenance = %#v, want metadata %#v", marker, metadata)
		}
	})

	t.Run("Should advance desktop runtime provenance after a verified self-update", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		executablePath := filepath.Join(homePaths.BinDir, compozyBinaryName)
		if err := os.MkdirAll(homePaths.BinDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(bin) error = %v", err)
		}
		if err := os.WriteFile(executablePath, []byte("current-runtime"), 0o700); err != nil {
			t.Fatalf("WriteFile(runtime) error = %v", err)
		}
		metadata := DesktopProvenanceMetadata{
			AppVersion: "1.0.0-beta.1", Channel: "beta", RuntimeVersion: "v1.0.0",
		}
		if err := rewriteDesktopProvenance(homePaths, executablePath, metadata); err != nil {
			t.Fatalf("rewriteDesktopProvenance() error = %v", err)
		}
		manager, err := NewManager(&Config{
			HomePaths:       homePaths,
			CurrentVersion:  "v1.0.0",
			ExecutablePath:  func() (string, error) { return executablePath, nil },
			ResolveSymlinks: func(path string) (string, error) { return path, nil },
			RuntimeOS:       runtimeOSLinux,
			RuntimeArch:     runtimeArchAMD64,
			BundleVerifier:  &stubBundleVerifier{},
		})
		if err != nil {
			t.Fatalf("NewManager() error = %v", err)
		}
		archiveBody := createTarGzBinary(t, "compozy", []byte("replacement-runtime"), 0o755)
		release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
			archiveBody: archiveBody,
			bundleBody:  []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle+json;version=0.3"}`),
		})
		defer server.Close()
		manager.httpClient = server.Client()

		applied, err := manager.ApplyRelease(t.Context(), release)
		if err != nil {
			t.Fatalf("ApplyRelease() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Finalize(applied); err != nil {
				t.Errorf("Finalize() error = %v", err)
			}
		})
		marker, err := readDesktopProvenance(homePaths.DesktopProvenanceFile)
		if err != nil {
			t.Fatalf("readDesktopProvenance() error = %v", err)
		}
		if marker.AppVersion != metadata.AppVersion || marker.Channel != metadata.Channel ||
			marker.RuntimeVersion != "v1.1.0" {
			t.Fatalf("updated desktop provenance = %#v, want app/channel preserved and runtime v1.1.0", marker)
		}
		if applied.PreviousVersion != "v1.0.0" || !isDesktopAppInstall(
			homePaths.HomeDir,
			executablePath,
			runtimeOSLinux,
		) {
			t.Fatalf("applied desktop runtime = %#v, want prior version and matching provenance", applied)
		}
	})

	t.Run("Should apply a verified archive and preserve rollback metadata", func(t *testing.T) {
		t.Parallel()

		verifier := &stubBundleVerifier{}
		applier := &recordingBinaryApplier{}
		manager, executablePath := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			BundleVerifier: verifier,
			BinaryApplier:  applier,
		})

		archiveBody := createTarGzBinary(t, "compozy", []byte("#!/bin/sh\necho updated\n"), 0o755)
		release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
			archiveBody: archiveBody,
			bundleBody:  []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle+json;version=0.3"}`),
		})
		defer server.Close()
		manager.httpClient = server.Client()

		applied, err := manager.ApplyRelease(t.Context(), release)
		if err != nil {
			t.Fatalf("ApplyRelease() error = %v", err)
		}
		if verifier.calls != 1 {
			t.Fatalf("VerifyChecksums() calls = %d, want 1", verifier.calls)
		}
		if applier.applyCalls != 1 {
			t.Fatalf("ApplyBinary() calls = %d, want 1", applier.applyCalls)
		}
		if applied.TargetPath != executablePath || applied.Version != "v1.1.0" {
			t.Fatalf("applied = %#v, want executable %q and version v1.1.0", applied, executablePath)
		}
		if !strings.Contains(applied.BackupPath, ".compozy.compozy-backup-") {
			t.Fatalf("applied.BackupPath = %q, want sibling backup naming", applied.BackupPath)
		}
		if applier.targetPath != executablePath || applier.mode != 0o755 {
			t.Fatalf("binary apply = %#v, want target %q mode 0755", applier, executablePath)
		}
		if got := string(applier.sourceBytes); !strings.Contains(got, "updated") {
			t.Fatalf("applier.sourceBytes = %q, want extracted updated binary", got)
		}
	})

	t.Run("Should preserve executable mode when archive mode is not executable", func(t *testing.T) {
		t.Parallel()
		// Invariant: preserve the installed file's executable permissions on its actual filesystem.
		// Owner: Manager.ApplyRelease; canonical suite: TestManagerApplyRelease.

		verifier := &stubBundleVerifier{}
		applier := &recordingBinaryApplier{}
		manager, executablePath := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			BundleVerifier: verifier,
			BinaryApplier:  applier,
		})

		archiveBody := createTarGzBinary(t, "compozy", []byte("#!/bin/sh\necho updated\n"), 0o644)
		release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
			archiveBody: archiveBody,
			bundleBody:  []byte("{\"mediaType\":\"application/vnd.dev.sigstore.bundle+json;version=0.3\"}"),
		})
		defer server.Close()
		manager.httpClient = server.Client()

		installed, err := os.Stat(executablePath)
		if err != nil {
			t.Fatal(err)
		}
		_, err = manager.ApplyRelease(t.Context(), release)
		if err != nil {
			t.Fatalf("ApplyRelease() error = %v", err)
		}
		wantMode := expectedExecutableMode(installed.Mode().Perm())
		if applier.targetPath != executablePath || applier.mode != wantMode {
			t.Fatalf("binary apply = %#v, want target %q mode %04o", applier, executablePath, wantMode)
		}
	})

	t.Run("Should preserve the installed clients' publication limits for a Windows executable", func(t *testing.T) {
		t.Parallel()
		publication, client := PublicationArtifactPolicy(), DefaultArtifactPolicy()
		if publication.MaxArchiveBytes != 128<<20 || publication.MaxBinaryBytes != 256<<20 ||
			publication.MaxArchiveBytes >= client.MaxArchiveBytes || publication.MaxBinaryBytes >= client.MaxBinaryBytes {
			t.Fatalf("publication limits = %+v, client limits = %+v", publication, client)
		}
		program := []byte("windows program")
		body := createTarGzBinary(t, "compozy.exe", program, 0o755)
		path := filepath.Join(t.TempDir(), "compozy_windows_x86_64.tar.gz")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		archive, binary, err := ValidateReleaseArchive(path, "compozy.exe", publication)
		if err != nil || archive != int64(len(body)) || binary != int64(len(program)) {
			t.Fatalf("sizes = %d and %d, err = %v", archive, binary, err)
		}
		if _, _, err := ValidateReleaseArchive(path, "compozy", publication); err == nil {
			t.Fatal("accepted the wrong program")
		}
	})

	t.Run("Should reject a binary outside the configured artifact policy before applying it", func(t *testing.T) {
		t.Parallel()

		verifier := &stubBundleVerifier{}
		applier := &recordingBinaryApplier{}
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			BundleVerifier: verifier,
			BinaryApplier:  applier,
			ArtifactPolicy: ArtifactPolicy{
				MaxArchiveBytes: 1 << 20,
				MaxBinaryBytes:  8,
			},
		})

		archiveBody := createTarGzBinary(t, "compozy", []byte("123456789"), 0o755)
		release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
			archiveBody: archiveBody,
			bundleBody:  []byte(`{}`),
		})
		defer server.Close()
		manager.httpClient = server.Client()

		_, err := manager.ApplyRelease(t.Context(), release)
		sizeErr, sizeErrOK := errors.AsType[*ArtifactSizeError](err)
		if !sizeErrOK {
			t.Fatalf("ApplyRelease() error = %v, want ArtifactSizeError", err)
		}
		if sizeErr.Kind != ArtifactKindBinary || sizeErr.Size != 9 || sizeErr.Limit != 8 {
			t.Fatalf("ArtifactSizeError = %#v, want binary size 9 limit 8", sizeErr)
		}
		if verifier.calls != 1 {
			t.Fatalf("VerifyChecksums() calls = %d, want 1 before archive inspection", verifier.calls)
		}
		if applier.applyCalls != 0 {
			t.Fatalf("ApplyBinary() calls = %d, want 0 after artifact policy failure", applier.applyCalls)
		}
	})

	t.Run("Should reject oversized archive download before verification", func(t *testing.T) {
		t.Parallel()

		verifier := &stubBundleVerifier{}
		applier := &recordingBinaryApplier{}
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			BundleVerifier: verifier,
			BinaryApplier:  applier,
		})

		release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
			archiveBody:          []byte("unused"),
			archiveContentLength: fmt.Sprintf("%d", DefaultArtifactPolicy().MaxArchiveBytes+1),
			bundleBody:           []byte("{}"),
		})
		defer server.Close()
		manager.httpClient = server.Client()

		_, err := manager.ApplyRelease(t.Context(), release)
		sizeErr, sizeErrOK := errors.AsType[*ArtifactSizeError](err)
		if !sizeErrOK {
			t.Fatalf("ApplyRelease() error = %v, want ArtifactSizeError", err)
		}
		if sizeErr.Kind != ArtifactKindArchive || sizeErr.Limit != DefaultArtifactPolicy().MaxArchiveBytes {
			t.Fatalf("ArtifactSizeError = %#v, want archive policy failure", sizeErr)
		}
		if verifier.calls != 0 {
			t.Fatalf("VerifyChecksums() calls = %d, want 0 after oversized archive", verifier.calls)
		}
		if applier.applyCalls != 0 {
			t.Fatalf("ApplyBinary() calls = %d, want 0 after oversized archive", applier.applyCalls)
		}
	})

	t.Run("Should reject releases that do not publish the checksum bundle", func(t *testing.T) {
		t.Parallel()

		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:   runtimeOSLinux,
			RuntimeArch: runtimeArchAMD64,
		})

		archiveName, err := ArchiveAssetName(manager.runtimeOS, manager.runtimeArch)
		if err != nil {
			t.Fatalf("ArchiveAssetName() error = %v", err)
		}
		release := &Release{
			Version: "v1.1.0",
			Assets: []ReleaseAsset{
				{Name: archiveName, DownloadURL: "https://example.invalid/archive"},
				{Name: checksumsAssetName, DownloadURL: "https://example.invalid/checksums.txt"},
			},
		}

		_, err = manager.ApplyRelease(t.Context(), release)
		if err == nil {
			t.Fatal("ApplyRelease() error = nil, want missing bundle asset error")
		}
		if !strings.Contains(err.Error(), checksumsBundleAssetName) {
			t.Fatalf("ApplyRelease() error = %v, want missing bundle asset", err)
		}
	})

	t.Run("Should stop before swapping binaries when provenance verification fails", func(t *testing.T) {
		t.Parallel()

		verifier := &stubBundleVerifier{err: errors.New("invalid bundle")}
		applier := &recordingBinaryApplier{}
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			BundleVerifier: verifier,
			BinaryApplier:  applier,
		})

		archiveBody := createTarGzBinary(t, "compozy", []byte("#!/bin/sh\necho updated\n"), 0o755)
		release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
			archiveBody: archiveBody,
			bundleBody:  []byte(`{"invalid":true}`),
		})
		defer server.Close()
		manager.httpClient = server.Client()

		_, err := manager.ApplyRelease(t.Context(), release)
		if err == nil {
			t.Fatal("ApplyRelease() error = nil, want provenance failure")
		}
		if !strings.Contains(err.Error(), "invalid bundle") {
			t.Fatalf("ApplyRelease() error = %v, want verifier failure", err)
		}
		if applier.applyCalls != 0 {
			t.Fatalf("ApplyBinary() calls = %d, want 0 after verifier failure", applier.applyCalls)
		}
	})

	t.Run("Should reject archives whose checksum does not match the signed catalog", func(t *testing.T) {
		t.Parallel()

		verifier := &stubBundleVerifier{}
		applier := &recordingBinaryApplier{}
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			BundleVerifier: verifier,
			BinaryApplier:  applier,
		})

		archiveBody := createTarGzBinary(t, "compozy", []byte("#!/bin/sh\necho updated\n"), 0o755)
		archiveName, err := ArchiveAssetName(manager.runtimeOS, manager.runtimeArch)
		if err != nil {
			t.Fatalf("ArchiveAssetName() error = %v", err)
		}
		release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
			archiveBody:   archiveBody,
			checksumsBody: fmt.Appendf(nil, "%s  %s\n", sha256Hex([]byte("different")), archiveName),
			bundleBody:    []byte(`{}`),
		})
		defer server.Close()
		manager.httpClient = server.Client()

		_, err = manager.ApplyRelease(t.Context(), release)
		if err == nil {
			t.Fatal("ApplyRelease() error = nil, want checksum mismatch")
		}
		if !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("ApplyRelease() error = %v, want checksum mismatch", err)
		}
		if applier.applyCalls != 0 {
			t.Fatalf("ApplyBinary() calls = %d, want 0 after checksum mismatch", applier.applyCalls)
		}
	})

	t.Run("Should reject corrupt archives after checksum verification succeeds", func(t *testing.T) {
		t.Parallel()

		verifier := &stubBundleVerifier{}
		applier := &recordingBinaryApplier{}
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			BundleVerifier: verifier,
			BinaryApplier:  applier,
		})

		archiveBody := []byte("not-a-gzip-archive")
		release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
			archiveBody: archiveBody,
			bundleBody:  []byte(`{}`),
		})
		defer server.Close()
		manager.httpClient = server.Client()

		_, err := manager.ApplyRelease(t.Context(), release)
		if err == nil {
			t.Fatal("ApplyRelease() error = nil, want corrupt archive failure")
		}
		if !strings.Contains(err.Error(), "open gzip archive") {
			t.Fatalf("ApplyRelease() error = %v, want gzip failure", err)
		}
		if applier.applyCalls != 0 {
			t.Fatalf("ApplyBinary() calls = %d, want 0 after corrupt archive", applier.applyCalls)
		}
	})

	t.Run("Should fail when downloading a release asset returns a server error", func(t *testing.T) {
		t.Parallel()

		verifier := &stubBundleVerifier{}
		applier := &recordingBinaryApplier{}
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			BundleVerifier: verifier,
			BinaryApplier:  applier,
		})

		release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
			archiveBody:   []byte("unused"),
			archiveStatus: http.StatusInternalServerError,
			bundleBody:    []byte(`{}`),
		})
		defer server.Close()
		manager.httpClient = server.Client()

		_, err := manager.ApplyRelease(t.Context(), release)
		if err == nil {
			t.Fatal("ApplyRelease() error = nil, want download failure")
		}
		if !strings.Contains(err.Error(), "500 Internal Server Error") {
			t.Fatalf("ApplyRelease() error = %v, want server failure", err)
		}
		if applier.applyCalls != 0 {
			t.Fatalf("ApplyBinary() calls = %d, want 0 after download failure", applier.applyCalls)
		}
	})
}

func TestManagerDownloadFile(t *testing.T) {
	t.Parallel()

	t.Run("Should bound early server-error response cleanup", func(t *testing.T) {
		t.Parallel()

		closeErr := errors.New("close response")
		body := &updateReadCloserProbe{
			reader:   strings.NewReader(strings.Repeat("x", int(maxUpdateResponseDrainBytes)+1)),
			closeErr: closeErr,
		}
		manager, _ := newManagerWithExecutable(t, &Config{
			HTTPClient: &http.Client{
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusInternalServerError,
						Status:     "500 Internal Server Error",
						Body:       body,
					}, nil
				}),
			},
		})
		targetPath := filepath.Join(t.TempDir(), checksumsAssetName)

		err := manager.downloadFile(
			t.Context(),
			"https://example.invalid/checksums.txt",
			targetPath,
			maxChecksumsBytes,
			nil,
		)
		if err == nil {
			t.Fatal("downloadFile() error = nil, want server and close failures")
		}
		if !strings.Contains(err.Error(), "500 Internal Server Error") {
			t.Fatalf("downloadFile() error = %v, want server failure", err)
		}
		if !errors.Is(err, closeErr) {
			t.Fatalf("downloadFile() error = %v, want close failure", err)
		}
		if !body.closed {
			t.Fatal("response body closed = false, want true")
		}
		if body.read != maxUpdateResponseDrainBytes {
			t.Fatalf("response body bytes drained = %d, want %d", body.read, maxUpdateResponseDrainBytes)
		}
		if _, statErr := os.Stat(targetPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("os.Stat(%q) error = %v, want no download target", targetPath, statErr)
		}
	})

	t.Run("Should reject chunked downloads that exceed the limit", func(t *testing.T) {
		t.Parallel()

		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:   runtimeOSLinux,
			RuntimeArch: runtimeArchAMD64,
		})
		oversizedBody := strings.Repeat("x", int(maxChecksumsBytes)+1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			flusher, ok := w.(http.Flusher)
			if !ok {
				t.Errorf("response writer does not implement http.Flusher")
				return
			}
			w.WriteHeader(http.StatusOK)
			flusher.Flush()
			if _, err := w.Write([]byte(oversizedBody)); err != nil {
				t.Errorf("Write(%q) error = %v", r.URL.Path, err)
			}
		}))
		defer server.Close()
		manager.httpClient = server.Client()
		targetPath := filepath.Join(t.TempDir(), checksumsAssetName)

		err := manager.downloadFile(t.Context(), server.URL, targetPath, maxChecksumsBytes, nil)
		if err == nil {
			t.Fatal("downloadFile() error = nil, want oversized chunked response failure")
		}
		if !strings.Contains(err.Error(), "exceeds limit") {
			t.Fatalf("downloadFile() error = %v, want download limit failure", err)
		}
		if _, statErr := os.Stat(targetPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("os.Stat(%q) error = %v, want partial file removed", targetPath, statErr)
		}
	})
}

func TestManagerSlowArchive(t *testing.T) {
	t.Parallel()

	t.Run("Should finish an archive after the metadata timeout and report each step", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			manager, _ := newManagerWithExecutable(t, &Config{HTTPClient: &http.Client{
				Timeout: defaultHTTPTimeout,
				Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK, Header: make(http.Header), ContentLength: 100,
						Body: io.NopCloser(&pacedReader{request: request, remaining: 100, pause: 2 * time.Second}),
					}, nil
				}),
			}})
			var reported, want []int
			for percent := downloadProgressStep; percent <= 100; percent += downloadProgressStep {
				want = append(want, percent)
			}
			progress := reportArchiveProgress(t.Context(), func(_ context.Context, step ApplyStep) error {
				if step.Phase != PhaseDownloading {
					t.Errorf("progress phase = %q, want %q", step.Phase, PhaseDownloading)
				}
				reported = append(reported, step.Percent)
				return nil
			})
			targetPath := filepath.Join(t.TempDir(), "archive")
			err := manager.downloadFile(
				t.Context(), "https://downloads.example/archive", targetPath, maxChecksumsBytes, progress,
			)
			if err != nil {
				t.Fatalf("downloadFile() error = %v", err)
			}
			content, err := os.ReadFile(targetPath)
			if err != nil || string(content) != strings.Repeat("x", 100) {
				t.Fatalf("downloaded archive = %q, %v, want 100 bytes", content, err)
			}
			if !slices.Equal(reported, want) {
				t.Fatalf("reported percents = %v, want %v", reported, want)
			}
		})
	})
}

func TestWriteDownloadTarget(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve write and close failures while closing the target", func(t *testing.T) {
		t.Parallel()

		writeErr := errors.New("write target")
		closeErr := errors.New("close target")
		target := &updateWriteCloserProbe{writeErr: writeErr, closeErr: closeErr}

		err := writeDownloadTarget(
			"download-target",
			target,
			iotest.OneByteReader(strings.NewReader("content")),
			maxChecksumsBytes,
		)
		if err == nil {
			t.Fatal("writeDownloadTarget() error = nil, want write and close failures")
		}
		if !errors.Is(err, writeErr) {
			t.Fatalf("writeDownloadTarget() error = %v, want write failure", err)
		}
		if !errors.Is(err, closeErr) {
			t.Fatalf("writeDownloadTarget() error = %v, want close failure", err)
		}
		if !target.closed {
			t.Fatal("download target closed = false, want true")
		}
	})
}

func TestSelfBinaryApplierCleanup(t *testing.T) {
	t.Parallel()

	t.Run("Should atomically apply a replacement and retain its backup", func(t *testing.T) {
		t.Parallel()

		directory := t.TempDir()
		sourcePath := filepath.Join(directory, "replacement")
		targetPath := filepath.Join(directory, "compozy")
		backupPath := filepath.Join(directory, "compozy.backup")
		if err := os.WriteFile(sourcePath, []byte("replacement-binary"), 0o755); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", sourcePath, err)
		}
		if err := os.WriteFile(targetPath, []byte("current-binary"), 0o755); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", targetPath, err)
		}

		err := (selfBinaryApplier{}).ApplyBinary(sourcePath, targetPath, backupPath, 0o750)
		if err != nil {
			t.Fatalf("ApplyBinary() error = %v", err)
		}
		updated, err := os.ReadFile(targetPath)
		if err != nil {
			t.Fatalf("ReadFile(%q) error = %v", targetPath, err)
		}
		if string(updated) != "replacement-binary" {
			t.Fatalf("updated target = %q, want replacement binary", updated)
		}
		backup, err := os.ReadFile(backupPath)
		if err != nil {
			t.Fatalf("ReadFile(%q) error = %v", backupPath, err)
		}
		if string(backup) != "current-binary" {
			t.Fatalf("backup binary = %q, want current binary", backup)
		}
	})

	t.Run("Should restore a backup binary", func(t *testing.T) {
		t.Parallel()

		directory := t.TempDir()
		backupPath := filepath.Join(directory, "compozy.backup")
		targetPath := filepath.Join(directory, "compozy")
		if err := os.WriteFile(backupPath, []byte("backup-binary"), 0o755); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", backupPath, err)
		}
		if err := os.WriteFile(targetPath, []byte("broken-binary"), 0o755); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", targetPath, err)
		}

		err := (selfBinaryApplier{}).RestoreBinary(backupPath, targetPath, 0o750)
		if err != nil {
			t.Fatalf("RestoreBinary() error = %v", err)
		}
		restored, err := os.ReadFile(targetPath)
		if err != nil {
			t.Fatalf("ReadFile(%q) error = %v", targetPath, err)
		}
		if string(restored) != "backup-binary" {
			t.Fatalf("restored target = %q, want backup binary", restored)
		}
	})

	t.Run("Should preserve replacement read and close failures", func(t *testing.T) {
		t.Parallel()

		readErr := errors.New("read replacement")
		closeErr := errors.New("close replacement")
		source := &updateReadCloserProbe{
			reader:   iotest.ErrReader(readErr),
			closeErr: closeErr,
		}

		err := applySelfUpdate(
			source,
			"replacement-binary",
			"replacement binary",
			"apply binary",
			"apply binary rollback failed",
			goselfupdate.Options{TargetPath: filepath.Join(t.TempDir(), "compozy")},
		)
		if err == nil {
			t.Fatal("applySelfUpdate() error = nil, want read and close failures")
		}
		if !errors.Is(err, readErr) {
			t.Fatalf("applySelfUpdate() error = %v, want read failure", err)
		}
		if !errors.Is(err, closeErr) {
			t.Fatalf("applySelfUpdate() error = %v, want close failure", err)
		}
		if !source.closed {
			t.Fatal("replacement source closed = false, want true")
		}
	})
}

func TestManagerRestore(t *testing.T) {
	t.Run("Should restore backup executable mode when target mode is broken", func(t *testing.T) {
		t.Parallel()
		// Invariant: restoration uses backup permissions, not the damaged target's permissions.
		// Owner: Manager.Restore; canonical suite: TestManagerRestore.

		applier := &recordingBinaryApplier{}
		manager, executablePath := newManagerWithExecutable(t, &Config{
			RuntimeOS:     runtimeOSLinux,
			RuntimeArch:   runtimeArchAMD64,
			BinaryApplier: applier,
		})
		brokenMode := os.FileMode(0o400)
		if runtime.GOOS == runtimeOSWindows {
			// Windows chmod represents only the read-only attribute, not POSIX execute bits.
			brokenMode = 0o444
		}
		if err := os.Chmod(executablePath, brokenMode); err != nil {
			t.Fatalf("Chmod(%q) error = %v", executablePath, err)
		}
		backupPath := filepath.Join(filepath.Dir(executablePath), ".compozy.backup")
		if err := os.WriteFile(backupPath, []byte("backup-binary"), 0o755); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", backupPath, err)
		}
		backup, err := os.Stat(backupPath)
		if err != nil {
			t.Fatal(err)
		}

		err = manager.Restore(AppliedBinary{TargetPath: executablePath, BackupPath: backupPath})
		if err != nil {
			t.Fatalf("Restore() error = %v", err)
		}
		if applier.restoreCalls != 1 {
			t.Fatalf("RestoreBinary() calls = %d, want 1", applier.restoreCalls)
		}
		wantMode := expectedExecutableMode(backup.Mode().Perm())
		if applier.targetPath != executablePath || applier.backupPath != backupPath || applier.mode != wantMode {
			t.Fatalf(
				"binary restore = %#v, want backup %q target %q mode %04o",
				applier,
				backupPath,
				executablePath,
				wantMode,
			)
		}
	})

	t.Run("Should restore desktop provenance from the journaled install method", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		executablePath := filepath.Join(homePaths.BinDir, compozyBinaryName)
		if err := os.MkdirAll(homePaths.BinDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(bin) error = %v", err)
		}
		if err := os.WriteFile(executablePath, []byte("replacement-binary"), 0o700); err != nil {
			t.Fatalf("WriteFile(replacement) error = %v", err)
		}
		metadata := DesktopProvenanceMetadata{
			AppVersion: "1.1.0-beta.1", Channel: "beta", RuntimeVersion: "1.1.0-beta.1",
		}
		if err := rewriteDesktopProvenance(homePaths, executablePath, metadata); err != nil {
			t.Fatalf("rewriteDesktopProvenance(replacement) error = %v", err)
		}
		backupPath := filepath.Join(homePaths.BinDir, ".compozy.backup")
		if err := os.WriteFile(backupPath, []byte("original-binary"), 0o700); err != nil {
			t.Fatalf("WriteFile(backup) error = %v", err)
		}
		manager, err := NewManager(&Config{
			HomePaths:      homePaths,
			CurrentVersion: "v1.1.0",
			ExecutablePath: func() (string, error) { return executablePath, nil },
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
		})
		if err != nil {
			t.Fatalf("NewManager() error = %v", err)
		}
		if err := manager.Restore(AppliedBinary{
			TargetPath: executablePath, BackupPath: backupPath, PreviousVersion: "1.0.0-beta.1",
			InstallMethod: InstallMethodDesktopApp,
		}); err != nil {
			t.Fatalf("Restore() error = %v", err)
		}
		if !isDesktopAppInstall(homePaths.HomeDir, executablePath, runtimeOSLinux) {
			t.Fatal("isDesktopAppInstall() = false after desktop rollback")
		}
		contents, err := os.ReadFile(executablePath)
		if err != nil {
			t.Fatalf("ReadFile(restored) error = %v", err)
		}
		if string(contents) != "original-binary" {
			t.Fatalf("restored contents = %q, want original-binary", contents)
		}
		marker, err := readDesktopProvenance(homePaths.DesktopProvenanceFile)
		if err != nil {
			t.Fatalf("readDesktopProvenance() error = %v", err)
		}
		if marker.AppVersion != metadata.AppVersion || marker.Channel != metadata.Channel ||
			marker.RuntimeVersion != "1.0.0-beta.1" {
			t.Fatalf("restored desktop provenance = %#v, want app/channel preserved and prior runtime", marker)
		}
	})
}

type assetFixture struct {
	archiveBody          []byte
	compatibilityBody    []byte
	checksumsBody        []byte
	bundleBody           []byte
	archiveStatus        int
	archiveContentLength string
}

func newReleaseFixtureServer(
	t *testing.T,
	manager *Manager,
	fixture assetFixture,
) (*Release, string, *httptest.Server) {
	t.Helper()

	archiveName, err := ArchiveAssetName(manager.runtimeOS, manager.runtimeArch)
	if err != nil {
		t.Fatalf("ArchiveAssetName() error = %v", err)
	}

	checksumsBody := fixture.checksumsBody
	compatibilityBody := fixture.compatibilityBody
	if len(compatibilityBody) == 0 {
		compatibilityBody = []byte(`{"runtime_version":"v1.1.0","min_app_version":"v1.0.0"}`)
	}
	if len(checksumsBody) == 0 {
		checksumsBody = fmt.Appendf(
			nil,
			"%s  %s\n%s  %s\n",
			sha256Hex(fixture.archiveBody),
			archiveName,
			sha256Hex(compatibilityBody),
			compatibilityAssetName,
		)
	} else if !bytes.Contains(checksumsBody, []byte(compatibilityAssetName)) {
		checksumsBody = fmt.Appendf(
			checksumsBody,
			"%s  %s\n",
			sha256Hex(compatibilityBody),
			compatibilityAssetName,
		)
	}

	server := newReleaseAssetServer(t, map[string]assetResponse{
		"/archive": {
			status:        fixture.archiveStatus,
			body:          fixture.archiveBody,
			contentLength: fixture.archiveContentLength,
		},
		"/checksums.txt": {
			body: checksumsBody,
		},
		"/checksums.txt.sigstore.json": {
			body: fixture.bundleBody,
		},
		"/compat.json": {
			body: compatibilityBody,
		},
	})

	release := &Release{
		Version:    "v1.1.0",
		ReleaseURL: "https://github.com/compozy/compozy/releases/tag/v1.1.0",
		Assets: []ReleaseAsset{
			{Name: archiveName, DownloadURL: server.URL + "/archive"},
			{Name: checksumsAssetName, DownloadURL: server.URL + "/checksums.txt"},
			{Name: checksumsBundleAssetName, DownloadURL: server.URL + "/checksums.txt.sigstore.json"},
			{Name: compatibilityAssetName, DownloadURL: server.URL + "/compat.json"},
		},
	}
	return release, archiveName, server
}

// TestDesktopRuntimeNewerThanBundle verifies that only a hash-verified newer desktop runtime is preserved.
func TestDesktopRuntimeNewerThanBundle(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, installed, bundled string
		tamper, want             bool
	}{
		{name: "Should preserve a verified newer installed runtime", installed: "0.3.0-beta.23", bundled: "0.3.0-beta.22", want: true},
		{name: "Should permit upgrade from an older runtime", installed: "0.3.0-beta.22", bundled: "0.3.0-beta.23"},
		{name: "Should reject a modified ownership marker binary", installed: "0.3.0-beta.23", bundled: "0.3.0-beta.22", tamper: true},
		{name: "Should retain development bundle provisioning", installed: "0.3.0-beta.23", bundled: "dev"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			paths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(paths.BinDir, 0o700); err != nil {
				t.Fatal(err)
			}
			binaryName := compozyBinaryName
			if runtime.GOOS == runtimeOSWindows {
				binaryName = compozyWindowsBinaryName
			}
			binary := filepath.Join(paths.BinDir, binaryName)
			if err := os.WriteFile(binary, []byte("installed-runtime"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := WriteDesktopProvenance(
				paths,
				binary,
				DesktopProvenanceMetadata{AppVersion: "0.3.0-beta.22", Channel: "beta", RuntimeVersion: test.installed},
			); err != nil {
				t.Fatal(err)
			}
			if test.tamper {
				if err := os.WriteFile(binary, []byte("different-runtime"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			got, err := DesktopRuntimeNewerThanBundle(paths, binary, test.bundled)
			if err != nil || got != test.want {
				t.Fatalf("DesktopRuntimeNewerThanBundle() = %t, %v; want %t", got, err, test.want)
			}
		})
	}
}

func expectedExecutableMode(mode os.FileMode) os.FileMode {
	perm := mode.Perm()
	if perm == 0 {
		return 0o755
	}
	if perm&0o111 != 0 {
		return perm
	}
	return perm | 0o111
}
