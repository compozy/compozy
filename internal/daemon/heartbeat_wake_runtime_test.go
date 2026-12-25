package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestHeartbeatWakeHealthReader(t *testing.T) {
	t.Parallel()

	t.Run("Should translate missing sessions into heartbeat wake decisions", func(t *testing.T) {
		t.Parallel()

		reader := heartbeatWakeHealthReader{reader: sessionMissingHealthReader{}}
		_, err := reader.GetSessionHealth(testutil.Context(t), "sess-missing")
		if !errors.Is(err, heartbeat.ErrSessionHealthNotFound) {
			t.Fatalf("GetSessionHealth() error = %v, want ErrSessionHealthNotFound", err)
		}
	})
}

func (f *fakeSessionManager) GetSessionHealth(
	_ context.Context,
	sessionID string,
) (heartbeat.SessionHealth, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.healthRows == nil {
		return heartbeat.SessionHealth{}, fmt.Errorf("fake: session health: %w", heartbeat.ErrSessionHealthNotFound)
	}
	health, ok := f.healthRows[sessionID]
	if !ok {
		return heartbeat.SessionHealth{}, fmt.Errorf("fake: session health: %w", heartbeat.ErrSessionHealthNotFound)
	}
	return health, nil
}

type sessionMissingHealthReader struct{}

func (sessionMissingHealthReader) GetSessionHealth(
	context.Context,
	string,
) (heartbeat.SessionHealth, error) {
	return heartbeat.SessionHealth{}, fmt.Errorf("fake: %w", session.ErrSessionNotFound)
}

func TestTimerPolicy(t *testing.T) {
	// Invariant: a resolved policy over the daemon limit retains its cause and gates the timer.
	// Owner: daemon timer policy; canonical suite: TestTimerPolicy.
	t.Run("Should report the invalid check-in limit and gate the timer", func(t *testing.T) {
		t.Parallel()
		limit := 10000
		fixture := timerPolicyBoundsFixture{checkIns: heartbeat.CheckInsPolicy{MaxToolCalls: &limit}}
		_, err := resolveTimerPolicy(t.Context(), fixture, heartbeat.AuthoringTarget{
			CheckInLimits: &heartbeat.CheckInLimits{MaxToolCalls: 25, MaxWriteCalls: 5},
		})
		if !errors.Is(err, heartbeat.ErrInvalid) || !strings.Contains(err.Error(), "max_tool_calls") {
			t.Errorf("invalid timer policy = %v, want ErrInvalid with max_tool_calls", err)
		}
	})

	t.Run("Should default a user-level agent that lives outside the workspace", func(t *testing.T) {
		t.Parallel()
		agentDir := t.TempDir()
		path := filepath.Join(agentDir, "AGENT.md")
		if err := os.WriteFile(path, []byte("Agent"), 0600); err != nil {
			t.Fatal(err)
		}
		cfg := compozyconfig.DefaultHeartbeatConfig()
		cfg.Enabled = true
		policy, err := resolveTimerPolicy(
			t.Context(),
			nil,
			heartbeat.AuthoringTarget{WorkspaceRoot: t.TempDir(), AgentPath: path, Config: cfg},
		)
		if err != nil {
			t.Fatal(err)
		}
		if !policy.Enabled || policy.Present {
			t.Fatalf("policy=%+v", policy)
		}
	})

	t.Run("Should default an absent timer policy without changing legacy resolution", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := filepath.Join(root, "AGENT.md")
		if err := os.WriteFile(path, []byte("Agent"), 0600); err != nil {
			t.Fatal(err)
		}
		cfg := compozyconfig.DefaultHeartbeatConfig()
		cfg.Enabled = true
		target := heartbeat.AuthoringTarget{WorkspaceRoot: root, AgentPath: path, Config: cfg}
		timer, err := resolveTimerPolicy(t.Context(), nil, target)
		if err != nil {
			t.Fatal(err)
		}
		if !timer.Enabled || timer.Present {
			t.Fatalf("timer=%+v", timer)
		}
		legacy, err := heartbeat.Resolve(
			t.Context(),
			heartbeat.ResolveRequest{WorkspaceRoot: root, AgentPath: path, Config: cfg},
		)
		if err != nil {
			t.Fatal(err)
		}
		if legacy.Present || legacy.Active {
			t.Fatalf("legacy=%+v", legacy)
		}
	})
	t.Run("Should preserve an explicitly disabled policy", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := filepath.Join(root, "AGENT.md")
		if err := os.WriteFile(path, []byte("Agent"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(root, "HEARTBEAT.md"),
			[]byte("---\nversion: 1\nenabled: false\n---\n"),
			0600,
		); err != nil {
			t.Fatal(err)
		}
		cfg := compozyconfig.DefaultHeartbeatConfig()
		cfg.Enabled = true
		policy, err := resolveTimerPolicy(
			t.Context(),
			nil,
			heartbeat.AuthoringTarget{WorkspaceRoot: root, AgentPath: path, Config: cfg},
		)
		if err != nil {
			t.Fatal(err)
		}
		if policy.Enabled || !policy.Present {
			t.Fatalf("policy=%+v", policy)
		}
	})
}

type timerPolicyBoundsFixture struct {
	checkIns heartbeat.CheckInsPolicy
}

