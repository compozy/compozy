//go:build integration

package remotetest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Invariant: SSH fixture Docker image tags are deterministic over the full build context
// and invalidate whenever any file content, path, or mode changes.
// Owning layer: remotetest SSH fixture asset cache.
func TestSSHFixtureImageTag(t *testing.T) {
	t.Parallel()

	t.Run("Should derive a stable content-addressed tag for sshsetup and invalidate on edits", func(t *testing.T) {
		t.Parallel()

		realContext := filepath.Join("..", "..", "cloud", "api", "testdata", "sshsetup")
		firstTag, err := sshFixtureImageTag(realContext)
		if err != nil {
			t.Fatalf("sshFixtureImageTag(realContext) error = %v", err)
		}
		secondTag, err := sshFixtureImageTag(realContext)
		if err != nil {
			t.Fatalf("sshFixtureImageTag(second) error = %v", err)
		}
		if firstTag != secondTag {
			t.Fatalf("sshFixtureImageTag() unstable: %q vs %q", firstTag, secondTag)
		}
		if !strings.HasPrefix(firstTag, sshFixtureImageRepos+":") || len(firstTag) != len(sshFixtureImageRepos)+1+12 {
			t.Fatalf("sshFixtureImageTag() = %q, want %s:<12-hex>", firstTag, sshFixtureImageRepos)
		}

		dir := t.TempDir()
		dockerfile := filepath.Join(dir, "Dockerfile")
		script := filepath.Join(dir, "command.sh")
		if err := os.WriteFile(dockerfile, []byte("FROM ubuntu:24.04\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		baseTag, err := sshFixtureImageTag(dir)
		if err != nil {
			t.Fatalf("sshFixtureImageTag(base) error = %v", err)
		}

		if err := os.WriteFile(script, []byte("#!/bin/sh\necho changed\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		editedTag, err := sshFixtureImageTag(dir)
		if err != nil {
			t.Fatalf("sshFixtureImageTag(edited) error = %v", err)
		}
		if editedTag == baseTag {
			t.Fatalf("tag did not change after file edit: %q", editedTag)
		}

		if err := os.Chmod(script, 0o644); err != nil {
			t.Fatal(err)
		}
		chmodTag, err := sshFixtureImageTag(dir)
		if err != nil {
			t.Fatalf("sshFixtureImageTag(chmod) error = %v", err)
		}
		if chmodTag == editedTag {
			t.Fatalf("tag did not change after chmod: %q", chmodTag)
		}
	})
}

// Invariant: COMPOZY_TEST_DAEMON_BIN reuse refuses non-Linux hosts, directories, non-executable
// files, and non-ELF files, while archive packaging writes a valid executable compozy tar.gz.
// Owning layer: remotetest SSH fixture asset cache.
func TestSSHFixtureBinaryHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should reject incompatible prebuilt daemon binaries", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		nonExec := filepath.Join(dir, "not-exec")
		if err := os.WriteFile(nonExec, append([]byte{}, elfMagicHeader...), 0o644); err != nil {
			t.Fatal(err)
		}
		nonELF := filepath.Join(dir, "script.sh")
		if err := os.WriteFile(nonELF, []byte("#!/bin/sh\necho compozy "+SSHFixtureVersion+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		cases := []struct {
			name string
			goos string
			path string
		}{
			{name: "empty path", goos: "linux", path: ""},
			{name: "non-linux host", goos: "darwin", path: nonELF},
			{name: "missing path", goos: "linux", path: filepath.Join(dir, "missing")},
			{name: "directory path", goos: "linux", path: dir},
			{name: "non-executable file", goos: "linux", path: nonExec},
			{name: "non-ELF script", goos: "linux", path: nonELF},
		}
		for _, tc := range cases {
			if isReusableSSHFixtureBinaryForOS(t.Context(), tc.goos, tc.path) {
				t.Fatalf("%s: expected isReusableSSHFixtureBinaryForOS(%q, %q) = false", tc.name, tc.goos, tc.path)
			}
		}
	})

	t.Run("Should package release binary bytes into a valid executable tar.gz", func(t *testing.T) {
		t.Parallel()

		payload := []byte("\x7fELFfixture-binary-payload")
		compressed, err := buildFixtureReleaseArchive(payload)
		if err != nil {
			t.Fatalf("buildFixtureReleaseArchive() error = %v", err)
		}

		gz, err := gzip.NewReader(bytes.NewReader(compressed))
		if err != nil {
			t.Fatalf("gzip.NewReader() error = %v", err)
		}
		defer func() { _ = gz.Close() }()

		tr := tar.NewReader(gz)
		hdr, err := tr.Next()
		if err != nil {
			t.Fatalf("tar.Next() error = %v", err)
		}
		if hdr.Name != "compozy" || hdr.Mode != 0o755 || hdr.Size != int64(len(payload)) {
			t.Fatalf("tar header = {Name:%q Mode:%o Size:%d}, want compozy/755/%d",
				hdr.Name, hdr.Mode, hdr.Size, len(payload))
		}
		got, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("ReadAll(tar entry) error = %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("tar payload mismatch: got %q, want %q", got, payload)
		}
	})
}
