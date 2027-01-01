package config

import (
	"bytes"
	"errors"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	automationpkg "github.com/compozy/compozy/internal/automation/model"
)

func TestLoadParsesAutomationConfigAndAppliesConfigSourceDefaults(t *testing.T) {
	workspaceRoot, homePaths := prepareAutomationConfigTestEnv(t)
	writeFile(t, homePaths.ConfigFile, `
[automation]
timezone = "UTC"
max_concurrent_jobs = 7
default_fire_limit = { max = 9, window = "30m" }

[automation.prechecks]
enabled = false
max_concurrent = 2
timeout = "1m"

[automation.suggestions]
pending_cap = 4

[[automation.jobs]]
scope = "workspace"
name = "health-check"
workspace = "/repo"
schedule = { mode = "every", interval = "30m" }
agent = "monitor"
prompt = "Check system health"
precheck = { kind = "file", with = { path = "health.txt" } }

[[automation.triggers]]
scope = "workspace"
name = "post-run"
event = "session.stopped"
filter_rules = [{ field = "result", op = "exists", value = ["true"] }]
workspace = "/repo"
agent = "summarizer"
prompt = "Summarize {{ index .Data \"session_id\" }}"
`)

	cfg, err := Load(WithWorkspaceRoot(workspaceRoot))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Automation.Jobs[0].Precheck == nil || cfg.Automation.Jobs[0].Precheck.With["path"] != "health.txt" ||
		len(cfg.Automation.Triggers[0].FilterRules) != 1 {
		t.Fatal("missing automation source settings")
	}
	wantChecks := DefaultAutomationPrechecks()
	wantChecks.Enabled = false
	wantChecks.MaxConcurrent = 2
	wantChecks.Timeout = "1m"
	if cfg.Automation.Prechecks != wantChecks {
		t.Fatalf("prechecks = %+v", cfg.Automation.Prechecks)
	}
	if got, want := cfg.Automation.Timezone, "UTC"; got != want {
		t.Fatalf("Automation.Timezone = %q, want %q", got, want)
	}
	if got, want := cfg.Automation.MaxConcurrentJobs, 7; got != want {
		t.Fatalf("Automation.MaxConcurrentJobs = %d, want %d", got, want)
	}
	if got, want := cfg.Automation.DefaultFireLimit.Max, 9; got != want {
		t.Fatalf("Automation.DefaultFireLimit.Max = %d, want %d", got, want)
	}
	if got, want := cfg.Automation.Suggestions.PendingCap, 4; got != want {
		t.Fatalf("Automation.Suggestions.PendingCap = %d, want %d", got, want)
	}
	if got, want := len(cfg.Automation.Jobs), 1; got != want {
		t.Fatalf("len(Automation.Jobs) = %d, want %d", got, want)
	}
	if got, want := len(cfg.Automation.Triggers), 1; got != want {
		t.Fatalf("len(Automation.Triggers) = %d, want %d", got, want)
	}

	job := cfg.Automation.Jobs[0]
	if got, want := job.Scope, "workspace"; string(got) != want {
		t.Fatalf("job.Scope = %q, want %q", got, want)
	}
	if got, want := job.Workspace, "/repo"; got != want {
		t.Fatalf("job.Workspace = %q, want %q", got, want)
	}
	if got, want := string(job.Source), "config"; got != want {
		t.Fatalf("job.Source = %q, want %q", got, want)
	}
	if got, want := string(job.Retry.Strategy), "none"; got != want {
		t.Fatalf("job.Retry.Strategy = %q, want %q", got, want)
	}
	if got, want := job.FireLimit.Window, "30m"; got != want {
		t.Fatalf("job.FireLimit.Window = %q, want %q", got, want)
	}

	trigger := cfg.Automation.Triggers[0]
	if got, want := trigger.Scope, "workspace"; string(got) != want {
		t.Fatalf("trigger.Scope = %q, want %q", got, want)
	}
	if got, want := trigger.Workspace, "/repo"; got != want {
		t.Fatalf("trigger.Workspace = %q, want %q", got, want)
	}
	if got, want := string(trigger.Source), "config"; got != want {
		t.Fatalf("trigger.Source = %q, want %q", got, want)
	}
	if !trigger.Enabled {
		t.Fatal("trigger.Enabled = false, want true")
	}
	if got, want := trigger.FireLimit.Max, 9; got != want {
		t.Fatalf("trigger.FireLimit.Max = %d, want %d", got, want)
	}
}

