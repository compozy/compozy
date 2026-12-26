package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kballard/go-shellquote"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/fileutil"
)

const (
	liveRearmInterval = 20 * time.Second
	liveCommandLimit  = 60 * time.Second
	liveStopLimit     = 30 * time.Second
	liveLockName      = "demo-live.lock"
	liveOwnedName     = "demo-live-sessions.json"
)

// liveOptions locates the binaries the live companion drives and selects the states it holds.
type liveOptions struct {
	home, configFile, compozy, mockDriver, webDist string
	// swarm includes the Swarm walkthrough, whose team asks one more question, and the result swarms.
	swarm bool
	// rearmDelay is how long an ended state stays ended. Zero starts it again at the next check.
	rearmDelay time.Duration
}

// scenarios lists the live states that these options hold.
func (o liveOptions) scenarios() []liveScenario {
	if o.swarm {
		return slices.Concat(liveScenarios, resultScenarios())
	}
	return slices.DeleteFunc(slices.Clone(liveScenarios), func(scenario liveScenario) bool {
		return scenario.behavior == liveSwarm
	})
}

// liveRun owns the daemon and prompt clients for one live session set.
type liveRun struct {
	options liveOptions
	output  io.Writer
	mu      sync.Mutex
	prompts map[*exec.Cmd]struct{}
	ids     map[string]string
	created []string
}

// runLive points the seeded home at the mock provider, starts the daemon, and holds the live
// states until ctx ends. The home's config is restored on the way out.
func runLive(ctx context.Context, options liveOptions, output io.Writer) (err error) {
	if err := requireSeededHome(options.home); err != nil {
		return err
	}
	lock, err := daemon.AcquireLock(filepath.Join(options.home, liveLockName), os.Getpid())
	if err != nil {
		return fmt.Errorf("demo seed: another --live run owns %s: %w", options.home, err)
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	run := &liveRun{
		options: options, output: output, ids: map[string]string{}, prompts: map[*exec.Cmd]struct{}{},
	}
	restore, err := run.configureMockProviders()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, restore()) }()
	stopCtx := context.WithoutCancel(ctx)
	// A home whose daemon is not running has nothing to stop.
	if _, err := run.compozyOutput(stopCtx, "daemon", "stop"); err != nil {
		fmt.Fprintln(output, "demo seed: no daemon to stop before starting")
	}
	// Armed before start, so an interrupted startup still stops a daemon on the mock config.
	defer run.shutdown(stopCtx)
	if _, err := run.compozyOutput(ctx, "daemon", "start"); err != nil {
		return fmt.Errorf("demo seed: start daemon: %w", err)
	}
	if err := run.archivePreviousSessions(ctx); err != nil {
		return err
	}
	for _, scenario := range options.scenarios() {
		if err := run.startScenario(ctx, scenario); err != nil {
			return err
		}
	}
	fmt.Fprintf(output, "Live states are running against %s. Press Ctrl-C to stop.\n", options.home)
	return run.holdUntilDone(ctx)
}

// requireSeededHome refuses a home the seed does not own, since live mode replaces its providers.
func requireSeededHome(home string) error {
	marker := filepath.Join(home, "workspaces", "northstar-pay", "launch-hq", ".compozy", "demo-seed.json")
	if _, err := os.Stat(marker); err != nil {
		return fmt.Errorf("demo seed: --live needs a seeded home; run demo-seed against %s first: %w", home, err)
	}
	return nil
}

func nestedTable(root map[string]any, keys ...string) map[string]any {
	current := root
	for _, key := range keys {
		next, ok := current[key].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[key] = next
		}
		current = next
	}
	return current
}

// configureMockProviders routes the seeded agents' providers to the mock and returns the undo.
func (r *liveRun) configureMockProviders() (func() error, error) {
	fixturePath := filepath.Join(r.options.home, "demo-live-fixture.json")
	fixture, err := mockFixture(r.options.compozy)
	if err != nil {
		return nil, fmt.Errorf("demo seed: build live fixture: %w", err)
	}
	// #nosec G703 -- the operator chose this seeded home on the command line.
	if err := os.WriteFile(fixturePath, fixture, 0o600); err != nil {
		return nil, fmt.Errorf("demo seed: write live fixture: %w", err)
	}
	overrides := []liveOverride{
		{table: []string{"tools", "clarify"}, key: "timeout", injected: "0s"},
	}
	for provider, agent := range map[string]string{"claude": mockClaudeAgent, "codex": mockCodexAgent} {
		table := []string{"providers", provider}
		overrides = append(overrides,
			liveOverride{
				table: table, key: fieldCommand,
				injected: mockProviderCommand(r.options.mockDriver, fixturePath, agent, provider),
			},
			// The mock has no account. Without this, each session start needs the real CLI signed in.
			// The config refuses sign-in settings beside this mode, so live mode clears the home's own.
			liveOverride{table: table, key: "auth_mode", injected: string(config.ProviderAuthModeNone)},
			liveOverride{table: table, key: "auth_status_command", injected: ""},
			liveOverride{table: table, key: "auth_login_command", injected: ""},
			liveOverride{table: table, key: "auth_acp_method", injected: ""},
			liveOverride{table: table, key: "credential_slots", injected: []any{}},
		)
	}
	return applyLiveConfig(r.options.configFile, append(overrides, liveDefaults(r.options.configFile)...))
}

