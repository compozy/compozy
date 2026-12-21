package acpadapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/procutil"
)

const (
	manifestFile  = "package.json"
	lockFile      = "package-lock.json"
	receiptFile   = "receipt.json"
	stateFile     = "state.json"
	leaseDir      = "leases"
	scratchPrefix = ".tmp-"
	modulesDir    = "node_modules"
)

// receipt proves that one version directory is complete. The install writes it
// before the rename, and nothing changes the directory after the rename.
type receipt struct {
	Package     string    `json:"package"`
	Version     string    `json:"version"`
	Integrity   string    `json:"integrity"`
	EntryPoint  string    `json:"entry_point"`
	NodeEngine  string    `json:"node_engine,omitempty"`
	Platform    string    `json:"platform"`
	Arch        string    `json:"arch"`
	InstalledAt time.Time `json:"installed_at"`
}

// Failure describes the last problem of an adapter version.
type Failure struct {
	Version string    `json:"version,omitempty"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// record is the durable selection state of one adapter.
type record struct {
	Active   string `json:"active,omitempty"`
	Previous string `json:"previous,omitempty"`
	// Rejected holds back the version that the user rolled back.
	Rejected  string `json:"rejected,omitempty"`
	Available string `json:"available,omitempty"`
	// Latest is the last known npm tag. Automatic updates never select a newer version.
	Latest      string             `json:"latest,omitempty"`
	Blocked     map[string]Failure `json:"blocked,omitempty"`
	Attempts    map[string]int     `json:"attempts,omitempty"`
	LastCheckAt time.Time          `json:"last_check_at,omitzero"`
	LastError   *Failure           `json:"last_error,omitempty"`
}

// diskLease names a live adapter process, so that a later daemon does not delete
// the modules of an adapter that outlived this one.
type diskLease struct {
	Version   string    `json:"version"`
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"started_at"`
	Token     string    `json:"token,omitempty"`
}

type store struct {
	adapter Adapter
	dir     string
}

func (s store) versionDir(version string) string { return filepath.Join(s.dir, version) }

func (s store) entryPath(r receipt) string {
	return filepath.Join(s.versionDir(r.Version), filepath.FromSlash(r.EntryPoint))
}

// receipt verifies one installed version with two file reads and no process.
func (s store) receipt(version string) (receipt, error) {
	if _, err := semver.StrictNewVersion(version); err != nil {
		return receipt{}, fmt.Errorf("acpadapter: installed version %q: %w", version, err)
	}
	data, _, err := fileutil.ReadRegularFile(filepath.Join(s.versionDir(version), receiptFile))
	if err != nil {
		return receipt{}, err
	}
	var r receipt
	if err := json.Unmarshal(data, &r); err != nil {
		return receipt{}, fmt.Errorf("acpadapter: decode receipt: %w", err)
	}
	if r.Package != s.adapter.Package || r.Version != version || r.Integrity == "" ||
		r.Platform != runtime.GOOS || r.Arch != runtime.GOARCH || !filepath.IsLocal(filepath.FromSlash(r.EntryPoint)) {
		return receipt{}, errors.New("acpadapter: the receipt does not match this adapter")
	}
	info, err := os.Lstat(s.entryPath(r))
	if err != nil {
		return receipt{}, err
	}
	if !info.Mode().IsRegular() {
		return receipt{}, errors.New("acpadapter: the entry point is not a regular file")
	}
	return r, nil
}

// installed returns the verified versions, newest first.
func (s store) installed() ([]receipt, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var found []receipt
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == leaseDir || strings.HasPrefix(entry.Name(), scratchPrefix) {
			continue
		}
		if r, err := s.receipt(entry.Name()); err == nil {
			found = append(found, r)
		}
	}
	slices.SortFunc(found, func(a, b receipt) int {
		if newer(a.Version, b.Version) {
			return -1
		}
		return 1
	})
	return found, nil
}

func (s store) readRecord() (record, error) {
	data, _, err := fileutil.ReadRegularFile(filepath.Join(s.dir, stateFile))
	if errors.Is(err, os.ErrNotExist) {
		return record{}, nil
	}
	if err != nil {
		return record{}, err
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return record{}, fmt.Errorf("acpadapter: decode state: %w", err)
	}
	return r, nil
}

func (s store) writeRecord(r record) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return fileutil.AtomicWriteFile(filepath.Join(s.dir, stateFile), append(data, '\n'), 0o600)
}

// scratch creates a private directory on the volume of the version directories.
func (s store) scratch() (string, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(s.dir, scratchPrefix)
}

// removeScratch deletes the partial installs and removals of an earlier process.
func (s store) removeScratch() error {
	stale, err := filepath.Glob(filepath.Join(s.dir, scratchPrefix+"*"))
	for _, dir := range stale {
		err = errors.Join(err, os.RemoveAll(dir))
	}
	return err
}

// publish renames a verified staging directory. A damaged directory with the same
// version moves away first.
func (s store) publish(staging, version string) error {
	trash, err := s.detach(version)
	if err != nil {
		return err
	}
	if err := os.Rename(staging, s.versionDir(version)); err != nil {
		return errors.Join(err, os.RemoveAll(trash))
	}
	return errors.Join(fileutil.SyncDir(s.dir), os.RemoveAll(trash))
}

// detach makes a version unavailable in one rename. The caller deletes the
// returned directory, which can hold many files, without the selection lock.
func (s store) detach(version string) (string, error) {
	trash, err := s.scratch()
	if err != nil {
		return "", err
	}
	err = os.Rename(s.versionDir(version), filepath.Join(trash, version))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", errors.Join(err, os.RemoveAll(trash))
	}
	return trash, nil
}

func (s store) leasePath(pid int) string {
	return filepath.Join(s.dir, leaseDir, strconv.Itoa(pid)+".json")
}

func (s store) writeLease(version string, pid int) error {
	if err := os.MkdirAll(filepath.Join(s.dir, leaseDir), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(diskLease{
		Version: version, PID: pid, StartedAt: time.Now().UTC(), Token: procutil.CreationProcessToken(pid),
	})
	if err != nil {
		return err
	}
	return fileutil.AtomicWriteFile(s.leasePath(pid), data, 0o600)
}

// liveLeases returns the versions that a process of any daemon still uses, and
// removes the leases of finished processes. A doubt keeps the lease.
func (s store) liveLeases() (map[string]bool, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, leaseDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	live := make(map[string]bool)
	for _, entry := range entries {
		file := filepath.Join(s.dir, leaseDir, entry.Name())
		data, _, err := fileutil.ReadRegularFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var lease diskLease
		if json.Unmarshal(data, &lease) != nil || lease.PID <= 0 {
			if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			continue
		}
		if procutil.Alive(lease.PID) {
			same, err := procutil.MatchesProcessIdentity(lease.PID, lease.StartedAt, lease.Token)
			if err != nil || same {
				live[lease.Version] = true
				continue
			}
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return live, nil
}
