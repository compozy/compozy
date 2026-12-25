package mcp

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
)

const (
	mcpStdioHomeNamePrefix = "compozy-mcp-"
	// mcpStdioHomeKeyBytes keeps the path short, because Unix socket paths have a small limit.
	mcpStdioHomeKeyBytes = 16
	// legacyStdioHomesDirName is the folder below the pool root that holds homes by default.
	legacyStdioHomesDirName = "homes"
	// legacyStdioHomeMinAge protects homes of per-call launches from older daemons still running.
	legacyStdioHomeMinAge = time.Hour
	// stdioHomeRetention keeps the home of a server that is not declared at the moment.
	stdioHomeRetention = 30 * 24 * time.Hour
)

// operatorHomeEnvNames are the variables that select folders inside the home of the operator.
var operatorHomeEnvNames = []string{
	"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR",
	"USERPROFILE", "APPDATA", "LOCALAPPDATA", "HOMEDRIVE", "HOMEPATH",
}

// mcpStdioLayout places homes and shared package caches. The zero layout keeps per-launch temporary
// homes with caches inside them.
type mcpStdioLayout struct {
	homesDir     string
	operatorHome string
	npmCache     string
	uvCache      string
}

// mcpStdioHome is the home folder of one launch. Cleanup removes only a temporary home.
type mcpStdioHome struct {
	dir     string
	env     []string
	cleanup func() error
}

// HomeDir returns the home folder that a stdio server gets from the pool. It is empty when each launch
// gets a temporary home.
func (p *StdioSessionPool) HomeDir(server compozyconfig.MCPServer, target mcpauth.Target) (string, error) {
	switch {
	case p == nil:
		return "", nil
	case server.EffectiveHomePolicy() == compozyconfig.MCPHomePolicyOperator:
		return p.layout.operatorHomeDir()
	case p.layout.homesDir == "":
		return "", nil
	default:
		return stdioHomeDir(p.layout.homesDir, target)
	}
}

// stdioHomeDir returns the persistent home folder of an isolated stdio server below homesDir.
func stdioHomeDir(homesDir string, target mcpauth.Target) (string, error) {
	key, err := target.Normalize().Key()
	if err != nil {
		return "", fmt.Errorf("mcp: derive stdio home identity: %w", err)
	}
	return stdioHomeDirForKey(homesDir, key), nil
}

func stdioHomeDirForKey(homesDir, key string) string {
	digest := sha256.Sum256([]byte(key))
	return filepath.Join(homesDir, mcpStdioHomeNamePrefix+hex.EncodeToString(digest[:mcpStdioHomeKeyBytes]))
}

// persistentStdioHome reports the name of a home that belongs to a server. Other names with the same
// prefix belong to one launch of an earlier version or to an interrupted removal.
func persistentStdioHome(name string) bool {
	key, ok := strings.CutPrefix(name, mcpStdioHomeNamePrefix)
	if !ok || len(key) != 2*mcpStdioHomeKeyBytes {
		return false
	}
	_, err := hex.DecodeString(key)
	return err == nil
}

// prepareHome creates the home of a launch. The environment of the server wins over the values that
// CompozyOS sets, because the operator approved the definition with that environment.
func (l mcpStdioLayout) prepareHome(spec mcpStdioSpec) (mcpStdioHome, error) {
	if spec.homePolicy == compozyconfig.MCPHomePolicyOperator {
		return l.prepareOperatorHome()
	}
	home := mcpStdioHome{cleanup: func() error { return nil }}
	if l.homesDir == "" {
		dir, err := os.MkdirTemp("", mcpStdioHomePrefix(spec.slot))
		if err != nil {
			return mcpStdioHome{}, fmt.Errorf("mcp: create isolated stdio home: %w", err)
		}
		home.dir, home.cleanup = dir, func() error { return os.RemoveAll(dir) }
	} else {
		home.dir = stdioHomeDirForKey(l.homesDir, spec.slot)
	}
	npmCache := cmp.Or(l.npmCache, filepath.Join(home.dir, "npm-cache"))
	uvCache := cmp.Or(l.uvCache, filepath.Join(home.dir, "uv-cache"))
	configDir, cacheDir := filepath.Join(home.dir, "config"), filepath.Join(home.dir, "cache")
	for _, dir := range []string{home.dir, configDir, cacheDir, npmCache, uvCache} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return mcpStdioHome{}, errors.Join(
				fmt.Errorf("mcp: create isolated stdio directory %q: %w", dir, err), home.cleanup(),
			)
		}
	}
	// The modification time records the last launch for SweepUnusedHomes.
	now := time.Now()
	if err := os.Chtimes(home.dir, now, now); err != nil {
		return mcpStdioHome{}, errors.Join(fmt.Errorf("mcp: mark stdio home as used: %w", err), home.cleanup())
	}
	home.env = []string{
		"HOME=" + home.dir, "XDG_CONFIG_HOME=" + configDir, "XDG_CACHE_HOME=" + cacheDir,
		"npm_config_cache=" + npmCache, "UV_CACHE_DIR=" + uvCache,
	}
	return home, nil
}

func (l mcpStdioLayout) operatorHomeDir() (string, error) {
	if l.operatorHome != "" {
		return l.operatorHome, nil
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("mcp: find the operator home for a stdio server: %w", err)
	}
	return dir, nil
}

func (l mcpStdioLayout) prepareOperatorHome() (mcpStdioHome, error) {
	dir, err := l.operatorHomeDir()
	if err != nil {
		return mcpStdioHome{}, err
	}
	home := mcpStdioHome{dir: dir, env: []string{"HOME=" + dir}, cleanup: func() error { return nil }}
	for _, name := range operatorHomeEnvNames {
		if value, ok := os.LookupEnv(name); ok {
			home.env = append(home.env, name+"="+value)
		}
	}
	return home, nil
}

