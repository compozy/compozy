//go:build integration

package remotetest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	sshFixtureDaemonEnv  = "COMPOZY_TEST_DAEMON_BIN"
	sshFixtureImageRepos = "compozy-ssh-fixture"
)

type sshBinaryCacheKey struct {
	repo           string
	requiredSignIn bool
	preBuiltPath   string
	modTimeNano    int64
	size           int64
}

type sshBinaryCacheEntry struct {
	binaryBytes  []byte
	archiveBytes []byte
}

var (
	elfMagicHeader = []byte{0x7f, 'E', 'L', 'F'}

	sshFixtureImageMu  sync.Mutex
	sshFixtureBinaryMu sync.Mutex
	sshFixtureBinaries = map[sshBinaryCacheKey]sshBinaryCacheEntry{}
)

func ensureSSHFixtureImage(t Fixture, contextDir string) string {
	t.Helper()
	image, err := sshFixtureImageTag(contextDir)
	if err != nil {
		t.Fatalf("hash SSH fixture docker context %q: %v", contextDir, err)
	}
	sshFixtureImageMu.Lock()
	defer sshFixtureImageMu.Unlock()

	inspectCtx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := exec.CommandContext(inspectCtx, "docker", "image", "inspect", "--type=image", image).Run(); err == nil {
		return image
	}
	dockerOutput(t, 4*time.Minute, "build", "--quiet", "-t", image, contextDir)
	return image
}

// sshFixtureImageTag derives a deterministic content-addressed Docker image tag from
// every file in the sshsetup build context so cached layers survive across tests and runs.
func sshFixtureImageTag(contextDir string) (string, error) {
	hasher := sha256.New()
	fileCount := 0
	err := filepath.WalkDir(contextDir, func(entryPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(contextDir, entryPath)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(entryPath)
		if err != nil {
			return err
		}
		fileCount++
		_, _ = fmt.Fprintf(hasher, "%s\x00%o\x00%d\x00", filepath.ToSlash(rel), info.Mode().Perm(), len(data))
		_, _ = hasher.Write(data)
		return nil
	})
	if err != nil {
		return "", err
	}
	if fileCount == 0 {
		return "", fmt.Errorf("no files found in SSH fixture context %q", contextDir)
	}
	sum := hasher.Sum(nil)
	return sshFixtureImageRepos + ":" + hex.EncodeToString(sum[:6]), nil
}

func prepareSSHBinaryAndArchive(t Fixture, repo string, requiredSignIn bool) (string, []byte) {
	t.Helper()
	if !requiredSignIn {
		if candidate := strings.TrimSpace(os.Getenv(sshFixtureDaemonEnv)); isReusableSSHFixtureBinary(
			t.Context(),
			candidate,
		) {
			entry, err := loadCachedPrebuiltSSHBinary(candidate)
			if err != nil {
				t.Fatalf("load reusable %s (%q): %v", sshFixtureDaemonEnv, candidate, err)
			}
			return candidate, bytes.Clone(entry.archiveBytes)
		}
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		absRepo = repo
	}
	entry, err := getOrBuildSSHBinary(t.Context(), absRepo, requiredSignIn)
	if err != nil {
		t.Fatal(err)
	}
	binaryPath := filepath.Join(t.TempDir(), "compozy")
	if err := os.WriteFile(binaryPath, entry.binaryBytes, 0o755); err != nil {
		t.Fatalf("write cached SSH fixture binary: %v", err)
	}
	return binaryPath, bytes.Clone(entry.archiveBytes)
}

