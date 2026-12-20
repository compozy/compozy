package cli

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	hookspkg "github.com/compozy/compozy/internal/hooks"
)

func TestHooksListCommandPassesFiltersAndRendersJSON(t *testing.T) {
	t.Parallel()
	t.Run("Should pass filters and the selected profile while rendering JSON", func(t *testing.T) {
		t.Parallel()

		var seenQuery HookCatalogQuery
		deps := newWorkspaceTestDeps(t, &stubClient{
			listProfilesFn: func(context.Context) ([]contract.Profile, error) {
				return []contract.Profile{{ID: "profile-marketing", Name: "marketing", State: "active"}}, nil
			},
			hookCatalogFn: func(ctx context.Context, query HookCatalogQuery) ([]HookCatalogRecord, error) {
				if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "marketing" {
					t.Fatalf("HookCatalog() profile query = %q, want marketing", got)
				}
				seenQuery = query
				return []HookCatalogRecord{{
					Order:        1,
					Name:         "permission-guard",
					Event:        "tool.pre_call",
					Source:       "config",
					SkillSource:  "review-skill",
					Mode:         "sync",
					Required:     true,
					Priority:     10,
					ExecutorKind: "subprocess",
				}}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps,
			"hooks", "list",
			"--workspace", "alpha",
			"--agent", "coder",
			"--event", "tool.pre_call",
			"--source", "config",
			"--mode", "sync",
			"--profile", "marketing",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(hooks list) error = %v", err)
		}

		if seenQuery != (HookCatalogQuery{
			Workspace: "alpha",
			Agent:     "coder",
			Event:     "tool.pre_call",
			Source:    "config",
			Mode:      "sync",
		}) {
			t.Fatalf("HookCatalog() query = %#v, want expected filters", seenQuery)
		}

		var decoded []HookCatalogRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(hooks list) error = %v", err)
		}
		if got, want := len(decoded), 1; got != want {
			t.Fatalf("len(decoded) = %d, want %d", got, want)
		}
		if decoded[0].Name != "permission-guard" || decoded[0].ExecutorKind != "subprocess" {
			t.Fatalf("decoded[0] = %#v, want hook catalog payload", decoded[0])
		}
	})
}

func TestHooksListCommandRendersHumanAndToon(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{
		hookCatalogFn: func(context.Context, HookCatalogQuery) ([]HookCatalogRecord, error) {
			return []HookCatalogRecord{{
				Order:       1,
				Name:        "permission-guard",
				Event:       "tool.pre_call",
				Source:      "config",
				SkillSource: "review-skill",
				Mode:        "sync",
				Required:    true,
				Priority:    10,
			}}, nil
		},
	})

	humanOut, _, err := executeRootCommand(t, deps, "hooks", "list", "-o", "human")
	if err != nil {
		t.Fatalf("executeRootCommand(hooks list human) error = %v", err)
	}
	if !strings.Contains(humanOut, "Hooks") || !strings.Contains(humanOut, "permission-guard") {
		t.Fatalf("human output = %q, want hooks table", humanOut)
	}

	toonOut, _, err := executeRootCommand(t, deps, "hooks", "list", "-o", "toon")
	if err != nil {
		t.Fatalf("executeRootCommand(hooks list toon) error = %v", err)
	}
	if !strings.Contains(toonOut, "hooks[1]{order,name,event,source,skill_source,mode,required,priority,state}:") {
		t.Fatalf("toon output = %q, want TOON header", toonOut)
	}
}

func TestHooksListRendersRetiredHookState(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{
		hookCatalogFn: func(context.Context, HookCatalogQuery) ([]HookCatalogRecord, error) {
			return []HookCatalogRecord{
				{
					Order:                 1,
					Name:                  "legacy-task-done",
					Event:                 "task.completed",
					Source:                "config",
					Mode:                  "async",
					Retired:               true,
					RetirementReplacement: "loop.execution.completed",
				},
				{
					Order:   2,
					Name:    "legacy-no-replacement",
					Event:   "task.review.approved",
					Source:  "config",
					Mode:    "async",
					Retired: true,
				},
			}, nil
		},
	})

	humanOut, _, err := executeRootCommand(t, deps, "hooks", "list", "-o", "human")
	if err != nil {
		t.Fatalf("executeRootCommand(hooks list human) error = %v", err)
	}
	for _, want := range []string{"retired (use loop.execution.completed)", "legacy-no-replacement", "retired"} {
		if !strings.Contains(humanOut, want) {
			t.Fatalf("human output missing %q:\n%s", want, humanOut)
		}
	}

	infoOut, _, err := executeRootCommand(t, deps, "hooks", "info", "legacy-task-done", "-o", "human")
	if err != nil {
		t.Fatalf("executeRootCommand(hooks info human) error = %v", err)
	}
	if !strings.Contains(infoOut, "retired (use loop.execution.completed)") {
		t.Fatalf("hooks info output missing retired state:\n%s", infoOut)
	}
}