// withHomeEnv adds the home values that the environment of the server does not set.
func withHomeEnv(server, home []string) []string {
	declared := make(map[string]struct{}, len(server))
	for _, entry := range server {
		name, _, _ := strings.Cut(entry, "=")
		declared[name] = struct{}{}
	}
	env := append(make([]string, 0, len(server)+len(home)), server...)
	for _, entry := range home {
		name, _, _ := strings.Cut(entry, "=")
		if _, ok := declared[name]; !ok {
			env = append(env, entry)
		}
	}
	return env
}

func mcpStdioHomePrefix(targetKey string) string {
	digest := sha256.Sum256([]byte(targetKey))
	return fmt.Sprintf("%s%x-", mcpStdioHomeNamePrefix, digest[:8])
}

// RemoveHome removes the home folder of a server that the operator deleted. A child that still runs
// ends first, so its home stays until then.
func (p *StdioSessionPool) RemoveHome(target mcpauth.Target) error {
	if p == nil || p.layout.homesDir == "" {
		return nil
	}
	key, err := target.Normalize().Key()
	if err != nil {
		return fmt.Errorf("mcp: derive stdio home identity: %w", err)
	}
	p.mu.Lock()
	if slot := p.slots[key]; slot != nil {
		if slot.current != nil {
			p.retireLocked(slot.current)
		}
		if slot.children > 0 {
			slot.removeHome = true
			p.mu.Unlock()
			return nil
		}
	}
	removed, err := detachStdioHome(stdioHomeDirForKey(p.layout.homesDir, key))
	p.mu.Unlock()
	return errors.Join(err, removeDetachedStdioHome(removed))
}

// childEnded releases the home of a finished child. The last child of a deleted server removes the home.
func (p *StdioSessionPool) childEnded(session *stdioSession, spec mcpStdioSpec) {
	p.mu.Lock()
	slot := session.slot
	slot.children--
	var removed string
	var err error
	if slot.removeHome && slot.children == 0 {
		slot.removeHome = false
		removed, err = detachStdioHome(stdioHomeDirForKey(p.layout.homesDir, spec.slot))
	}
	p.mu.Unlock()
	if err = errors.Join(err, removeDetachedStdioHome(removed)); err != nil {
		p.loggerFor(slot).Warn("mcp: remove stdio server home", "error", redactMCPDiagnosticString(err.Error()))
	}
}

// detachStdioHome renames a home, so that a new launch never shares a folder that is being removed.
func detachStdioHome(home string) (string, error) {
	detached := fmt.Sprintf("%s-removed-%d", home, time.Now().UnixNano())
	err := os.Rename(home, detached)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("mcp: detach stdio home: %w", err)
	}
	return detached, nil
}

func removeDetachedStdioHome(home string) error {
	if home == "" {
		return nil
	}
	if err := os.RemoveAll(home); err != nil {
		return fmt.Errorf("mcp: remove stdio home: %w", err)
	}
	return nil
}

// SweepOrphanHomes removes temporary homes of an earlier daemon version and interrupted removals. Every
// home under the pool root belongs to this daemon home, whose lock the caller holds. Homes in the OS temp
// directory are removed only once they are old enough to rule out a live per-call launch.
func (p *StdioSessionPool) SweepOrphanHomes() (int, error) {
	if p == nil {
		return 0, nil
	}
	p.mu.Lock()
	active := len(p.slots)
	p.mu.Unlock()
	if active > 0 {
		return 0, errors.New("mcp: sweep stdio homes after sessions started")
	}
	dirs := map[string]time.Duration{os.TempDir(): legacyStdioHomeMinAge}
	if p.cfg.Root != "" {
		dirs[p.layout.homesDir] = 0
		dirs[filepath.Join(p.cfg.Root, legacyStdioHomesDirName)] = 0
	}
	var errs []error
	removed := 0
	for dir, minAge := range dirs {
		count, err := removeStdioHomes(dir, minAge, p.cfg.now(), func(name string) bool {
			return !persistentStdioHome(name)
		})
		removed += count
		errs = append(errs, err)
	}
	return removed, errors.Join(errs...)
}

// SweepUnusedHomes removes the homes that no launch used for stdioHomeRetention and that belong to none
// of the declared servers. The caller passes every server that it knows.
func (p *StdioSessionPool) SweepUnusedHomes(declared []mcpauth.Target) (int, error) {
	if p == nil || p.layout.homesDir == "" {
		return 0, nil
	}
	keep := make(map[string]struct{}, len(declared))
	for _, target := range declared {
		home, err := stdioHomeDir(p.layout.homesDir, target)
		if err != nil {
			return 0, err
		}
		keep[filepath.Base(home)] = struct{}{}
	}
	p.mu.Lock()
	for key := range p.slots {
		keep[filepath.Base(stdioHomeDirForKey(p.layout.homesDir, key))] = struct{}{}
	}
	p.mu.Unlock()
	return removeStdioHomes(p.layout.homesDir, stdioHomeRetention, p.cfg.now(), func(name string) bool {
		_, kept := keep[name]
		return !kept
	})
}

// removeStdioHomes removes the matching homes in dir whose last use is at least minAge ago.
func removeStdioHomes(dir string, minAge time.Duration, now time.Time, match func(string) bool) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("mcp: list stdio homes in %q: %w", dir, err)
	}
	var errs []error
	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), mcpStdioHomeNamePrefix) || !match(entry.Name()) {
			continue
		}
		if minAge > 0 {
			info, err := entry.Info()
			if err != nil || now.Sub(info.ModTime()) < minAge {
				continue
			}
		}
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			errs = append(errs, fmt.Errorf("mcp: remove stdio home %q: %w", entry.Name(), err))
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}
