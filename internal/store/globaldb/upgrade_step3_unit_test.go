package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/actor"
	compozyconfig "github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
)

func TestDetectRetiredPreClaimHooks(t *testing.T) {
	t.Parallel()

	t.Run("Should ignore prose body and disabled hooks while detecting real TOML and AGENT.md frontmatter", func(
		t *testing.T,
	) {
		t.Parallel()

		root := t.TempDir()
		homeDir := filepath.Join(root, "home")
		wsRoot := filepath.Join(root, "workspace")
		extraDir := filepath.Join(root, "extra-root")

		// Prose body mention in AGENT.md MUST NOT trigger a false positive.
		proseAgent := filepath.Join(homeDir, "agents", "reviewer", "AGENT.md")
		writeUpgradeHookFixtureFile(t, proseAgent, `---
name: reviewer
description: Reviews code
---
Do not configure task.run.pre_claim in new workspaces; it was retired in v0.9.
`)

		// Disabled hook in config.toml MUST NOT trigger a false positive.
		disabledConfig := filepath.Join(homeDir, compozyconfig.ConfigName)
		writeUpgradeHookFixtureFile(t, disabledConfig, `
[[hooks.declarations]]
name = "disabled-pre-claim"
event = "task.run.pre_claim"
mode = "sync"
enabled = false
`)

		// Valid profile agent frontmatter hook MUST be detected.
		profileAgent := filepath.Join(homeDir, "profiles", "work", "agents", "gatekeeper", "AGENT.md")
		writeUpgradeHookFixtureFile(t, profileAgent, `---
name: gatekeeper
hooks:
  - name: profile-pre-claim
    event: task.run.pre_claim
    mode: sync
    command: /bin/true
---
Body text.
`)

		// Valid workspace config with 2 enabled hooks and 1 disabled hook MUST count 2 declarations across 1 file.
		wsConfig := filepath.Join(wsRoot, compozyconfig.DirName, compozyconfig.ConfigName)
		writeUpgradeHookFixtureFile(t, wsConfig, `
[[hooks.declarations]]
name = "ws-pre-claim-1"
event = "task.run.pre_claim"
mode = "sync"

[[hooks.declarations]]
name = "ws-pre-claim-2"
event = "task.run.pre_claim"
mode = "sync"

[[hooks.declarations]]
name = "ws-pre-claim-disabled"
event = "task.run.pre_claim"
mode = "sync"
enabled = false
`)

		// Valid add_dirs agent frontmatter hook MUST be detected.
		extraAgent := filepath.Join(extraDir, compozyconfig.DirName, "agents", "extra", "AGENT.md")
		writeUpgradeHookFixtureFile(t, extraAgent, `---
name: extra
hooks:
  - name: extra-pre-claim
    event: task.run.pre_claim
    mode: sync
    command: /bin/true
---
`)

		workspaces := []upgradeWorkspaceRootSpec{
			{
				RootDir: wsRoot,
				AddDirs: []string{extraDir},
			},
		}

		count, hits := detectRetiredPreClaimHooks(homeDir, workspaces)
		if count != 4 || len(hits) != 3 {
			t.Fatalf("detectRetiredPreClaimHooks() = (%d, %v), want count=4 across 3 files", count, hits)
		}
		hitSet := make(map[string]bool, len(hits))
		for _, h := range hits {
			hitSet[h] = true
		}
		for _, want := range []string{profileAgent, wsConfig, extraAgent} {
			if !hitSet[want] {
				t.Errorf("missing expected hit %q in %v", want, hits)
			}
		}
		for _, unwanted := range []string{proseAgent, disabledConfig} {
			if hitSet[unwanted] {
				t.Errorf("unexpected false positive hit %q in %v", unwanted, hits)
			}
		}
	})
}

func TestRewriteNonTerminalResumeMetadataPreserves64BitIntegers(t *testing.T) {
	t.Parallel()

	const raw = `{"generation":1,"node_id":"work","item_index":0,"epoch":2,` +
		`"resume_from_task_run_id":"run-prev-1","big_id":9007199254740993,` +
		`"nested":{"neg_id":-9007199254740993,"float_val":1.5}}`

	rawNull := sql.NullString{String: raw, Valid: true}
	_, obj, err := parseUpgradeCellIdentity(rawNull)
	if err != nil {
		t.Fatalf("parseUpgradeCellIdentity() error = %v", err)
	}
	rewritten, err := rewriteNonTerminalResumeMetadata(rawNull, obj, true)
	if err != nil {
		t.Fatalf("rewriteNonTerminalResumeMetadata() error = %v", err)
	}
	if !rewritten.Valid || rewritten.String == raw {
		t.Fatalf("rewriteNonTerminalResumeMetadata() = %#v, want valid changed JSON", rewritten)
	}
	if strings.Contains(rewritten.String, "resume_from_task_run_id") {
		t.Fatalf("rewritten metadata still contains legacy key: %s", rewritten.String)
	}
	if !strings.Contains(rewritten.String, `"resume_from_execution_id":"run-prev-1"`) {
		t.Fatalf("rewritten metadata missing renamed key: %s", rewritten.String)
	}
	if !strings.Contains(rewritten.String, `"big_id":9007199254740993`) {
		t.Fatalf("64-bit integer precision lost in rewritten metadata: %s", rewritten.String)
	}
	if !strings.Contains(rewritten.String, `"neg_id":-9007199254740993`) {
		t.Fatalf("negative 64-bit integer precision lost in rewritten metadata: %s", rewritten.String)
	}
	if !json.Valid([]byte(rewritten.String)) {
		t.Fatalf("rewritten metadata is not valid JSON: %s", rewritten.String)
	}
}

