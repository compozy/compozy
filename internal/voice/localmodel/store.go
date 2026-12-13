package localmodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// State is where the on-device model stands.
type State string

const (
	// StateAbsent means nothing was downloaded yet, or the files were removed.
	StateAbsent State = "absent"
	// StateDownloading means a download is running.
	StateDownloading State = "downloading"
	// StateReady means every file is stored and matched its digest.
	StateReady State = "ready"
	// StateFailed means the last download stopped; starting again resumes after the verified files.
	StateFailed State = "failed"

	readyMarker = "complete"
	// defaultFileTimeout bounds one file; the largest is about 370 MB.
	defaultFileTimeout = 30 * time.Minute
)

// ErrNotReady reports a file request before the model finished downloading.
var ErrNotReady = errors.New("on-device dictation model is not downloaded")

// Status is a snapshot of the store for the settings page and the download dialog.
type Status struct {
	State      State
	Downloaded int64
	Total      int64
	Error      string
}

// Option configures a Store.
type Option func(*Store)

// WithHTTPClient replaces the download client.
func WithHTTPClient(client *http.Client) Option {
	return func(s *Store) {
		if client != nil {
			s.client = client
		}
	}
}

// WithFiles replaces the manifest; tests use it to download small fixtures.
func WithFiles(files []File) Option {
	return func(s *Store) { s.files = files }
}

// WithFileTimeout bounds the download of one file; a non-positive value keeps the default.
func WithFileTimeout(timeout time.Duration) Option {
	return func(s *Store) {
		if timeout > 0 {
			s.fileTimeout = timeout
		}
	}
}

// Store keeps the model under one directory per pinned revision.
type Store struct {
	dir         string
	client      *http.Client
	files       []File
	fileTimeout time.Duration
	// lifetime bounds every download; stop ends it when the owner closes the store.
	lifetime context.Context
	stop     context.CancelFunc

	mu         sync.Mutex
	state      State
	downloaded int64
	failure    string
	cancel     context.CancelFunc
	done       chan struct{}
	// removing counts removals in progress; Start does nothing while one runs, so a worker
	// cannot recreate files a removal is about to delete or has just deleted.
	removing int
	closed   bool
	// beforeRemoveFiles runs between waiting for the worker and deleting the files; tests use it.
	beforeRemoveFiles func()
}

// NewStore returns a Store rooted at dir. Downloads run under ctx, not under the request that
// starts them, and stop when ctx ends or Close is called. Nothing is downloaded until Start.
func NewStore(ctx context.Context, dir string, opts ...Option) *Store {
	lifetime, stop := context.WithCancel(ctx)
	s := &Store{
		dir:         filepath.Join(dir, ModelRevision),
		files:       Files(),
		fileTimeout: defaultFileTimeout,
		lifetime:    lifetime,
		stop:        stop,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.client == nil {
		s.client = &http.Client{
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
				TLSHandshakeTimeout:   30 * time.Second,
				ResponseHeaderTimeout: time.Minute,
			},
			// Hugging Face answers with a redirect to its CDN; a redirect off HTTPS is refused.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if req.URL.Scheme != "https" || len(via) > 5 {
					return fmt.Errorf("refused redirect to %s", req.URL.Redacted())
				}
				return nil
			},
		}
	}
	s.state = StateAbsent
	if s.complete() {
		s.state = StateReady
	}
	return s
}

// Status reports progress, refreshed from disk when no download is running.
func (s *Store) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StateDownloading {
		switch {
		case s.complete():
			s.state = StateReady
		case s.state == StateReady:
			s.state = StateAbsent
		}
	}
	status := Status{State: s.state, Downloaded: s.downloaded, Total: TotalBytes(s.files), Error: s.failure}
	if status.State == StateReady {
		status.Downloaded = status.Total
	}
	return status
}

// Start begins the download in the background; it returns at once and is a no-op while running,
// ready, being removed, or after Close.
func (s *Store) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.removing > 0 || s.lifetime.Err() != nil || s.state == StateDownloading || s.complete() {
		return
	}
	ctx, cancel := context.WithCancel(s.lifetime)
	s.state, s.downloaded, s.failure = StateDownloading, 0, ""
	s.cancel, s.done = cancel, make(chan struct{})
	go s.download(ctx, s.done)
}