func TestLoadRejectsAutomationScopeWorkspaceInvariants(t *testing.T) {
	testCases := []struct {
		name     string
		contents string
		wantErr  string
	}{
		{
			name: "global with workspace binding",
			contents: `
[[automation.jobs]]
scope = "global"
name = "health-check"
schedule = { mode = "every", interval = "30m" }
agent = "monitor"
workspace = "/repo"
prompt = "Check system health"
`,
			wantErr: "automation.jobs[0].workspace",
		},
		{
			name: "workspace without binding",
			contents: `
[[automation.triggers]]
scope = "workspace"
name = "post-run"
event = "session.stopped"
agent = "summarizer"
prompt = "Summarize {{ .Kind }}"
`,
			wantErr: "automation.triggers[0].workspace",
		},
	}

	workspaceRoot, homePaths := prepareAutomationConfigTestEnv(t)
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, homePaths.ConfigFile, tc.contents)

			_, err := Load(WithWorkspaceRoot(workspaceRoot))
			if err == nil {
				t.Fatal("Load() error = nil, want non-nil")
			}
			if got := err.Error(); !strings.Contains(got, tc.wantErr) {
				t.Fatalf("Load() error = %q, want substring %q", got, tc.wantErr)
			}
		})
	}
}

func TestLoadRejectsAutomationWebhookFieldMismatches(t *testing.T) {
	t.Setenv("COMPOZY_AUTOMATION_WEBHOOK_SECRET", "super-secret")

	testCases := []struct {
		name     string
		contents string
		wantErr  string
	}{
		{
			name: "non webhook trigger with endpoint slug",
			contents: `
[[automation.triggers]]
scope = "global"
name = "post-run"
event = "session.stopped"
agent = "summarizer"
prompt = "Summarize {{ .Kind }}"
endpoint_slug = "deploy-review"
`,
			wantErr: "endpoint_slug",
		},
		{
			name: "webhook trigger without endpoint slug",
			contents: `
[[automation.triggers]]
scope = "global"
name = "deploy"
	event = "webhook"
	agent = "summarizer"
	prompt = "Review {{ index .Data \"payload\" }}"
	webhook_secret_ref = "env:COMPOZY_AUTOMATION_WEBHOOK_SECRET"
	`,
			wantErr: "endpoint_slug",
		},
		{
			name: "webhook trigger without secret ref",
			contents: `
[[automation.triggers]]
scope = "global"
name = "deploy"
event = "webhook"
endpoint_slug = "deploy-review"
agent = "summarizer"
prompt = "Review {{ index .Data \"payload\" }}"
`,
			wantErr: "webhook_secret_ref",
		},
		{
			name: "non webhook trigger with secret ref",
			contents: `
[[automation.triggers]]
scope = "global"
name = "post-run"
	event = "session.stopped"
	agent = "summarizer"
	prompt = "Summarize {{ .Kind }}"
	webhook_secret_ref = "env:COMPOZY_AUTOMATION_WEBHOOK_SECRET"
	`,
			wantErr: "webhook_secret_ref",
		},
		{
			name: "webhook trigger with invalid secret ref",
			contents: `
[[automation.triggers]]
scope = "global"
name = "deploy"
event = "webhook"
	endpoint_slug = "deploy-review"
	agent = "summarizer"
	prompt = "Review {{ index .Data \"payload\" }}"
	webhook_secret_ref = "vault:mcp/wrong/webhook-secret"
	`,
			wantErr: "webhook_secret_ref",
		},
	}

	workspaceRoot, homePaths := prepareAutomationConfigTestEnv(t)
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, homePaths.ConfigFile, tc.contents)

			_, err := Load(WithWorkspaceRoot(workspaceRoot))
			if err == nil {
				t.Fatal("Load() error = nil, want non-nil")
			}
			if got := err.Error(); !strings.Contains(got, tc.wantErr) {
				t.Fatalf("Load() error = %q, want substring %q", got, tc.wantErr)
			}
		})
	}
}

