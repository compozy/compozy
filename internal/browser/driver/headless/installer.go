package headless

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/download"
)

const (
	stateInstalled = "installed"
	// installTimeout leaves time to extract the archive after the longest download.
	installTimeout = 35 * time.Minute
)

type InstallStatus struct {
	State, Version, ExecutablePath string
	BytesDownloaded, BytesTotal    int64
}

var ErrEngineInstalling = errors.New("browser_engine_installing")

type flight struct {
	cancel context.CancelFunc
	done   chan struct{}
	path   string
	err    error
}

type Installer struct {
	dir, override, url string
	archive            archive
	client             *http.Client
	mu                 sync.Mutex
	running            *flight
	closed             bool
	state              string
	progress           atomic.Int64
}

// NewInstaller accepts only daemon-owned paths. An empty cacheDir selects the OS user cache.
func NewInstaller(cacheDir, executablePath string) *Installer {
	a := archives[runtime.GOOS+"/"+runtime.GOARCH]
	i := &Installer{
		dir: cacheDir, override: executablePath, url: a.url(), archive: a,
		client: download.NewClient(nil, download.Limits{}), state: "idle",
	}
	if path, err := i.path(); err == nil && executable(path) {
		i.state = stateInstalled
	}
	return i
}

func (i *Installer) Status() InstallStatus {
	i.mu.Lock()
	defer i.mu.Unlock()
	total := i.archive.size
	if i.override != "" {
		total = 0
	}
	n := i.progress.Load()
	if i.state == stateInstalled {
		n = total
	}
	status := InstallStatus{State: i.state, Version: Version, BytesDownloaded: n, BytesTotal: total}
	if i.override != "" {
		status.Version = ""
	}
	if i.state == stateInstalled {
		if path, err := i.path(); err == nil {
			status.ExecutablePath = path
		}
	}
	return status
}

func (i *Installer) path() (string, error) {
	if i.override != "" {
		if !filepath.IsAbs(i.override) {
			return "", errors.New("expected an absolute Chromium executable path")
		}
		return i.override, nil
	}
	if i.archive.platform == "" {
		return "", ErrUnsupportedPlatform
	}
	dir := i.dir
	if dir == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(cache, "compozy", "chrome-headless-shell")
	}
	return filepath.Join(dir, i.archive.platform, Version, i.archive.binary()), nil
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode()&0111 != 0)
}

// Ensure lets the caller report progress while the same download continues.
func (i *Installer) Ensure(ctx context.Context) (string, error) {
	wait, cancel := context.WithTimeoutCause(ctx, 45*time.Second, ErrEngineInstalling)
	defer cancel()
	return i.Install(wait)
}

// Install waits for publication or caller cancellation. The installer owns the transfer.
func (i *Installer) Install(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	i.mu.Lock()
	if i.closed {
		i.mu.Unlock()
		return "", os.ErrClosed
	}
	f := i.running
	if f == nil {
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), installTimeout)
		f = &flight{done: make(chan struct{}), cancel: cancel}
		i.running = f
		i.state = "installing"
		i.progress.Store(0)
		go i.run(work, f)
	}
	i.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", context.Cause(ctx)
	case <-f.done:
		return f.path, f.err
	}
}

func (i *Installer) run(ctx context.Context, f *flight) {
	defer f.cancel()
	f.path, f.err = i.install(ctx)
	i.mu.Lock()
	defer i.mu.Unlock()
	i.state = stateInstalled
	if f.err != nil {
		i.state = "failed"
	}
	i.running = nil
	close(f.done)
}

var _ io.Closer = (*Installer)(nil)

func (i *Installer) Close() error {
	i.mu.Lock()
	i.closed = true
	f := i.running
	i.mu.Unlock()
	if f != nil {
		f.cancel()
		<-f.done
		if !errors.Is(f.err, context.Canceled) {
			return f.err
		}
	}
	return nil
}

func (i *Installer) install(ctx context.Context) (_ string, err error) {
	path, err := i.path()
	if err != nil {
		return "", err
	}
	if executable(path) {
		return path, nil
	}
	if i.override != "" {
		return "", errors.New("missing Chromium executable or execute permission")
	}
	target := filepath.Dir(path)
	base := filepath.Dir(target)
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(base, stagingDirPrefix)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(staging)) }()
	file, err := os.CreateTemp(staging, "*.zip")
	if err != nil {
		return "", err
	}
	err = fetchArchive(ctx, i.client, i.archive, i.url, io.MultiWriter(file, progressWriter{&i.progress}))
	if err := errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	unpacked := filepath.Join(staging, "unpacked")
	if err := extract(ctx, file.Name(), unpacked, i.archive); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.Rename(unpacked, target); err != nil && !executable(path) {
		return "", err
	}
	return path, nil
}

type progressWriter struct{ count *atomic.Int64 }

func (w progressWriter) Write(p []byte) (int, error) { w.count.Add(int64(len(p))); return len(p), nil }

func fetchArchive(ctx context.Context, client *http.Client, a archive, url string, dst io.Writer) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		_, drainErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return errors.Join(fmt.Errorf("unexpected HTTP status %d for Chromium download", resp.StatusCode), drainErr)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != a.size {
		return errors.New("incorrect Chromium archive length")
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(resp.Body, a.size+1))
	if err != nil {
		return err
	}
	if n != a.size {
		return errors.New("incorrect Chromium archive size")
	}
	if hex.EncodeToString(hash.Sum(nil)) != a.sha256 {
		return errors.New("incorrect Chromium archive SHA-256")
	}
	return nil
}

func extract(ctx context.Context, path, dir string, a archive) (err error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, z.Close()) }()
	const maxUnpackedBytes = 1 << 30
	remaining := int64(maxUnpackedBytes)
	for _, entry := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name, ok := strings.CutPrefix(entry.Name, "chrome-headless-shell-"+a.platform+"/")
		name = strings.TrimSuffix(name, "/")
		if !ok || strings.ContainsAny(name, "\\:") || name != "" && (!fs.ValidPath(name) || !filepath.IsLocal(name)) ||
			entry.Flags&1 != 0 {
			return errors.New("unsafe Chromium archive path")
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		unpackedSize := entry.UncompressedSize64
		if name == "" || !entry.Mode().IsRegular() || unpackedSize > maxUnpackedBytes {
			return errors.New("invalid Chromium archive entry")
		}
		size := int64(unpackedSize)
		if size > remaining {
			return errors.New("unpacked Chromium archive exceeds the size limit")
		}
		remaining -= size
		if err := extractFile(entry, filepath.Join(dir, name), size); err != nil {
			return err
		}
	}
	if !executable(filepath.Join(dir, a.binary())) {
		return errors.New("missing executable in Chromium archive")
	}
	return nil
}

func extractFile(entry *zip.File, path string, size int64) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	in, err := entry.Open()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600|entry.Mode().Perm()&0100)
	if err != nil {
		return err
	}
	n, err := io.Copy(file, io.LimitReader(in, size+1))
	if err == nil && n != size {
		err = zip.ErrFormat
	}
	return errors.Join(err, file.Close())
}
