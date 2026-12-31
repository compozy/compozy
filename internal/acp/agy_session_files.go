package acp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"uuid"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/subprocess"
)

type agyProbeFiles struct {
	mu         sync.Mutex
	home       string
	sessionIDs []string
	cleaned    bool
}

func newAgyProbeFiles(opts StartOpts) *agyProbeFiles {
	if !opts.Inspection || opts.CompozySessionID != "" || opts.ResumeSessionID != "" ||
		opts.ProviderRouteValue() != nil {
		return nil
	}
	// Remote and custom launchers do not prove ownership of local native files.
	if _, local := opts.Launcher.(*localLauncher); !local {
		return nil
	}
	parsed, err := compozyconfig.ParseLaunchCommand(opts.Command)
	if err != nil || !compozyconfig.IsNativeAgyACPLaunch(parsed.Executable, parsed.Args) {
		return nil
	}
	for _, arg := range parsed.Args {
		flag, _, _ := strings.Cut(arg, "=")
		switch strings.ToLower(flag) {
		case "--gemini-dir", "--gemini_dir", "--app-data-dir", "--app_data_dir", "--cli_dir_name":
			return nil
		}
	}
	key := "HOME"
	if runtime.GOOS == "windows" {
		key = "USERPROFILE"
	}
	home, _ := subprocess.LookupEnv(opts.Env, key)
	if !filepath.IsAbs(home) {
		return nil
	}
	return &agyProbeFiles{home: home}
}

func (f *agyProbeFiles) recordCreatedSession(id string) {
	if f == nil || len(id) != 36 {
		return
	}
	if _, err := uuid.Parse(id); err != nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessionIDs = append(f.sessionIDs, id)
}

func (p *AgentProcess) cleanupDiscardedProbe() {
	if p.discardedProbe == nil || p.compozySessionID != "" {
		return
	}
	select {
	case <-p.Done():
	default:
		return
	}
	f := p.discardedProbe
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cleaned || len(f.sessionIDs) == 0 {
		return
	}
	f.cleaned = true
	for _, id := range f.sessionIDs {
		if err := removeAgyProbeFiles(f.home, id); err != nil {
			p.logger.Debug(
				"acp: discarded probe file cleanup failed",
				"agent_name",
				p.AgentName,
				"session_id",
				id,
				"error",
				err,
			)
		}
	}
}

func removeAgyProbeFiles(home, id string) (resultErr error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	gemini, err := openAgyProbeDirectory(root, ".gemini")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, gemini.Close()) }()
	store, err := openAgyProbeDirectory(gemini, "antigravity-cli")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, store.Close()) }()
	var errs []error
	for _, name := range []string{"conversations", "brain", "annotations"} {
		if err := removeAgyProbeDirectoryFiles(store, name, id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func openAgyProbeDirectory(parent *os.Root, name string) (*os.Root, error) {
	expected, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !expected.IsDir() {
		return nil, fmt.Errorf("acp: refuse redirected probe directory %q", name)
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	actual, err := dir.Stat(".")
	if err == nil && !os.SameFile(expected, actual) {
		err = fmt.Errorf("acp: probe directory changed during cleanup: %q", name)
	}
	if err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	return dir, nil
}

func removeAgyProbeDirectoryFiles(store *os.Root, name, id string) (resultErr error) {
	dir, err := openAgyProbeDirectory(store, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, dir.Close()) }()
	if name == "brain" {
		return dir.RemoveAll(id)
	}
	suffixes := []string{".pbtxt"}
	if name == "conversations" {
		suffixes = []string{".db", ".db-wal", ".db-shm", ".db-journal", ".meta"}
	}
	var errs []error
	for _, suffix := range suffixes {
		if err := dir.Remove(id + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
