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
}

func newAgyProbeFiles(opts StartOpts) *agyProbeFiles {
	if !opts.Inspection || opts.CompozySessionID != "" || opts.ResumeSessionID != "" {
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
	for _, id := range f.sessionIDs {
		if err := removeAgyProbeFiles(f.home, id); err != nil {
			p.logger.Debug("acp: discarded probe file cleanup failed", "agent_name", p.AgentName, "session_id", id, "error", err)
		}
	}
}

func removeAgyProbeFiles(home, id string) (resultErr error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	base := filepath.Join(".gemini", "antigravity-cli")
	for _, dir := range []string{".gemini", base, filepath.Join(base, "conversations"), filepath.Join(base, "brain"), filepath.Join(base, "annotations")} {
		info, err := root.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("acp: refuse redirected probe directory %q", dir)
		}
	}
	var errs []error
	for _, suffix := range []string{".db", ".db-wal", ".db-shm", ".db-journal", ".meta"} {
		if err := root.Remove(filepath.Join(base, "conversations", id+suffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if err := root.RemoveAll(filepath.Join(base, "brain", id)); err != nil {
		errs = append(errs, err)
	}
	if err := root.Remove(filepath.Join(base, "annotations", id+".pbtxt")); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