func TestLoadRejectsInvalidAutomationPolicies(t *testing.T) {
	testCases := []struct {
		name     string
		contents string
		wantErr  string
	}{
		{
			name: "Should reject a non-positive suggestion pending cap",
			contents: `
[automation.suggestions]
pending_cap = 0
`,
			wantErr: "automation.suggestions.pending_cap must be positive",
		},
		{
			name: "Should reject an unsupported schedule mode",
			contents: `
[[automation.jobs]]
scope = "global"
name = "health-check"
schedule = { mode = "later", interval = "30m" }
agent = "monitor"
prompt = "Check system health"
`,
			wantErr: "schedule.mode",
		},
		{
			name: "Should reject malformed retry settings",
			contents: `
[[automation.jobs]]
scope = "global"
name = "health-check"
schedule = { mode = "every", interval = "30m" }
agent = "monitor"
prompt = "Check system health"
retry = { strategy = "backoff", max_retries = 0, base_delay = "2s" }
`,
			wantErr: "retry.max_retries",
		},
		{
			name: "Should reject a malformed fire limit window",
			contents: `
[[automation.triggers]]
scope = "global"
name = "post-run"
event = "session.stopped"
agent = "summarizer"
prompt = "Summarize {{ .Kind }}"
fire_limit = { max = 2, window = "later" }
`,
			wantErr: "fire_limit.window",
		},
		{
			name:     "Should reject an invalid automation time zone",
			contents: "[automation]\ntimezone = \"Mars/Olympus\"\n",
			wantErr:  "automation.timezone is invalid",
		},
		{
			name:     "Should reject an invalid global time zone",
			contents: "[defaults]\ntimezone = \"Mars/Olympus\"\n",
			wantErr:  "defaults.timezone is invalid",
		},
		{
			name: "Should reject a trigger event without an activation producer",
			contents: `
[[automation.triggers]]
scope = "global"
name = "loop-terminal"
event = "loop.terminal"
agent = "reviewer"
prompt = "Review {{ .Kind }}"
`,
			wantErr: "no activation producer",
		},
	}

	workspaceRoot, homePaths := prepareAutomationConfigTestEnv(t)
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, homePaths.ConfigFile, tc.contents)

			_, err := Load(WithWorkspaceRoot(workspaceRoot))
			if err == nil {
				t.Fatal("Load() error = nil, want non-nil")
			}
			if got := err.Error(); !strings.Contains(got, tc.wantErr) {
				t.Fatalf("Load() error = %q, want substring %q", got, tc.wantErr)
			}
		})
	}
}