// liveDefaults names a default provider for bundled agents unless the home already has one.
func liveDefaults(path string) []liveOverride {
	// #nosec G304,G703 -- the seeded home's own config file.
	raw, err := os.ReadFile(path)
	if err == nil {
		if values, decodeErr := decodeConfig(raw); decodeErr == nil {
			if table, ok := lookupTable(values, "defaults"); ok && table["provider"] != nil {
				return nil
			}
		}
	}
	return []liveOverride{
		{table: []string{"defaults"}, key: "provider", injected: "claude"},
		{table: []string{"defaults"}, key: "model", injected: mockClaudeModel},
	}
}

func mockProviderCommand(driver, fixture, agent, provider string) string {
	return shellquote.Join(driver, "--fixture", fixture, "--agent", agent, "--provider", provider)
}

// command builds a CLI call free of any session identity inherited from a calling agent.
func (r *liveRun) command(ctx context.Context, args ...string) *exec.Cmd {
	// #nosec G204 -- the operator names this binary on the command line.
	cmd := exec.CommandContext(ctx, r.options.compozy, args...)
	cmd.Env = []string{
		"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "COMPOZY_HOME=" + r.options.home,
		"COMPOZY_WEB_DIST_DIR=" + r.options.webDist,
	}
	// The staging demo computer runs live mode against the staging cloud.
	if cloud := os.Getenv("COMPOZY_CLOUD_URL"); cloud != "" {
		cmd.Env = append(cmd.Env, "COMPOZY_CLOUD_URL="+cloud)
	}
	return cmd
}

func (r *liveRun) compozyOutput(ctx context.Context, args ...string) ([]byte, error) {
	limited, cancel := context.WithTimeout(ctx, liveCommandLimit)
	defer cancel()
	output, err := r.command(limited, args...).CombinedOutput()
	if err != nil {
		return output, fmt.Errorf("compozy %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(output))
	}
	return output, nil
}

func (r *liveRun) startScenario(ctx context.Context, scenario liveScenario) error {
	id := scenario.existing
	if id == "" {
		args := []string{"session", "new", "--agent", scenario.agent, "--workspace", scenario.project,
			"--name", scenario.name, "--json"}
		if scenario.parent != "" {
			args = append(args, "--parent", r.ids[scenario.parent])
		}
		output, err := r.compozyOutput(ctx, args...)
		if err != nil {
			return fmt.Errorf("demo seed: create %q: %w", scenario.key, err)
		}
		var created struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(output, &created); err != nil || created.ID == "" {
			return fmt.Errorf("demo seed: read created session %q: %w: %s", scenario.key, err, output)
		}
		id = created.ID
		if err := r.recordCreated(id); err != nil {
			return err
		}
	}
	r.ids[scenario.key] = id
	return r.prompt(ctx, id, scenario.prompt)
}

// prompt leaves the CLI client attached in the background; the turn belongs to the daemon.
func (r *liveRun) prompt(ctx context.Context, id, text string) error {
	cmd := r.command(ctx, "session", "prompt", id, text)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("demo seed: prompt session %s: %w", id, err)
	}
	r.mu.Lock()
	r.prompts[cmd] = struct{}{}
	r.mu.Unlock()
	go func() {
		if err := cmd.Wait(); err != nil && ctx.Err() == nil {
			fmt.Fprintln(r.output, "demo seed: prompt client ended:", err)
		}
		r.mu.Lock()
		delete(r.prompts, cmd)
		r.mu.Unlock()
	}()
	return nil
}

// recordCreated remembers a session this driver made, the only ones a later run may archive.
func (r *liveRun) recordCreated(id string) error {
	r.created = append(r.created, id)
	encoded, err := json.Marshal(r.created)
	if err != nil {
		return fmt.Errorf("demo seed: encode live sessions: %w", err)
	}
	if err := fileutil.AtomicWritePrivateFile(filepath.Join(r.options.home, liveOwnedName), encoded); err != nil {
		return fmt.Errorf("demo seed: record live session: %w", err)
	}
	return nil
}

