package acpadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

// defectError means that npm installed a version, but the version is not usable.
// Each other install failure comes from the host, the network, or a policy of the
// user, and says nothing about the version.
type defectError struct{ cause error }

func (e *defectError) Error() string { return e.cause.Error() }
func (e *defectError) Unwrap() error { return e.cause }

// install builds one version in a private directory and publishes it only after
// each check passes. A crash at any point leaves no version directory.
func (m *Manager) install(ctx context.Context, s store, version string, niceness int) (err error) {
	staging, err := s.scratch()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(staging))
		}
	}()
	manifest, lock, expected := s.source(version)
	if err := os.WriteFile(filepath.Join(staging, manifestFile), manifest, 0o600); err != nil {
		return err
	}
	if lock != nil {
		if err := os.WriteFile(filepath.Join(staging, lockFile), lock, 0o600); err != nil {
			return err
		}
	}
	request := installRequest{locked: lock != nil, omitOptional: s.adapter.omitOptional, niceness: niceness}
	if err := m.npm.install(ctx, staging, request); err != nil {
		return err
	}
	r, err := s.verify(staging, version, expected)
	if err != nil {
		return &defectError{cause: err}
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := fileutil.AtomicWriteFile(filepath.Join(staging, receiptFile), append(data, '\n'), 0o600); err != nil {
		return err
	}
	return s.publish(staging, version)
}

// source returns the reproducible input of a version: the baseline of this
// release, or the lockfile that the first install of the version resolved.
func (s store) source(version string) (manifest, lock []byte, integrity string) {
	if version == s.adapter.Baseline {
		return s.adapter.manifest, s.adapter.lockfile, s.adapter.integrity
	}
	data, _, err := fileutil.ReadRegularFile(filepath.Join(s.versionDir(version), lockFile))
	if err == nil {
		if locked, err := readLockedPackage(data, s.adapter.Package); err == nil && locked.Version == version {
			saved, _, err := fileutil.ReadRegularFile(filepath.Join(s.versionDir(version), manifestFile))
			if err == nil {
				return saved, data, locked.Integrity
			}
		}
	}
	return fmt.Appendf(nil, "{\"private\":true,\"dependencies\":{%q:%q}}\n", s.adapter.Package, version), nil, ""
}

func (s store) verify(dir, version, expected string) (receipt, error) {
	lock, _, err := fileutil.ReadRegularFile(filepath.Join(dir, lockFile))
	if err != nil {
		return receipt{}, fmt.Errorf("acpadapter: read the resolved lockfile: %w", err)
	}
	locked, err := readLockedPackage(lock, s.adapter.Package)
	if err != nil {
		return receipt{}, err
	}
	if locked.Version != version || (expected != "" && locked.Integrity != expected) {
		return receipt{}, errors.New("acpadapter: npm resolved a different adapter package")
	}
	root := path.Join(modulesDir, s.adapter.Package)
	data, _, err := fileutil.ReadRegularFile(filepath.Join(dir, filepath.FromSlash(root), manifestFile))
	if err != nil {
		return receipt{}, fmt.Errorf("acpadapter: read the installed package: %w", err)
	}
	var manifest struct {
		Name    string          `json:"name"`
		Version string          `json:"version"`
		Bin     json.RawMessage `json:"bin"`
		Engines struct {
			Node string `json:"node"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return receipt{}, fmt.Errorf("acpadapter: decode the installed package: %w", err)
	}
	if manifest.Name != s.adapter.Package || manifest.Version != version {
		return receipt{}, errors.New("acpadapter: the installed package has a different identity")
	}
	bin, err := entryPoint(manifest.Bin, s.adapter.ID)
	if err != nil {
		return receipt{}, err
	}
	r := receipt{
		Package: manifest.Name, Version: version, Integrity: locked.Integrity, EntryPoint: path.Join(root, bin),
		NodeEngine: manifest.Engines.Node, Platform: runtime.GOOS, Arch: runtime.GOARCH, InstalledAt: time.Now().UTC(),
	}
	info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(r.EntryPoint)))
	if err != nil {
		return receipt{}, fmt.Errorf("acpadapter: find the entry point: %w", err)
	}
	if !info.Mode().IsRegular() {
		return receipt{}, errors.New("acpadapter: the entry point is not a regular file")
	}
	return r, nil
}

// entryPoint selects the executable as npx does: the only one, or the one with
// the package name.
func entryPoint(raw json.RawMessage, name string) (string, error) {
	var target string
	if json.Unmarshal(raw, &target) != nil {
		var bins map[string]string
		if err := json.Unmarshal(raw, &bins); err != nil {
			return "", errors.New("acpadapter: the package has no executable")
		}
		target = bins[name]
		if len(bins) == 1 {
			for _, only := range bins {
				target = only
			}
		}
	}
	target = path.Clean(target)
	if target == "." || !filepath.IsLocal(filepath.FromSlash(target)) {
		return "", errors.New("acpadapter: the package has no usable executable")
	}
	return target, nil
}