func (f timerPolicyBoundsFixture) ResolveHeartbeatPolicy(
	context.Context, heartbeat.AuthoringTarget,
) (heartbeat.ResolvedPolicy, bool, error) {
	return heartbeat.ResolvedPolicy{Frontmatter: heartbeat.Frontmatter{CheckIns: f.checkIns}}, true, nil
}

func TestHeartbeatScriptCollection(t *testing.T) {
	t.Run("Should poll approved scripts without writes during dry runs [IT-008 IT-006 UT-041]", func(t *testing.T) {
		t.Parallel()
		db := openDaemonTestGlobalDB(t)
		repo := db.Instances()
		now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
		_, err := db.DB().
			ExecContext(t.Context(), `INSERT INTO agent_instances (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at) VALUES ('poll-test',?,'coder','paused','human','operator',?,?)`, store.DefaultProfileID, store.FormatTimestamp(now), store.FormatTimestamp(now))
		if err != nil {
			t.Fatal(err)
		}
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "sources"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, "sources", "poll"),
			[]byte(
				"#!/bin/sh\ncat >/dev/null\nprintf '{\"items\":[{\"key\":\"1\",\"title\":\"new\"}],\"state\":{\"cursor\":1}}'\n",
			),
			0700,
		); err != nil {
			t.Fatal(err)
		}
		_, hash, err := source.ReadScript(dir, "poll")
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.ApproveScript(t.Context(), store.DefaultProfileID, dir, "poll", hash, "cli", now); err != nil {
			t.Fatal(err)
		}
		target := heartbeat.CheckTarget{
			DefinitionDir: dir,
			RootDir:       dir,
			Instance: agentinstance.Instance{
				ID:        "poll-test",
				ProfileID: store.DefaultProfileID,
				AgentName: "coder",
			},
			Policy: heartbeat.ResolvedPolicy{
				Preferences: heartbeat.Preferences{
					MinInterval: time.Hour,
					Context:     heartbeat.ContextProjection{Sources: []source.Ref{{ID: "s", Script: "poll"}}},
				},
			},
		}
		cfg := compozyconfig.DefaultHeartbeatSourcesConfig()
		cfg.Timeout = 10 * time.Second
		environment := instanceCheckEnvironment{
			instances:         repo,
			sourceConfig:      cfg,
			sourceNow:         func() time.Time { return now },
			sourceMaxInterval: 24 * time.Hour,
		}
		for range 2 {
			batch, err := environment.PollSources(t.Context(), &target, true)
			if err != nil || len(batch.Sources) != 1 || batch.Sources[0].Err != nil ||
				len(batch.Sources[0].Result.Items) != 1 {
				t.Fatalf("batch=%+v err=%v", batch, err)
			}
		}
		var rows int
		if err := db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM agent_instance_source_states WHERE instance_id='poll-test'").
			Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if rows != 0 {
			t.Fatalf("dry run wrote %d rows", rows)
		}
		batch, err := environment.PollSources(t.Context(), &target, false)
		if err != nil || len(batch.Sources) != 1 || batch.Sources[0].Err != nil {
			t.Fatalf("batch=%+v err=%v", batch, err)
		}
		states, err := repo.SourceStates(t.Context(), "poll-test", target.Policy.Preferences.Context.Sources, true, now)
		if err != nil || states[0].LastItemCount != 1 || len(states[0].State) != 0 {
			t.Fatalf("states=%+v err=%v", states, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sources", "poll"), []byte("#!/bin/sh\nexit 3\n"), 0700); err != nil {
			t.Fatal(err)
		}
		_, hash, err = source.ReadScript(dir, "poll")
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.ApproveScript(t.Context(), store.DefaultProfileID, dir, "poll", hash, "cli", now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Hour)
		for attempt := range 4 {
			batch, err = environment.PollSources(t.Context(), &target, false)
			if err != nil || batch.Sources[0].FailureStreak != int64(attempt+1) || batch.Sources[0].Err == nil ||
				batch.Sources[0].Err.Code != "source_exit_nonzero" {
				t.Fatalf("failure=%+v err=%v", batch, err)
			}
			states, err = repo.SourceStates(
				t.Context(),
				"poll-test",
				target.Policy.Preferences.Context.Sources,
				true,
				now,
			)
			if err != nil {
				t.Fatal(err)
			}
			expected := now.Add(time.Hour * time.Duration(1<<attempt))
			if !states[0].NextPollAt.Equal(expected) {
				t.Fatalf("next=%v expected=%v", states[0].NextPollAt, expected)
			}
			facts := batch.DigestItems(3)
			if (len(facts) == 1) != (attempt >= 2) {
				t.Fatalf("failure facts=%+v", facts)
			}
			now = expected
		}
		if err := os.WriteFile(
			filepath.Join(dir, "sources", "poll"),
			[]byte("#!/bin/sh\necho '{\"items\":[]}'\n"),
			0700,
		); err != nil {
			t.Fatal(err)
		}
		_, hash, err = source.ReadScript(dir, "poll")
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.ApproveScript(t.Context(), store.DefaultProfileID, dir, "poll", hash, "cli", now); err != nil {
			t.Fatal(err)
		}
		batch, err = environment.PollSources(t.Context(), &target, false)
		if err != nil || batch.Sources[0].Err != nil || batch.Sources[0].FailureStreak != 0 {
			t.Fatalf("recovery=%+v err=%v", batch, err)
		}
	})
}