// Invariant: agents get defaults.timezone, else an explicit automation.timezone, else the host
// zone, else UTC; schedules get an explicit automation.timezone, else defaults.timezone, else UTC,
// so a config without either key keeps evaluating schedules in UTC after upgrade. Reads through the
// admin projection (CLI `config get`, native `compozy__config_get`) report the effective schedule
// zone at automation.timezone, and a profile or workspace defaults.timezone is ignored.
// Owning layer: config loader boundary; canonical automation load/validation suite.
func TestLoadResolvesUserAndScheduleTimezones(t *testing.T) {
	// not parallel: each case controls TZ and COMPOZY_HOME.
	for _, tc := range []struct {
		name         string
		hostTZ       string
		contents     string
		workspace    string
		wantUser     string
		wantSchedule string
	}{
		{
			name:         "Should keep UTC schedules and give agents the host zone without either key",
			hostTZ:       "Asia/Tokyo",
			wantUser:     "Asia/Tokyo",
			wantSchedule: "UTC",
		},
		{
			name:         "Should give agents UTC when neither key is set and host detection fails",
			hostTZ:       "Invalid/Zone",
			wantUser:     "UTC",
			wantSchedule: "UTC",
		},
		{
			name:         "Should give agents an explicit automation zone when the global zone is unset",
			hostTZ:       "Asia/Tokyo",
			contents:     "[automation]\ntimezone = \"America/Sao_Paulo\"\n",
			wantUser:     "America/Sao_Paulo",
			wantSchedule: "America/Sao_Paulo",
		},
		{
			name:         "Should let schedules inherit the global zone",
			hostTZ:       "Asia/Tokyo",
			contents:     "[defaults]\ntimezone = \"Europe/Paris\"\n",
			wantUser:     "Europe/Paris",
			wantSchedule: "Europe/Paris",
		},
		{
			name:         "Should ignore a workspace global zone the daemon never reads",
			hostTZ:       "Asia/Tokyo",
			contents:     "[defaults]\ntimezone = \"Europe/Paris\"\n",
			workspace:    "[defaults]\ntimezone = \"America/Sao_Paulo\"\n",
			wantUser:     "Europe/Paris",
			wantSchedule: "Europe/Paris",
		},
		{
			name:         "Should keep loading a process-local automation zone stored by earlier releases",
			hostTZ:       "Asia/Tokyo",
			contents:     "[automation]\ntimezone = \"Local\"\n",
			wantUser:     "Local",
			wantSchedule: "Local",
		},
		{
			name:         "Should keep an automation override beside the global zone",
			hostTZ:       "Asia/Tokyo",
			contents:     "[defaults]\ntimezone = \"Europe/Paris\"\n\n[automation]\ntimezone = \"America/Sao_Paulo\"\n",
			wantUser:     "Europe/Paris",
			wantSchedule: "America/Sao_Paulo",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TZ", tc.hostTZ)
			workspaceRoot, homePaths := prepareAutomationConfigTestEnv(t)
			writeFile(t, homePaths.ConfigFile, tc.contents)
			if tc.workspace != "" {
				writeFile(t, filepath.Join(workspaceRoot, DirName, ConfigName), tc.workspace)
			}

			cfg, err := Load(WithWorkspaceRoot(workspaceRoot))
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got := cfg.UserTimezone(); got != tc.wantUser {
				t.Fatalf("UserTimezone() = %q, want %q", got, tc.wantUser)
			}
			if got := cfg.AutomationTimezone(); got != tc.wantSchedule {
				t.Fatalf("AutomationTimezone() = %q, want %q", got, tc.wantSchedule)
			}
			automation, _ := RedactedConfigMap(&cfg)["automation"].(map[string]any)
			if got := automation["timezone"]; got != tc.wantSchedule {
				t.Fatalf("projected automation.timezone = %#v, want %q", got, tc.wantSchedule)
			}
		})
	}
}

// Invariant: zone keys accept unset, UTC, loadable IANA names, and the "Local" earlier releases
// stored; unloadable names are rejected with the time.LoadLocation failure as an unwrappable cause.
// Owning layer: config validation boundary; canonical automation load/validation suite.
func TestValidateTimezone(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"", "  ", "UTC", "America/Sao_Paulo", "Etc/GMT+3", "Local"} {
		t.Run("Should accept "+strconv.Quote(value), func(t *testing.T) {
			t.Parallel()
			if err := ValidateTimezone("defaults.timezone", value); err != nil {
				t.Fatalf("ValidateTimezone(%q) error = %v, want nil", value, err)
			}
		})
	}

	t.Run("Should keep the load failure as the cause", func(t *testing.T) {
		t.Parallel()
		err := ValidateTimezone("defaults.timezone", "Mars/Olympus")
		validation, ok := errors.AsType[ValidationError](err)
		if !ok || validation.Path != "defaults.timezone" {
			t.Fatalf("ValidateTimezone(Mars/Olympus) error = %#v, want a ValidationError", err)
		}
		if errors.Unwrap(err) == nil {
			t.Fatalf("errors.Unwrap(%v) = nil, want the time.LoadLocation cause", err)
		}
	})
}