// archivePreviousSessions clears the last run's sessions so a restart does not pile up copies.
// An unreadable list stops startup, since recording new sessions would overwrite it.
func (r *liveRun) archivePreviousSessions(ctx context.Context) error {
	raw, err := os.ReadFile(filepath.Join(r.options.home, liveOwnedName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("demo seed: read live session list: %w", err)
	}
	var previous []string
	if err := json.Unmarshal(raw, &previous); err != nil {
		return fmt.Errorf("demo seed: read live session list: %w", err)
	}
	for _, id := range previous {
		_, err := r.compozyOutput(ctx, "session", "archive", id, "--stop")
		if err == nil || sessionMissing(err) {
			continue
		}
		// Kept in the owned list, so the next run tries this session again.
		r.created = append(r.created, id)
		fmt.Fprintln(r.output, "demo seed: archive previous live session:", err)
	}
	return nil
}

// sessionMissing recognizes a session that is already gone, which no retry can archive.
func sessionMissing(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "session not found") || strings.Contains(message, "session_not_found")
}

// expectedBadge is the state a re-armable scenario holds; waits and delegations are never re-sent.
func expectedBadge(behavior string) string {
	switch behavior {
	case liveHold:
		return "running"
	case liveAsk:
		return "waiting-for-auth"
	case liveClarify:
		return "waiting-for-input"
	default:
		return ""
	}
}

func (r *liveRun) badges(ctx context.Context) (map[string]string, error) {
	badges := map[string]string{}
	args := []string{"session", "list", "--all-workspaces", "--limit", "100", "--json"}
	seen := map[string]bool{}
	for {
		output, err := r.compozyOutput(ctx, args...)
		if err != nil {
			return nil, err
		}
		var listed struct {
			Sessions []struct {
				ID    string `json:"id"`
				Badge string `json:"badge"`
			} `json:"sessions"`
			Page struct {
				Next string `json:"next_cursor"`
			} `json:"page"`
		}
		if err := json.Unmarshal(output, &listed); err != nil {
			return nil, fmt.Errorf("demo seed: read session list: %w", err)
		}
		for _, session := range listed.Sessions {
			badges[session.ID] = session.Badge
		}
		cursor := listed.Page.Next
		if cursor == "" {
			return badges, nil
		}
		if seen[cursor] {
			return nil, errors.New("demo seed: repeated session cursor")
		}
		seen[cursor] = true
		args = append(args[:6], "--cursor", cursor)
	}
}

type liveState struct {
	waitingSince, endedAt time.Time
}

func (s *liveState) rearm(behavior, badge string, now time.Time, delay time.Duration) bool {
	expected := expectedBadge(behavior)
	if expected == "" {
		return false
	}
	if badge == expected {
		if s.waitingSince.IsZero() || !s.endedAt.IsZero() {
			s.waitingSince = now
		}
		s.endedAt = time.Time{}
		return false
	}
	if s.endedAt.IsZero() {
		s.endedAt = now
	}
	// The first poll can observe a five-minute permission up to one interval late.
	if behavior == liveAsk && !s.waitingSince.IsZero() &&
		s.endedAt.Sub(s.waitingSince) >= 5*time.Minute-liveRearmInterval {
		return true
	}
	return now.Sub(s.endedAt) >= delay
}

func (r *liveRun) rearmScenario(ctx context.Context, scenario liveScenario) error {
	id := r.ids[scenario.key]
	if scenario.behavior != liveAsk && scenario.behavior != liveClarify {
		return r.prompt(ctx, id, scenario.prompt)
	}
	if id != "" {
		if _, err := r.compozyOutput(ctx, "session", "archive", id, "--stop"); err != nil && !sessionMissing(err) {
			return fmt.Errorf("demo seed: archive previous request: %w", err)
		}
		r.created = slices.DeleteFunc(r.created, func(previous string) bool { return previous == id })
		delete(r.ids, scenario.key)
	}
	return r.startScenario(ctx, scenario)
}

func (r *liveRun) holdUntilDone(ctx context.Context) error {
	scenarios := r.options.scenarios()
	states := make([]liveState, len(scenarios))
	ticker := time.NewTicker(liveRearmInterval)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		badges, err := r.badges(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			failures++
			if failures >= 3 {
				return fmt.Errorf("demo seed: three consecutive daemon checks failed: %w", err)
			}
			fmt.Fprintln(r.output, "demo seed: live check failed:", err)
			continue
		}
		failures = 0
		now := time.Now()
		for i, scenario := range scenarios {
			if !states[i].rearm(scenario.behavior, badges[r.ids[scenario.key]], now, r.options.rearmDelay) {
				continue
			}
			if err := r.rearmScenario(ctx, scenario); err != nil {
				fmt.Fprintln(r.output, err)
				continue
			}
			states[i] = liveState{}
		}
	}
}

func (r *liveRun) shutdown(ctx context.Context) {
	r.mu.Lock()
	for cmd := range r.prompts {
		if cmd.Process != nil {
			if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				fmt.Fprintln(r.output, "demo seed: stop prompt client:", err)
			}
		}
	}
	r.mu.Unlock()
	limited, cancel := context.WithTimeout(ctx, liveStopLimit)
	defer cancel()
	if output, err := r.command(limited, "daemon", "stop").CombinedOutput(); err != nil {
		fmt.Fprintf(r.output, "demo seed: stop daemon: %v: %s\n", err, output)
	}
}