func TestHooksInfoCommandReturnsAllMatchesAcrossFormats(t *testing.T) {
	t.Parallel()
	t.Run("Should return every selected-profile match across formats", func(t *testing.T) {
		t.Parallel()

		var seenQuery HookCatalogQuery
		deps := newWorkspaceTestDeps(t, &stubClient{
			listProfilesFn: func(context.Context) ([]contract.Profile, error) {
				return []contract.Profile{{ID: "profile-marketing", Name: "marketing", State: "active"}}, nil
			},
			hookCatalogFn: func(ctx context.Context, query HookCatalogQuery) ([]HookCatalogRecord, error) {
				if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "marketing" {
					t.Fatalf("HookCatalog() profile query = %q, want marketing", got)
				}
				seenQuery = query
				return []HookCatalogRecord{
					{
						Order:        1,
						Name:         "permission-guard",
						Event:        "permission.request",
						Source:       "config",
						Mode:         "sync",
						Required:     true,
						Priority:     10,
						TimeoutMS:    500,
						ExecutorKind: "subprocess",
						Matcher: hookspkg.HookMatcher{
							ToolName: "shell",
						},
						Metadata: map[string]string{"origin": "config"},
					},
					{
						Order:        1,
						Name:         "permission-guard",
						Event:        "tool.pre_call",
						Source:       "skill",
						SkillSource:  "review-skill",
						Mode:         "async",
						Priority:     20,
						ExecutorKind: "native",
						Matcher: hookspkg.HookMatcher{
							AgentName: "coder",
						},
						Metadata: map[string]string{"owner": "team"},
					},
					{
						Order: 1,
						Name:  "other-hook",
						Event: "tool.pre_call",
						Mode:  "sync",
					},
				}, nil
			},
		})

		jsonOut, _, err := executeRootCommand(
			t,
			deps,
			"hooks",
			"info",
			"permission-guard",
			"--workspace",
			"alpha",
			"--profile",
			"marketing",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(hooks info json) error = %v", err)
		}
		if seenQuery.Workspace != "alpha" {
			t.Fatalf("HookCatalog() workspace query = %q, want alpha", seenQuery.Workspace)
		}

		var decoded []HookCatalogRecord
		if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(hooks info) error = %v", err)
		}
		if got, want := len(decoded), 2; got != want {
			t.Fatalf("len(decoded) = %d, want %d", got, want)
		}

		humanOut, _, err := executeRootCommand(
			t,
			deps,
			"hooks",
			"info",
			"permission-guard",
			"--profile",
			"marketing",
			"-o",
			"human",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(hooks info human) error = %v", err)
		}
		if !strings.Contains(humanOut, "Matcher") || !strings.Contains(humanOut, "Metadata") ||
			!strings.Contains(humanOut, "Executor Kind") {
			t.Fatalf("human output = %q, want detail sections", humanOut)
		}

		toonOut, _, err := executeRootCommand(
			t,
			deps,
			"hooks",
			"info",
			"permission-guard",
			"--profile",
			"marketing",
			"-o",
			"toon",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(hooks info toon) error = %v", err)
		}
		if !strings.Contains(
			toonOut,
			"hooks[2]{name,order,event,source,skill_source,mode,required,priority,timeout_ms,executor_kind}:",
		) {
			t.Fatalf("toon output = %q, want hooks array", toonOut)
		}
		if !strings.Contains(toonOut, "matcher[1]{field,value}:") ||
			!strings.Contains(toonOut, "metadata[1]{key,value}:") {
			t.Fatalf("toon output = %q, want matcher/metadata blocks", toonOut)
		}
	})
}