func TestConfigAutomationAgentReferencesValidateAtTheirOwningBoundary(t *testing.T) {
	t.Parallel()

	const wantMessage = `agent name "audio designer" must start with a lowercase letter, use only lowercase letters, numbers, hyphens, or underscores, and be at most 106 characters`
	tests := []struct {
		name     string
		validate func() error
		wantPath string
	}{
		{
			name: "Should reject an invalid job agent reference",
			validate: func() error {
				return (AutomationJob{
					Scope:     automationpkg.AutomationScopeGlobal,
					Name:      "health-check",
					AgentName: "audio designer",
					Prompt:    "Check system health",
					Schedule: automationpkg.ScheduleSpec{
						Mode:     automationpkg.ScheduleModeEvery,
						Interval: "30m",
					},
					Retry:     automationpkg.DefaultRetryConfig(),
					FireLimit: automationpkg.DefaultFireLimitConfig(),
					Source:    automationpkg.JobSourceConfig,
				}).Validate("automation.jobs[0]")
			},
			wantPath: "automation.jobs[0].agent",
		},
		{
			name: "Should reject an invalid trigger agent reference",
			validate: func() error {
				return (AutomationTrigger{
					Scope:     automationpkg.AutomationScopeGlobal,
					Name:      "post-run",
					AgentName: "audio designer",
					Prompt:    "Summarize {{ .Kind }}",
					Event:     "session.stopped",
					Retry:     automationpkg.DefaultRetryConfig(),
					FireLimit: automationpkg.DefaultFireLimitConfig(),
					Source:    automationpkg.JobSourceConfig,
				}).Validate("automation.triggers[0]")
			},
			wantPath: "automation.triggers[0].agent",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.validate()
			validationErr, validationErrOK := errors.AsType[ValidationError](err)
			if !validationErrOK {
				t.Fatalf("validation error = %T, want ValidationError", err)
			}
			if got := validationErr.Path; got != tc.wantPath {
				t.Fatalf("validation path = %q, want %q", got, tc.wantPath)
			}
			if got := validationErr.Message; got != wantMessage {
				t.Fatalf("validation message = %q, want %q", got, wantMessage)
			}
		})
	}
}

// Invariant: config-time and manager-time Loop input command rules agree.
// Owning layer: authored configuration; canonical automation load/validation suite.
func TestConfigAutomationLoopInputCommandValidationMatchesManager(t *testing.T) {
	t.Parallel()

	job := func(command string) AutomationJob {
		return AutomationJob{
			Scope:      automationpkg.AutomationScopeWorkspace,
			Name:       "overnight",
			Workspace:  "ws_alpha",
			TargetKind: automationpkg.TargetKindLoop,
			LoopTarget: &automationpkg.LoopTarget{
				WorkspaceID:  "ws_alpha",
				LoopName:     "overnight",
				InputCommand: command,
			},
			Schedule: automationpkg.ScheduleSpec{
				Mode:     automationpkg.ScheduleModeEvery,
				Interval: "24h",
			},
			Retry:     automationpkg.DefaultRetryConfig(),
			FireLimit: automationpkg.DefaultFireLimitConfig(),
			Source:    automationpkg.JobSourceConfig,
		}
	}

	t.Run("Should accept an operator-authored command", func(t *testing.T) {
		t.Parallel()

		if err := job("scripts/next-spec.sh").Validate("automation.jobs[0]"); err != nil {
			t.Fatalf("AutomationJob.Validate() error = %v", err)
		}
	})

	testCases := []struct {
		name    string
		command string
		want    string
	}{
		{
			name:    "Should reject a blank command",
			command: "   ",
			want:    "input_command must not be blank",
		},
		{
			name:    "Should reject a command with a NUL byte",
			command: "scripts/next\x00-spec.sh",
			want:    "input_command must not contain NUL bytes",
		},
		{
			name:    "Should reject a command longer than the contract limit",
			command: "scripts/" + strings.Repeat("a", 4100),
			want:    "input_command must be at most 4096 bytes",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := job(tc.command).Validate("automation.jobs[0]")
			if err == nil {
				t.Fatal("AutomationJob.Validate() error = nil, want command rejection")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("AutomationJob.Validate() error = %q, want substring %q", err, tc.want)
			}
		})
	}
}