// Remove stops a running download and deletes every stored file. It stops waiting for the download
// to end when ctx ends, and then leaves the files in place.
func (s *Store) Remove(ctx context.Context) error {
	s.mu.Lock()
	s.removing++
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.removing--
		s.mu.Unlock()
	}()
	if cancel != nil {
		cancel()
		select {
		case <-done:
		case <-ctx.Done():
			return fmt.Errorf("remove on-device dictation model: %w", context.Cause(ctx))
		}
	}
	if s.beforeRemoveFiles != nil {
		s.beforeRemoveFiles()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state, s.downloaded, s.failure = StateAbsent, 0, ""
	// The marker goes first, so a removal that stops partway never leaves a ready model behind.
	if err := os.Remove(filepath.Join(s.dir, readyMarker)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove on-device dictation model: %w", err)
	}
	if err := os.RemoveAll(s.dir); err != nil {
		return fmt.Errorf("remove on-device dictation model: %w", err)
	}
	return nil
}

// Close stops a running download and waits for it until ctx ends; Start does nothing afterwards.
func (s *Store) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	done := s.done
	s.mu.Unlock()
	s.stop()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("stop on-device dictation model download: %w", context.Cause(ctx))
	}
}

// Path returns the stored file for a manifest name; other names are never resolved.
func (s *Store) Path(name string) (string, error) {
	if !s.complete() {
		return "", ErrNotReady
	}
	for _, file := range s.files {
		if file.Name == name {
			return filepath.Join(s.dir, filepath.FromSlash(file.Name)), nil
		}
	}
	return "", os.ErrNotExist
}

// complete reports whether a download finished and every file it stored is still there. The digests
// were checked before the marker was written; the sizes catch files lost since.
func (s *Store) complete() bool {
	if _, err := os.Stat(filepath.Join(s.dir, readyMarker)); err != nil {
		return false
	}
	for _, file := range s.files {
		info, err := os.Stat(filepath.Join(s.dir, filepath.FromSlash(file.Name)))
		if err != nil || !info.Mode().IsRegular() || info.Size() != file.Size {
			return false
		}
	}
	return true
}

func (s *Store) download(ctx context.Context, done chan struct{}) {
	defer close(done)
	err := s.fetchAll(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel = nil
	switch {
	case err == nil:
		s.state = StateReady
	case errors.Is(err, context.Canceled):
		s.state = StateAbsent
	default:
		s.state, s.failure = StateFailed, err.Error()
	}
}

func (s *Store) fetchAll(ctx context.Context) error {
	for _, file := range s.files {
		target := filepath.Join(s.dir, filepath.FromSlash(file.Name))
		// Only a verified file is ever renamed into place, so one already there is kept.
		if info, err := os.Stat(target); err == nil && info.Size() == file.Size {
			s.addProgress(file.Size)
			continue
		}
		if err := s.fetch(ctx, file, target); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(s.dir, readyMarker), []byte(ModelRevision+"\n"), 0o600); err != nil {
		return fmt.Errorf("mark on-device dictation model complete: %w", err)
	}
	return nil
}

func (s *Store) fetch(ctx context.Context, file File, target string) (err error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(target), err)
	}
	ctx, cancel := context.WithTimeout(ctx, s.fileTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, file.URL, http.NoBody)
	if err != nil {
		return fmt.Errorf("download %s: %w", file.Name, err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", file.Name, err)
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: status %d", file.Name, resp.StatusCode)
	}
	partial := target + ".partial"
	out, err := os.OpenFile(partial, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("download %s: %w", file.Name, err)
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, hash, progressWriter{s}), io.LimitReader(resp.Body, file.Size+1))
	if err := errors.Join(copyErr, out.Close()); err != nil {
		return errors.Join(fmt.Errorf("download %s: %w", file.Name, err), os.Remove(partial))
	}
	if sum := hex.EncodeToString(hash.Sum(nil)); written != file.Size || sum != file.SHA256 {
		return errors.Join(
			fmt.Errorf("download %s: content does not match the pinned digest", file.Name),
			os.Remove(partial),
		)
	}
	if err := os.Rename(partial, target); err != nil {
		return fmt.Errorf("download %s: %w", file.Name, err)
	}
	return nil
}

func (s *Store) addProgress(n int64) {
	s.mu.Lock()
	s.downloaded += n
	s.mu.Unlock()
}

type progressWriter struct{ store *Store }

func (w progressWriter) Write(p []byte) (int, error) {
	w.store.addProgress(int64(len(p)))
	return len(p), nil
}