func TestHooksEventsCommandPassesFiltersAndRendersFormats(t *testing.T) {
	t.Parallel()

	var seenQuery HookEventsQuery
	deps := newWorkspaceTestDeps(t, &stubClient{
		hookEventsFn: func(_ context.Context, query HookEventsQuery) ([]HookEventRecord, error) {
			seenQuery = query
			return []HookEventRecord{{
				Event:         "tool.pre_call",
				Family:        "tool",
				SyncEligible:  true,
				PayloadSchema: "ToolPreCallPayload",
				PatchSchema:   "ToolCallPatch",
			}}, nil
		},
	})

	jsonOut, _, err := executeRootCommand(t, deps, "hooks", "events", "--family", "tool", "--sync-only", "-o", "json")
	if err != nil {
		t.Fatalf("executeRootCommand(hooks events json) error = %v", err)
	}
	if seenQuery != (HookEventsQuery{Family: "tool", SyncOnly: true}) {
		t.Fatalf("HookEvents() query = %#v, want expected filters", seenQuery)
	}

	var decoded []HookEventRecord
	if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil {
		t.Fatalf("json.Unmarshal(hooks events) error = %v", err)
	}
	if got, want := len(decoded), 1; got != want {
		t.Fatalf("len(decoded) = %d, want %d", got, want)
	}

	humanOut, _, err := executeRootCommand(t, deps, "hooks", "events", "-o", "human")
	if err != nil {
		t.Fatalf("executeRootCommand(hooks events human) error = %v", err)
	}
	if !strings.Contains(humanOut, "Hook Events") || !strings.Contains(humanOut, "tool.pre_call") {
		t.Fatalf("human output = %q, want events table", humanOut)
	}

	toonOut, _, err := executeRootCommand(t, deps, "hooks", "events", "-o", "toon")
	if err != nil {
		t.Fatalf("executeRootCommand(hooks events toon) error = %v", err)
	}
	if !strings.Contains(toonOut, "events[1]{event,family,sync_eligible,payload_schema,patch_schema}:") {
		t.Fatalf("toon output = %q, want TOON header", toonOut)
	}
}

func TestHooksRunsCommandRequiresSession(t *testing.T) {
	t.Parallel()

	code, _, stderr := executeRootCommandWithExit(t, newWorkspaceTestDeps(t, &stubClient{}), "hooks", "runs")
	if code != 1 {
		t.Fatalf("executeRootCommandWithExit() code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "--session is required") {
		t.Fatalf("stderr = %q, want session validation message", stderr)
	}
}

func TestHooksRunsCommandParsesSinceAndRendersFormats(t *testing.T) {
	t.Parallel()
	t.Run("Should pass the selected profile and render parsed runs across formats", func(t *testing.T) {
		t.Parallel()

		var seenQuery HookRunsQuery
		var seenWorkspace string
		deps := newWorkspaceTestDeps(t, &stubClient{
			listProfilesFn: func(context.Context) ([]contract.Profile, error) {
				return []contract.Profile{{ID: "profile-marketing", Name: "marketing", State: "active"}}, nil
			},
			hookRunsFn: func(ctx context.Context, workspaceRef string, query HookRunsQuery) ([]HookRunRecord, error) {
				if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "marketing" {
					t.Fatalf("HookRuns() profile query = %q, want marketing", got)
				}
				seenWorkspace = workspaceRef
				seenQuery = query
				return []HookRunRecord{{
					HookName:   "permission-guard",
					Event:      "permission.request",
					Outcome:    "failed",
					DurationMS: 12,
					Error:      "boom",
					RecordedAt: time.Date(2026, 4, 3, 11, 59, 0, 0, time.UTC),
				}}, nil
			},
		})

		jsonOut, _, err := executeRootCommand(t, deps,
			"hooks", "runs",
			"--workspace", "ws-workspace",
			"--session", "sess-1",
			"--event", "permission.request",
			"--outcome", "failed",
			"--since", "5m",
			"--last", "2",
			"--profile", "marketing",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(hooks runs json) error = %v", err)
		}
		if seenQuery.Session != "sess-1" || seenQuery.Event != "permission.request" || seenQuery.Outcome != "failed" ||
			seenQuery.Last != 2 {
			t.Fatalf("HookRuns() query = %#v, want session/event/outcome/last", seenQuery)
		}
		if seenWorkspace != "ws-workspace" {
			t.Fatalf("HookRuns() workspace = %q, want ws-workspace", seenWorkspace)
		}
		if want := fixedTestNow.Add(-5 * time.Minute).UTC().Format(time.RFC3339Nano); seenQuery.Since != want {
			t.Fatalf("HookRuns() since = %q, want %q", seenQuery.Since, want)
		}

		var decoded []HookRunRecord
		if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(hooks runs) error = %v", err)
		}
		if got, want := len(decoded), 1; got != want {
			t.Fatalf("len(decoded) = %d, want %d", got, want)
		}

		humanOut, _, err := executeRootCommand(
			t,
			deps,
			"hooks",
			"runs",
			"--workspace",
			"ws-workspace",
			"--session",
			"sess-1",
			"--profile",
			"marketing",
			"-o",
			"human",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(hooks runs human) error = %v", err)
		}
		if !strings.Contains(humanOut, "Hook Runs") || !strings.Contains(humanOut, "permission-guard") ||
			!strings.Contains(humanOut, "12ms") {
			t.Fatalf("human output = %q, want runs table", humanOut)
		}

		toonOut, _, err := executeRootCommand(
			t,
			deps,
			"hooks",
			"runs",
			"--workspace",
			"ws-workspace",
			"--session",
			"sess-1",
			"--profile",
			"marketing",
			"-o",
			"toon",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(hooks runs toon) error = %v", err)
		}
		if !strings.Contains(toonOut, "runs[1]{hook_name,event,outcome,duration_ms,error,recorded_at}:") {
			t.Fatalf("toon output = %q, want TOON header", toonOut)
		}
	})
}