func TestTranslateLegacyTerminalCommandIntent(t *testing.T) {
	t.Parallel()

	rawToken, err := actor.NewClaimToken()
	if err != nil {
		t.Fatalf("NewClaimToken() error = %v", err)
	}
	legacy := `{"version":2,"event_ids":["ev-1"],"cancellation":{"request":{"reason":"stop ` +
		rawToken + `","metadata":{"note":"ok"}},"reconcile_task":true,"propagated_from_task_id":"t-1"},` +
		`"stop_required":true,"stop_reason":"cancellation"}`

	translated, err := translateLegacyTerminalCommandIntent(legacy)
	if err != nil {
		t.Fatalf("translateLegacyTerminalCommandIntent() error = %v", err)
	}
	for _, forbidden := range []string{"event_ids", "reconcile_task", "propagated_from_task_id", rawToken} {
		if strings.Contains(translated, forbidden) {
			t.Fatalf("translated intent still contains %q: %s", forbidden, translated)
		}
	}
	if !strings.Contains(translated, `"stop_reason":"cancellation"`) {
		t.Fatalf("translated intent lost stop_reason: %s", translated)
	}
}

func TestBuildUpgradeQuarantineJSONWritesTopLevelReason(t *testing.T) {
	t.Parallel()

	const at = "2026-12-09T12:00:00Z"
	cases := []struct {
		name       string
		existing   sql.NullString
		reasonCode string
		detail     string
	}{
		{
			name:       "retired task gate",
			reasonCode: upgradeQuarantineReasonTaskGate,
			detail:     "open_task_block",
		},
		{
			name:       "unclassified execution",
			reasonCode: upgradeQuarantineReasonUnclassified,
			detail:     "missing_parent_task",
		},
		{
			name: "existing entry without top-level reason",
			existing: sql.NullString{
				String: `{"node_id":"work","input_ref":"loop-run:run-1:node:work:input","episodes":[]}`,
				Valid:  true,
			},
			reasonCode: upgradeQuarantineReasonTaskGate,
			detail:     "unresolved_task_dependency",
		},
	}

	for _, tc := range cases {
		t.Run("Should write top-level reason for "+tc.name, func(t *testing.T) {
			t.Parallel()

			entryJSON, eventJSON, err := buildUpgradeQuarantineJSON(
				tc.existing, "run-1", 1, "work", 0, 1, tc.reasonCode, tc.detail, at,
			)
			if err != nil {
				t.Fatalf("buildUpgradeQuarantineJSON() error = %v", err)
			}
			var raw map[string]any
			if err := json.Unmarshal([]byte(entryJSON), &raw); err != nil {
				t.Fatalf("json.Unmarshal(entryJSON) error = %v", err)
			}
			if got, _ := raw["reason"].(string); got != tc.reasonCode {
				t.Fatalf("entry top-level reason = %q, want %q (json=%s)", got, tc.reasonCode, entryJSON)
			}
			decoded, err := looppkg.DecodeQuarantineEntry(json.RawMessage(entryJSON))
			if err != nil {
				t.Fatalf("DecodeQuarantineEntry() error = %v", err)
			}
			if decoded.Reason != tc.reasonCode {
				t.Fatalf("DecodeQuarantineEntry().Reason = %q, want %q", decoded.Reason, tc.reasonCode)
			}
			if len(decoded.Episodes) != 1 || len(decoded.Episodes[0].Attempts) != 1 {
				t.Fatalf("DecodeQuarantineEntry().Episodes = %+v, want 1 episode with 1 attempt", decoded.Episodes)
			}
			if !strings.Contains(eventJSON, `"reason":"`+tc.reasonCode+`"`) {
				t.Fatalf("eventJSON missing reason %q: %s", tc.reasonCode, eventJSON)
			}
		})
	}
}

func writeUpgradeHookFixtureFile(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll(%q): %v", path, err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile(%q): %v", path, err)
	}
}

func TestWithUpgradeHooksOption(t *testing.T) {
	t.Parallel()

	t.Run("Should override default upgrade hooks when configured", func(t *testing.T) {
		t.Parallel()
		called := false
		cfg := newOpenConfig([]OpenOption{withUpgradeHooks(UpgradeGateHooks{
			Step5PostMigration: func(context.Context, *sql.DB, *UpgradeStep3Baseline) error {
				called = true
				return nil
			},
		})})
		hooks := cfg.effectiveUpgradeHooks()
		if hooks.Step5PostMigration == nil {
			t.Fatal("effectiveUpgradeHooks().Step5PostMigration = nil, want configured hook")
		}
		if err := hooks.Step5PostMigration(t.Context(), nil, nil); err != nil || !called {
			t.Fatalf("Step5PostMigration() called=%t err=%v, want true nil", called, err)
		}
	})
}