func prepareAutomationConfigTestEnv(t *testing.T) (string, HomePaths) {
	t.Helper()

	workspaceRoot := t.TempDir()
	homeRoot := filepath.Join(t.TempDir(), "home")
	t.Setenv("COMPOZY_HOME", homeRoot)

	homePaths, err := ResolveHomePaths()
	if err != nil {
		t.Fatalf("ResolveHomePaths() error = %v", err)
	}
	if err := EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}

	return workspaceRoot, homePaths
}

// Invariant: config preserves instance targets and constrains them to their trigger scope.
// Owning layer: authored configuration; canonical automation load/validation suite.
func TestAutomationInstanceTargets(t *testing.T) {
	t.Run("Should warn once per instance schedule without a delivery mode", func(t *testing.T) {
		var logs bytes.Buffer
		original := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		defer slog.SetDefault(original)
		raw := parsedAutomationJob{
			Name:       "review-default",
			Scope:      "global",
			TargetKind: automationpkg.TargetKindAgent,
			Prompt:     "private instruction",
		}
		defaults := automationpkg.DefaultFireLimitConfig()
		raw.toAutomationJob(defaults)
		raw.TargetKind = automationpkg.TargetKindAgentInstance
		for _, mode := range []string{"check", "act", "report_always"} {
			raw.DeliveryMode = mode
			raw.toAutomationJob(defaults)
		}
		if logs.Len() != 0 {
			t.Fatalf("explicit or non-instance schedule warned: %s", logs.String())
		}
		raw.DeliveryMode = ""
		for _, name := range []string{"review-default", "second-review"} {
			raw.Name = name
			key := [3]string{string(raw.Scope), raw.Workspace, name}
			warnedDeliveryDefaults.Delete(key)
			t.Cleanup(func() { warnedDeliveryDefaults.Delete(key) })
			for range 2 {
				job := raw.toAutomationJob(defaults)
				model := automationpkg.Job{TargetKind: job.TargetKind, DeliveryMode: job.DeliveryMode}
				if job.DeliveryMode != "" || model.EffectiveDeliveryMode() != "check" {
					t.Fatalf("delivery mode changed for %s", name)
				}
			}
			if strings.Count(logs.String(), name) != 1 {
				t.Fatalf("warnings for %s: %s", name, logs.String())
			}
		}
		if strings.Count(logs.String(), "v0.10.0") != 2 || !strings.Contains(logs.String(), "delivery_mode") ||
			strings.Contains(logs.String(), raw.Prompt) {
			t.Fatalf("warnings: %s", logs.String())
		}
	})
	t.Run("Should load a trigger instance target and refuse a cross-scope target", func(t *testing.T) {
		workspaceRoot, homePaths := prepareAutomationConfigTestEnv(t)
		writeFile(t, homePaths.ConfigFile, `
[[automation.triggers]]
scope = "workspace"
name = "event-review"
workspace = "/repo"
event = "ext.acme.changed"
agent = "reviewer"
target_kind = "agent_instance"
target_instance_scope = "/repo"
prompt = "Review {{ index .Data \"change\" }}"
`)
		cfg, err := Load(WithWorkspaceRoot(workspaceRoot))
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Automation.Triggers) != 1 {
			t.Fatalf("triggers: %+v", cfg.Automation.Triggers)
		}
		trigger := cfg.Automation.Triggers[0]
		if trigger.TargetKind != automationpkg.TargetKindAgentInstance || trigger.TargetInstanceScope != "/repo" {
			t.Fatalf("target: %+v", trigger)
		}
		trigger.TargetInstanceScope = "other-workspace"
		if err := trigger.Validate("trigger"); err == nil {
			t.Fatal("cross-scope target accepted")
		}
	})
	t.Run("Should load a trigger instance target without a prompt and check a given prompt", func(t *testing.T) {
		workspaceRoot, homePaths := prepareAutomationConfigTestEnv(t)
		writeFile(t, homePaths.ConfigFile, `
[[automation.triggers]]
scope = "global"
name = "event-review"
event = "ext.acme.changed"
agent = "reviewer"
target_kind = "agent_instance"
`)
		cfg, err := Load(WithWorkspaceRoot(workspaceRoot))
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Automation.Triggers) != 1 {
			t.Fatalf("triggers: %+v", cfg.Automation.Triggers)
		}
		trigger := cfg.Automation.Triggers[0]
		if trigger.TargetKind != automationpkg.TargetKindAgentInstance || trigger.Prompt != "" {
			t.Fatalf("target: %+v", trigger)
		}
		trigger.Prompt = "Review {{ .Unknown"
		if err := trigger.Validate("trigger"); err == nil {
			t.Fatal("invalid prompt template accepted")
		}
		trigger.TargetKind, trigger.Prompt = automationpkg.TargetKindAgent, ""
		if err := trigger.Validate("trigger"); err == nil {
			t.Fatal("agent target without a prompt accepted")
		}
	})
	t.Run(
		"Should load a scheduled instance without a prompt and reject invalid responsibility settings",
		func(t *testing.T) {
			workspaceRoot, homePaths := prepareAutomationConfigTestEnv(t)
			writeFile(t, homePaths.ConfigFile, `
[[automation.jobs]]
scope = "workspace"
workspace = "/repo"
name = "briefing"
target_kind = "agent_instance"
agent = "reviewer"
target_instance_scope = "/repo"
expires_at = "2031-01-01T00:00:00Z"
delivery_mode = "report_always"
respect_quiet_window = false
failure_limit = 3
[automation.jobs.schedule]
mode = "cron"
expr = "0 9 * * *"
timezone = "America/Sao_Paulo"
[[automation.jobs.required_reads]]
id = "thread"
tool = "mcp__fixture__read"
expected_args = {threadId = "A"}
require_complete = true
`)
			cfg, err := Load(WithWorkspaceRoot(workspaceRoot))
			if err != nil {
				t.Fatal(err)
			}
			job := cfg.Automation.Jobs[0]
			if len(job.RequiredReads) != 1 || job.RequiredReads[0].ExpectedArgs["threadId"] != "A" ||
				job.RequiredReads[0].RequireComplete == nil || !*job.RequiredReads[0].RequireComplete ||
				job.DeliveryMode != "report_always" || job.RespectQuietWindow == nil || *job.RespectQuietWindow ||
				job.Schedule.Timezone != "America/Sao_Paulo" || job.ExpiresAt == "" || job.TargetInstanceScope != "/repo" ||
				job.FailureLimit != 3 {
				t.Fatalf("scheduled job: %+v", job)
			}
			acting := job
			acting.Prompt, acting.DeliveryMode = "Write the report.", "act"
			if err := acting.Validate("job"); err != nil {
				t.Fatal(err)
			}
			for _, change := range []func(*AutomationJob){
				func(j *AutomationJob) { j.TargetInstanceScope = "other" },
				func(j *AutomationJob) { j.Schedule.Timezone = "No/Such_Zone" },
				func(j *AutomationJob) { j.DeliveryMode = "unknown" },
				func(j *AutomationJob) { j.ExpiresAt = "yesterday" },
				func(j *AutomationJob) { j.FailureLimit = -1 },
			} {
				invalid := job
				change(&invalid)
				if err := invalid.Validate("job"); err == nil {
					t.Fatalf("accepted %+v", invalid)
				}
			}
		},
	)
}