func TestHooksListCollapsesWorkspaceScopedCopies(t *testing.T) {
	t.Parallel()
	t.Run("Should show one table row per user-config hook while JSON keeps every scoped copy", func(t *testing.T) {
		t.Parallel()
		copies := []HookCatalogRecord{
			{
				Order: 3, Name: "user-guard", Event: "tool.pre_call", Source: "config", Mode: "sync",
				Matcher: hookspkg.HookMatcher{WorkspaceID: "ws-a", WorkspaceRoot: "/a"},
			},
			{
				Order: 1, Name: "user-guard", Event: "tool.pre_call", Source: "config", Mode: "sync",
				Matcher: hookspkg.HookMatcher{WorkspaceID: "ws-b", WorkspaceRoot: "/b"},
			},
		}
		deps := newWorkspaceTestDeps(t, &stubClient{
			hookCatalogFn: func(_ context.Context, query HookCatalogQuery) ([]HookCatalogRecord, error) {
				if query.Workspace == "" {
					return copies, nil
				}
				return copies[:1], nil
			},
		})

		humanOut, _, err := executeRootCommand(t, deps, "hooks", "list", "-o", "human")
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(humanOut, "user-guard"); got != 1 {
			t.Fatalf("human rows for user-guard = %d, want 1; output=%q", got, humanOut)
		}
		if !regexp.MustCompile(`(?m)^\s*1\s+user-guard\b`).MatchString(humanOut) {
			t.Fatalf("human output = %q, want the collapsed row at the lowest order", humanOut)
		}

		jsonOut, _, err := executeRootCommand(t, deps, "hooks", "list", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var decoded []HookCatalogRecord
		if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil || len(decoded) != 2 {
			t.Fatalf("json entries = %d err=%v, want 2", len(decoded), err)
		}

		scopedOut, _, err := executeRootCommand(t, deps, "hooks", "list", "--workspace", "alpha", "-o", "human")
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(scopedOut, "user-guard"); got != 1 {
			t.Fatalf("scoped human rows = %d, want 1; output=%q", got, scopedOut)
		}
	})
}

// IT-015: hooks list owns stderr warnings while preserving the catalog JSON.
func TestHooksListRetiredWindowEvents(t *testing.T) {
	t.Run("Should localize each warning once and preserve machine diagnostics", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newWorkspaceTestDeps(t, &stubClient{
			hookCatalogFn: func(context.Context, HookCatalogQuery) ([]HookCatalogRecord, error) {
				return []HookCatalogRecord{
					{Name: "first", Event: "window_manager.stack.grouped"},
					{Name: "second", Event: "window_manager.stack.grouped"},
					{Name: "third", Event: "window_manager.stack.ungrouped"},
					{Name: "fourth", Event: "window_manager.stack.activated"},
				}, nil
			},
		})
		_, stderr, err := executeRootCommand(t, deps, "hooks", "list")
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range []string{"grouped", "ungrouped", "activated"} {
			if strings.Count(stderr, "aviso: o evento window_manager.stack."+event+" ") != 1 {
				t.Fatalf("event %s warnings = %q", event, stderr)
			}
		}
		if !strings.Contains(stderr, "Use window_manager.tab.activated.") ||
			!strings.Contains(stderr, "window_manager.tab.split ou window_manager.tab.unsplit") {
			t.Fatalf("missing hook replacements in %q", stderr)
		}
		_, stderr, err = executeRootCommand(t, deps, "hooks", "list", "--json")
		if err != nil || strings.Count(stderr, "warning: window_manager.stack.") != 3 {
			t.Fatalf("machine warnings = %q, error = %v", stderr, err)
		}
	})
	t.Run("Should warn once per retired event and preserve catalog JSON", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{hookCatalogFn: func(context.Context, HookCatalogQuery) ([]HookCatalogRecord, error) {
				return []HookCatalogRecord{
					{Name: "old-group", Event: "window_manager.stack.grouped"},
					{Name: "old-group-2", Event: "window_manager.stack.grouped"},
					{Name: "old-ungroup", Event: "window_manager.stack.ungrouped"},
				}, nil
			}},
		)
		stdout, stderr, err := executeRootCommand(t, deps, "hooks", "list", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var records []HookCatalogRecord
		if err := json.Unmarshal([]byte(stdout), &records); err != nil || len(records) != 3 {
			t.Fatalf("stdout=%s err=%v", stdout, err)
		}
		for _, event := range []string{"window_manager.stack.grouped", "window_manager.stack.ungrouped"} {
			if strings.Count(stderr, "warning: "+event+" is retired and never fires;") != 1 {
				t.Fatalf("stderr=%s", stderr)
			}
		}
	})
}