func getOrBuildSSHBinary(ctx context.Context, absRepo string, requiredSignIn bool) (sshBinaryCacheEntry, error) {
	key := sshBinaryCacheKey{repo: absRepo, requiredSignIn: requiredSignIn}
	sshFixtureBinaryMu.Lock()
	defer sshFixtureBinaryMu.Unlock()
	if entry, ok := sshFixtureBinaries[key]; ok {
		return entry, nil
	}
	binaryBytes, err := buildSSHBinaryBytes(ctx, absRepo, requiredSignIn)
	if err != nil {
		return sshBinaryCacheEntry{}, err
	}
	archiveBytes, err := buildFixtureReleaseArchive(binaryBytes)
	if err != nil {
		return sshBinaryCacheEntry{}, err
	}
	entry := sshBinaryCacheEntry{binaryBytes: binaryBytes, archiveBytes: archiveBytes}
	sshFixtureBinaries[key] = entry
	return entry, nil
}

func loadCachedPrebuiltSSHBinary(candidate string) (sshBinaryCacheEntry, error) {
	info, err := os.Stat(candidate)
	if err != nil {
		return sshBinaryCacheEntry{}, err
	}
	key := sshBinaryCacheKey{
		preBuiltPath: candidate,
		modTimeNano:  info.ModTime().UnixNano(),
		size:         info.Size(),
	}
	sshFixtureBinaryMu.Lock()
	defer sshFixtureBinaryMu.Unlock()
	if entry, ok := sshFixtureBinaries[key]; ok {
		return entry, nil
	}
	data, err := os.ReadFile(candidate)
	if err != nil {
		return sshBinaryCacheEntry{}, err
	}
	archiveBytes, err := buildFixtureReleaseArchive(data)
	if err != nil {
		return sshBinaryCacheEntry{}, err
	}
	entry := sshBinaryCacheEntry{binaryBytes: data, archiveBytes: archiveBytes}
	sshFixtureBinaries[key] = entry
	return entry, nil
}

// isReusableSSHFixtureBinary accepts a pre-built daemon binary only on Linux when it is
// an executable ELF binary reporting the exact SSHFixtureVersion expected by the container suite.
func isReusableSSHFixtureBinary(ctx context.Context, candidate string) bool {
	return isReusableSSHFixtureBinaryForOS(ctx, runtime.GOOS, candidate)
}

func isReusableSSHFixtureBinaryForOS(ctx context.Context, goos, candidate string) bool {
	if goos != "linux" || strings.TrimSpace(candidate) == "" {
		return false
	}
	info, err := os.Stat(candidate)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return false
	}
	file, err := os.Open(candidate)
	if err != nil {
		return false
	}
	var magic [4]byte
	n, readErr := file.Read(magic[:])
	_ = file.Close()
	if readErr != nil || n != len(elfMagicHeader) || !bytes.Equal(magic[:], elfMagicHeader) {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	versionCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(versionCtx, candidate, "version").Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "compozy "+SSHFixtureVersion
}

func buildSSHBinaryBytes(parentCtx context.Context, repo string, requiredSignIn bool) ([]byte, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	dir, err := os.MkdirTemp("", "compozy-ssh-fixture-bin-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary SSH fixture build dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	binary := filepath.Join(dir, "compozy")
	ctx, cancel := context.WithTimeout(parentCtx, 4*time.Minute)
	defer cancel()
	args := []string{"build", "-ldflags",
		"-X github.com/compozy/compozy/internal/version.Version=" + SSHFixtureVersion, "-o", binary}
	if requiredSignIn {
		args = append(args, "-tags", "integration", "./internal/testutil/remotetest/cmd/remotetest")
	} else {
		args = append(args, "./cmd/compozy")
	}
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build the fixture release binary: %w\n%s", err, out)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		return nil, fmt.Errorf("read built SSH fixture binary: %w", err)
	}
	return data, nil
}

func buildFixtureReleaseArchive(data []byte) ([]byte, error) {
	var compressed bytes.Buffer
	zipper, err := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	archive := tar.NewWriter(zipper)
	if err := archive.WriteHeader(&tar.Header{Name: "compozy", Mode: 0o755, Size: int64(len(data))}); err != nil {
		return nil, err
	}
	if _, err := archive.Write(data); err != nil {
		return nil, err
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	if err := zipper.Close(); err != nil {
		return nil, err
	}
	return compressed.Bytes(), nil
}