func TestHookLanguage(t *testing.T) {
	t.Run("Should localize the catalog but keep hook names and replacements literal", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		hooks := []HookCatalogRecord{{
			Name: "running", Event: "tool.pre_call", Source: "config", Mode: "sync", Priority: 1200,
			Retired: true, RetirementReplacement: "active", Required: true, TimeoutMS: 2300,
			Matcher: hookspkg.HookMatcher{ToolReadOnly: new(false)},
		}}
		list := hookListBundle(hooks)
		got, err := list.human()
		if err != nil || !strings.Contains(got, "running") || !strings.Contains(got, "síncrono") ||
			!strings.Contains(got, "1.200") || !strings.Contains(got, "descontinuado (use active)") {
			t.Fatalf("hook list = %q, %v", got, err)
		}
		toon, err := list.toon()
		if err != nil || !strings.Contains(toon, "1200,retired (use active)") {
			t.Fatalf("hook list TOON = %q, %v", toon, err)
		}
		info := hookInfoBundle(hooks)
		got, err = info.human()
		if err != nil || !strings.Contains(got, "2.300") || !strings.Contains(got, "não") {
			t.Fatalf("hook info = %q, %v", got, err)
		}
		toon, err = info.toon()
		if err != nil || !strings.Contains(toon, "tool_read_only,false") {
			t.Fatalf("hook info TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should keep event IDs, schemas and executor messages unchanged", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		events := hookEventsBundle([]HookEventRecord{{
			Event: "session.start", Family: "session", SyncEligible: true, PayloadSchema: "active",
		}})
		got, err := events.human()
		if err != nil || !strings.Contains(got, "session.start") || !strings.Contains(got, "sessão") ||
			!strings.Contains(got, "sim") || !strings.Contains(got, "active") {
			t.Fatalf("hook events = %q, %v", got, err)
		}
		runs := hookRunsBundle([]HookRunRecord{{Outcome: "denied", DurationMS: 1250, Error: "failed"}})
		got, err = runs.human()
		if err != nil || !strings.Contains(got, "negado") || !strings.Contains(got, "1.250ms") ||
			!strings.Contains(got, "failed") {
			t.Fatalf("hook runs = %q, %v", got, err)
		}
		toon, err := runs.toon()
		if err != nil || !strings.Contains(toon, "denied,1250,failed") {
			t.Fatalf("hook runs TOON = %q, %v", toon, err)
		}
	})
}
