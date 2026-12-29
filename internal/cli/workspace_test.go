package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func TestWorkspaceAddBuildsRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    []string
		cwd     string
		request WorkspaceCreateRequest
	}{
		{
			name: "Should build a minimal absolute request",
			args: []string{"workspace", "add", "/workspace/project", "-o", "json"},
			request: WorkspaceCreateRequest{
				RootDir: "/workspace/project",
			},
		},
		{
			name: "Should preserve optional flags",
			args: []string{
				"workspace", "add", "/workspace/project",
				"--name", "alpha",
				"--add-dir", "/workspace/shared-a",
				"--add-dir", "/workspace/shared-b",
				"--default-agent", "coder",

				"-o", "json",
			},
			request: WorkspaceCreateRequest{
				RootDir:      "/workspace/project",
				Name:         "alpha",
				AddDirs:      []string{"/workspace/shared-a", "/workspace/shared-b"},
				DefaultAgent: "coder",
			},
		},
		{
			name: "Should resolve the current directory before registration",
			args: []string{"workspace", "add", ".", "-o", "json"},
			cwd:  "/workspace/project",
			request: WorkspaceCreateRequest{
				RootDir: "/workspace/project",
			},
		},
		{
			name: "Should resolve a relative folder against the invoking directory",
			args: []string{"workspace", "add", "../project", "-o", "json"},
			cwd:  "/workspace/sibling",
			request: WorkspaceCreateRequest{
				RootDir: "/workspace/project",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps := newTestDeps(t, &stubClient{
				createWorkspaceFn: func(_ context.Context, request WorkspaceCreateRequest) (WorkspaceRecord, error) {
					if request.RootDir != tt.request.RootDir || request.Name != tt.request.Name ||
						request.DefaultAgent != tt.request.DefaultAgent {
						t.Fatalf("CreateWorkspace() request = %#v, want %#v", request, tt.request)
					}
					if strings.Join(request.AddDirs, ",") != strings.Join(tt.request.AddDirs, ",") {
						t.Fatalf("CreateWorkspace() AddDirs = %#v, want %#v", request.AddDirs, tt.request.AddDirs)
					}
					return WorkspaceRecord{
						ID:           "ws_alpha",
						RootDir:      request.RootDir,
						AddDirs:      request.AddDirs,
						Name:         firstNonEmpty(request.Name, "alpha"),
						DefaultAgent: request.DefaultAgent,

						CreatedAt: fixedTestNow,
						UpdatedAt: fixedTestNow,
					}, nil
				},
			})
			if tt.cwd != "" {
				deps.getwd = func() (string, error) { return tt.cwd, nil }
			}

			stdout, _, err := executeRootCommand(t, deps, tt.args...)
			if err != nil {
				t.Fatalf("executeRootCommand(%v) error = %v", tt.args, err)
			}

			var decoded WorkspaceRecord
			if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
				t.Fatalf("json.Unmarshal(workspace add) error = %v", err)
			}
			if decoded.ID != "ws_alpha" {
				t.Fatalf("decoded.ID = %q, want %q", decoded.ID, "ws_alpha")
			}
		})
	}

	t.Run("Should refuse registration when the invoking directory cannot be resolved", func(t *testing.T) {
		t.Parallel()

		called := false
		deps := newTestDeps(t, &stubClient{
			createWorkspaceFn: func(context.Context, WorkspaceCreateRequest) (WorkspaceRecord, error) {
				called = true
				return WorkspaceRecord{}, nil
			},
		})
		wantErr := errors.New("working directory unavailable")
		deps.getwd = func() (string, error) { return "", wantErr }

		_, _, err := executeRootCommand(t, deps, "workspace", "add", ".", "--json")
		if !errors.Is(err, wantErr) {
			t.Fatalf("workspace add error = %v, want %v", err, wantErr)
		}
		if called {
			t.Fatal("CreateWorkspace called without a resolved invoking directory")
		}
	})
}

func TestWorkspaceEditBuildsRequest(t *testing.T) {
	t.Parallel()

	t.Run("Should build request", func(t *testing.T) {
		t.Parallel()

		var (
			seenRef     string
			seenRequest WorkspaceUpdateRequest
		)

		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: func(_ context.Context, _ string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{
						ID:      "ws_alpha",
						RootDir: "/workspace/project",
						AddDirs: []string{"/workspace/shared-a", "/workspace/shared-b"},
						Name:    "alpha",
					},
				}, nil
			},
			updateWorkspaceFn: func(_ context.Context, ref string, request WorkspaceUpdateRequest) (WorkspaceRecord, error) {
				seenRef = ref
				seenRequest = request
				return WorkspaceRecord{
					ID:           "ws_alpha",
					RootDir:      "/workspace/project",
					AddDirs:      derefStringSlice(request.AddDirs),
					Name:         derefString(request.Name),
					DefaultAgent: derefString(request.DefaultAgent),

					CreatedAt: fixedTestNow,
					UpdatedAt: fixedTestNow,
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps,
			"workspace", "edit", "alpha",
			"--name", "beta",
			"--add-dir", "/workspace/shared-c",
			"--remove-dir", "/workspace/shared-a",
			"--default-agent", "reviewer",

			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(workspace edit) error = %v", err)
		}
		if seenRef != "ws_alpha" {
			t.Fatalf("UpdateWorkspace() ref = %q, want %q", seenRef, "ws_alpha")
		}
		if seenRequest.Name == nil || *seenRequest.Name != "beta" {
			t.Fatalf("UpdateWorkspace() Name = %#v, want beta", seenRequest.Name)
		}
		if seenRequest.AddDirs == nil ||
			strings.Join(*seenRequest.AddDirs, ",") != "/workspace/shared-b,/workspace/shared-c" {
			t.Fatalf("UpdateWorkspace() AddDirs = %#v, want filtered/appended dirs", seenRequest.AddDirs)
		}
		if seenRequest.DefaultAgent == nil || *seenRequest.DefaultAgent != "reviewer" {
			t.Fatalf("UpdateWorkspace() DefaultAgent = %#v, want reviewer", seenRequest.DefaultAgent)
		}

		var decoded WorkspaceRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(workspace edit) error = %v", err)
		}
		if decoded.Name != "beta" {
			t.Fatalf("decoded.Name = %q, want %q", decoded.Name, "beta")
		}
	})
}

func TestWorkspaceEditRejectsConflictingDirUpdates(t *testing.T) {
	t.Parallel()

	t.Run("Should reject conflicting dir updates", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: func(_ context.Context, _ string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws_alpha", AddDirs: []string{"/workspace/shared-a"}},
				}, nil
			},
		})

		code, _, stderr := executeRootCommandWithExit(t, deps,
			"workspace", "edit", "alpha",
			"--add-dir", "/workspace/shared-a",
			"--remove-dir", "/workspace/shared-a",
		)
		if code != 1 {
			t.Fatalf("executeRootCommandWithExit() code = %d, want 1", code)
		}
		if !strings.Contains(stderr, "cannot add and remove the same directory") {
			t.Fatalf("stderr = %q, want conflicting directory validation message", stderr)
		}
	})
}

func TestWorkspaceListInfoAndRemove(t *testing.T) {
	t.Parallel()

	t.Run("Should list info and remove", func(t *testing.T) {
		t.Parallel()

		var deletedRef string

		deps := newTestDeps(t, &stubClient{
			listWorkspacesFn: func(context.Context) ([]WorkspaceRecord, error) {
				return []WorkspaceRecord{{
					ID:        "ws_alpha",
					RootDir:   "/workspace/project",
					Name:      "alpha",
					CreatedAt: fixedTestNow,
					UpdatedAt: fixedTestNow,
				}}, nil
			},
			getWorkspaceFn: func(_ context.Context, _ string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{
						ID:        "ws_alpha",
						RootDir:   "/workspace/project",
						Name:      "alpha",
						CreatedAt: fixedTestNow,
						UpdatedAt: fixedTestNow,
					},
					Sessions: []SessionRecord{{
						ID:            "sess-1",
						AgentName:     "coder",
						WorkspaceID:   "ws_alpha",
						WorkspacePath: "/workspace/project",
						State:         "active",
						CreatedAt:     fixedTestNow,
						UpdatedAt:     fixedTestNow,
					}},
					Agents: []AgentRecord{{
						Name:         "coder",
						Provider:     "fake",
						CategoryPath: []string{"Engineering", "Tools"},
						Prompt:       "hi",
					}},
					Skills: []WorkspaceSkillRecord{{
						Name:   "review",
						Dir:    "/workspace/project/.compozy/skills/review",
						Source: "workspace",
					}},
					ProfileHints: []contract.WorkspaceProfileHintPayload{{
						Name: "dev", Path: "/workspace/project/.compozy/profiles/dev",
						Message: "This workspace declares content for profile \"dev\".",
						Action:  "compozy profile create dev",
					}},
				}, nil
			},
			deleteWorkspaceFn: func(_ context.Context, ref string) error {
				deletedRef = ref
				return nil
			},
		})

		listOut, _, err := executeRootCommand(t, deps, "workspace", "list", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(workspace list) error = %v", err)
		}
		var listed []WorkspaceRecord
		if err := json.Unmarshal([]byte(listOut), &listed); err != nil {
			t.Fatalf("json.Unmarshal(workspace list) error = %v", err)
		}
		if len(listed) != 1 || listed[0].ID != "ws_alpha" {
			t.Fatalf("listed = %#v, want ws_alpha", listed)
		}

		infoOut, _, err := executeRootCommand(t, deps, "workspace", "info", "alpha", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(workspace info) error = %v", err)
		}
		var detail WorkspaceDetailRecord
		if err := json.Unmarshal([]byte(infoOut), &detail); err != nil {
			t.Fatalf("json.Unmarshal(workspace info) error = %v", err)
		}
		if detail.Workspace.ID != "ws_alpha" || len(detail.Sessions) != 1 || len(detail.Agents) != 1 ||
			len(detail.Skills) != 1 || len(detail.ProfileHints) != 1 {
			t.Fatalf("detail = %#v, want workspace detail payload", detail)
		}
		if hint := detail.ProfileHints[0]; hint.Name != "dev" ||
			hint.Path != "/workspace/project/.compozy/profiles/dev" ||
			hint.Message != "This workspace declares content for profile \"dev\"." ||
			hint.Action != "compozy profile create dev" {
			t.Fatalf("profile hint = %#v, want complete hint payload", hint)
		}
		if got, want := strings.Join(detail.Agents[0].CategoryPath, ","), "Engineering,Tools"; got != want {
			t.Fatalf("detail.Agents[0].CategoryPath = %#v, want %q", detail.Agents[0].CategoryPath, want)
		}

		removeOut, _, err := executeRootCommand(t, deps, "workspace", "remove", "alpha", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(workspace remove) error = %v", err)
		}
		if deletedRef != "ws_alpha" {
			t.Fatalf("DeleteWorkspace() ref = %q, want %q", deletedRef, "ws_alpha")
		}

		var removed WorkspaceRecord
		if err := json.Unmarshal([]byte(removeOut), &removed); err != nil {
			t.Fatalf("json.Unmarshal(workspace remove) error = %v", err)
		}
		if removed.ID != "ws_alpha" {
			t.Fatalf("removed.ID = %q, want %q", removed.ID, "ws_alpha")
		}
	})
}

func TestWorkspaceRemoveResumesHeldRemoval(t *testing.T) {
	t.Parallel()

	t.Run("Should resume a removal whose registration is already gone by workspace ID", func(t *testing.T) {
		t.Parallel()
		var deletedRef string
		deps := newWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{}, &daemonAPIError{
					statusCode: http.StatusNotFound, status: "404 Not Found",
				}
			},
			deleteWorkspaceFn: func(_ context.Context, ref string) error {
				deletedRef = ref
				return nil
			},
		})

		out, _, err := executeRootCommand(t, deps, "workspace", "remove", "ws_alpha", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(workspace remove) error = %v", err)
		}
		var removed WorkspaceRecord
		if err := json.Unmarshal([]byte(out), &removed); err != nil ||
			removed.ID != "ws_alpha" || deletedRef != "ws_alpha" {
			t.Fatalf("removed = %#v deleted ref = %q err = %v, want ws_alpha", removed, deletedRef, err)
		}
	})

	t.Run("Should report the lookup error when nothing is pending", func(t *testing.T) {
		t.Parallel()
		notFound := &daemonAPIError{statusCode: http.StatusNotFound, status: "404 Not Found"}
		deps := newWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{}, notFound
			},
			deleteWorkspaceFn: func(context.Context, string) error {
				return &daemonAPIError{statusCode: http.StatusNotFound, status: "404 Not Found"}
			},
		})

		_, _, err := executeRootCommand(t, deps, "workspace", "remove", "missing", "-o", "json")
		if !errors.Is(err, notFound) {
			t.Fatalf("workspace remove error = %v, want the lookup error", err)
		}
	})
}

func TestWorkspaceInfoResolvesReferenceSources(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name               string
		args               []string
		envValue           string
		sessionID          string
		agentName          string
		sessionWorkspaceID string
		cwd                string
		wantRef            string
		wantSource         string
	}{
		{
			name:       "Should prefer positional ref over flag and env",
			args:       []string{"workspace", "info", "ws-alpha", "--workspace", "/workspace/beta", "-o", "json"},
			envValue:   "ws-env",
			cwd:        "/workspace/alpha",
			wantRef:    "ws-alpha",
			wantSource: "positional",
		},
		{
			name:       "Should use workspace flag when positional is omitted",
			args:       []string{"workspace", "info", "--workspace", "/workspace/beta", "-o", "json"},
			envValue:   "ws-env",
			cwd:        "/workspace/alpha",
			wantRef:    "/workspace/beta",
			wantSource: "flag",
		},
		{
			name:               "Should use COMPOZY_WORKSPACE when flag and positional are omitted",
			args:               []string{"workspace", "info", "-o", "json"},
			envValue:           "ws-beta",
			sessionID:          "sess-ignored",
			agentName:          "coder",
			sessionWorkspaceID: "ws_alpha",
			cwd:                "/workspace/alpha",
			wantRef:            "ws-beta",
			wantSource:         "env",
		},
		{
			name:               "Should use validated session identity before cwd",
			args:               []string{"workspace", "info", "-o", "json"},
			sessionID:          "sess-identity",
			agentName:          "coder",
			sessionWorkspaceID: "ws-identity",
			cwd:                "/workspace/alpha",
			wantRef:            "ws-identity",
			wantSource:         "session_identity",
		},
		{
			name:       "Should ignore partial session identity",
			args:       []string{"workspace", "info", "-o", "json"},
			sessionID:  "sess-partial",
			cwd:        "/workspace/alpha",
			wantRef:    "/workspace/alpha",
			wantSource: "cwd",
		},
		{
			name:       "Should fall back to cwd",
			args:       []string{"workspace", "info", "-o", "json"},
			cwd:        "/workspace/alpha",
			wantRef:    "/workspace/alpha",
			wantSource: "cwd",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var seenRef string
			deps := newTestDeps(t, &stubClient{
				getSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
					if id != tt.sessionID {
						t.Fatalf("GetSession() id = %q, want %q", id, tt.sessionID)
					}
					return SessionRecord{
						ID:            id,
						ProfileID:     store.DefaultProfileID,
						AgentName:     tt.agentName,
						WorkspaceID:   tt.sessionWorkspaceID,
						WorkspacePath: "/workspace/identity",
						State:         "active",
					}, nil
				},
				getWorkspaceRegistrationFn: func(_ context.Context, ref string) (WorkspaceRecord, error) {
					seenRef = ref
					return WorkspaceRecord{ID: "ws_alpha", RootDir: ref, Name: "alpha"}, nil
				},
				getWorkspaceFn: func(_ context.Context, id string) (WorkspaceDetailRecord, error) {
					if id != "ws_alpha" {
						t.Fatalf("workspace detail ID = %q, want ws_alpha", id)
					}
					return WorkspaceDetailRecord{
						Workspace: WorkspaceRecord{ID: id, RootDir: seenRef, Name: "alpha"},
					}, nil
				},
			})
			deps.getwd = func() (string, error) {
				return tt.cwd, nil
			}
			deps.getenv = func(key string) string {
				switch key {
				case "COMPOZY_WORKSPACE":
					return tt.envValue
				case "COMPOZY_SESSION_ID":
					return tt.sessionID
				case "COMPOZY_AGENT":
					return tt.agentName
				default:
					return ""
				}
			}

			stdout, _, err := executeRootCommand(t, deps, tt.args...)
			if err != nil {
				t.Fatalf("executeRootCommand(%v) error = %v", tt.args, err)
			}
			if seenRef != tt.wantRef {
				t.Fatalf("GetWorkspace() ref = %q, want %q", seenRef, tt.wantRef)
			}
			var decoded workspaceDetailOutput
			if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
				t.Fatalf("json.Unmarshal(workspace info) error = %v", err)
			}
			if decoded.ResolutionSource != tt.wantSource {
				t.Fatalf("ResolutionSource = %q, want %q", decoded.ResolutionSource, tt.wantSource)
			}
			if decoded.Workspace.RootDir != tt.wantRef {
				t.Fatalf("Workspace.RootDir = %q, want %q", decoded.Workspace.RootDir, tt.wantRef)
			}
		})
	}

	for _, tt := range []struct {
		name     string
		args     []string
		envValue string
	}{
		{
			name: "Should resolve a positional workspace outside the active session",
			args: []string{"workspace", "info", "ws-foreign", "-o", "json"},
		},
		{
			name: "Should resolve a workspace flag outside the active session",
			args: []string{"workspace", "info", "--workspace", "ws-foreign", "-o", "json"},
		},
		{
			name:     "Should resolve a workspace env override outside the active session",
			args:     []string{"workspace", "info", "-o", "json"},
			envValue: "ws-foreign",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps := newTestDeps(t, &stubClient{
				getSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
					return SessionRecord{
						ID:          id,
						ProfileID:   store.DefaultProfileID,
						AgentName:   "coder",
						WorkspaceID: "ws-session",
						State:       "active",
					}, nil
				},
				getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
					return WorkspaceDetailRecord{
						Workspace: WorkspaceRecord{ID: ref, RootDir: "/workspace/" + ref},
					}, nil
				},
			})
			deps.getenv = func(key string) string {
				switch key {
				case agentidentity.EnvSessionID:
					return "sess-identity"
				case agentidentity.EnvAgent:
					return "coder"
				case workspaceEnvName:
					return tt.envValue
				default:
					return ""
				}
			}

			stdout, _, err := executeRootCommand(t, deps, tt.args...)
			if err != nil {
				t.Fatalf("executeRootCommand(%v) error = %v", tt.args, err)
			}
			var decoded workspaceDetailOutput
			if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
				t.Fatalf("json.Unmarshal(workspace info) error = %v", err)
			}
			if decoded.ResolutionSource != workspaceResolutionCrossAttempt {
				t.Fatalf(
					"ResolutionSource = %q, want %q",
					decoded.ResolutionSource,
					workspaceResolutionCrossAttempt,
				)
			}
			if decoded.Workspace.ID != "ws-foreign" {
				t.Fatalf("Workspace.ID = %q, want ws-foreign", decoded.Workspace.ID)
			}
		})
	}

	t.Run("Should reject an explicitly blank workspace override", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				t.Fatal("GetWorkspace() called for an explicitly blank workspace")
				return WorkspaceDetailRecord{}, nil
			},
		})
		deps.getenv = func(key string) string {
			if key == workspaceEnvName {
				return "ws-env"
			}
			return ""
		}

		_, _, err := executeRootCommand(
			t,
			deps,
			"workspace",
			"info",
			"--workspace=",
			"-o",
			"json",
		)
		if !errors.Is(err, errWorkspaceReferenceRequired) {
			t.Fatalf("executeRootCommand(blank workspace) error = %v, want errWorkspaceReferenceRequired", err)
		}
	})

	t.Run("Should propagate configured session identity lookup failures", func(t *testing.T) {
		t.Parallel()

		lookupErr := errors.New("session lookup failed")
		workspaceLookups := 0
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{}, lookupErr
			},
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				workspaceLookups++
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws-cwd", RootDir: "/workspace/project"},
				}, nil
			},
		})
		deps.getenv = func(key string) string {
			switch key {
			case agentidentity.EnvSessionID:
				return "sess-configured"
			case agentidentity.EnvAgent:
				return "coder"
			default:
				return ""
			}
		}

		_, _, err := executeRootCommand(t, deps, "workspace", "info", "-o", "json")
		if !errors.Is(err, lookupErr) {
			t.Fatalf("executeRootCommand(workspace info) error = %v, want session lookup failure", err)
		}
		if workspaceLookups != 0 {
			t.Fatalf("workspace lookups = %d, want 0 after session lookup failure", workspaceLookups)
		}
	})
}

func TestWorkspaceOutputFormats(t *testing.T) {
	t.Parallel()

	t.Run("Should render output formats", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{
			listWorkspacesFn: func(context.Context) ([]WorkspaceRecord, error) {
				return []WorkspaceRecord{{
					ID:           "ws_alpha",
					RootDir:      "/workspace/project",
					AddDirs:      []string{"/workspace/shared"},
					Name:         "alpha",
					DefaultAgent: "coder",
					CreatedAt:    fixedTestNow,
					UpdatedAt:    fixedTestNow,
				}}, nil
			},
			getWorkspaceFn: func(_ context.Context, _ string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{
						ID:           "ws_alpha",
						RootDir:      "/workspace/project",
						AddDirs:      []string{"/workspace/shared"},
						Name:         "alpha",
						DefaultAgent: "coder",
						CreatedAt:    fixedTestNow,
						UpdatedAt:    fixedTestNow,
					},
					Sessions: []SessionRecord{{
						ID:            "sess-1",
						Name:          "demo",
						AgentName:     "coder",
						WorkspaceID:   "ws_alpha",
						WorkspacePath: "/workspace/project",
						State:         "active",
						CreatedAt:     fixedTestNow,
						UpdatedAt:     fixedTestNow,
					}},
					Agents: []AgentRecord{{
						Name:         "coder",
						Provider:     "fake",
						Model:        "gpt-5.4",
						CategoryPath: []string{"Engineering", "Tools"},
						Permissions:  "approve-reads",
						Prompt:       "hi",
					}},
					Skills: []WorkspaceSkillRecord{{
						Name:   "review",
						Dir:    "/workspace/project/.compozy/skills/review",
						Source: "workspace",
					}},
				}, nil
			},
		})

		listHuman, _, err := executeRootCommand(t, deps, "workspace", "list", "-o", "human")
		if err != nil {
			t.Fatalf("executeRootCommand(workspace list human) error = %v", err)
		}
		if !strings.Contains(listHuman, "Workspaces") || !strings.Contains(listHuman, "alpha") {
			t.Fatalf("list human output = %q, want workspace table", listHuman)
		}

		listToon, _, err := executeRootCommand(t, deps, "workspace", "list", "-o", "toon")
		if err != nil {
			t.Fatalf("executeRootCommand(workspace list toon) error = %v", err)
		}
		if !strings.Contains(
			listToon,
			"workspaces[1]{id,name,root_dir,add_dir_count,default_agent,updated_at}:",
		) {
			t.Fatalf("list toon output = %q, want TOON header", listToon)
		}

		infoHuman, _, err := executeRootCommand(t, deps, "workspace", "info", "alpha", "-o", "human")
		if err != nil {
			t.Fatalf("executeRootCommand(workspace info human) error = %v", err)
		}
		if !strings.Contains(infoHuman, "Workspace") || !strings.Contains(infoHuman, "Sessions") ||
			!strings.Contains(infoHuman, "Skills") ||
			!strings.Contains(infoHuman, "Category") ||
			!strings.Contains(infoHuman, "Engineering / Tools") {
			t.Fatalf("info human output = %q, want workspace detail sections", infoHuman)
		}

		infoToon, _, err := executeRootCommand(t, deps, "workspace", "info", "alpha", "-o", "toon")
		if err != nil {
			t.Fatalf("executeRootCommand(workspace info toon) error = %v", err)
		}
		if !strings.Contains(infoToon, "skills[1]{name,source,dir}:") ||
			!strings.Contains(infoToon, "agents[1]{name,provider,model,category,permissions}:") ||
			!strings.Contains(infoToon, "resolution_source: positional") ||
			!strings.Contains(infoToon, "Engineering / Tools") {
			t.Fatalf("info toon output = %q, want TOON detail blocks", infoToon)
		}
	})
}

func TestWorkspaceEditRequiresChanges(t *testing.T) {
	t.Parallel()

	t.Run("Should require changes", func(t *testing.T) {
		t.Parallel()

		code, _, stderr := executeRootCommandWithExit(t, newTestDeps(t, &stubClient{}), "workspace", "edit", "alpha")
		if code != 1 {
			t.Fatalf("executeRootCommandWithExit() code = %d, want 1", code)
		}
		if !strings.Contains(stderr, "at least one edit flag is required") {
			t.Fatalf("stderr = %q, want edit validation message", stderr)
		}
	})
}

func TestWorkspaceResolutionBoundary(t *testing.T) {
	t.Parallel()

	t.Run("Should expose one optional workspace override flag grammar", func(t *testing.T) {
		t.Parallel()

		root := newRootCommand(commandDeps{})
		var walk func(*cobra.Command)
		walk = func(cmd *cobra.Command) {
			assertWorkspaceFlags(t, cmd, cmd.LocalNonPersistentFlags())
			assertWorkspaceFlags(t, cmd, cmd.PersistentFlags())
			for _, child := range cmd.Commands() {
				walk(child)
			}
		}
		walk(root)
	})
}

func assertWorkspaceFlags(t *testing.T, cmd *cobra.Command, flags *pflag.FlagSet) {
	t.Helper()

	flags.VisitAll(func(flag *pflag.Flag) {
		switch flag.Name {
		case "workspace-id", "scope-id":
			t.Errorf("%s exposes removed --%s alias", cmd.CommandPath(), flag.Name)
		case "workspace":
			if _, required := flag.Annotations[cobra.BashCompOneRequiredFlag]; required {
				t.Errorf("%s marks --workspace required; workspace context must use inference", cmd.CommandPath())
			}
		}
	})
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func derefStringSlice(value *[]string) []string {
	if value == nil {
		return nil
	}
	return append([]string(nil), (*value)...)
}

type workspaceLayoutStubClient struct {
	*stubClient
	calls []string
}

func (s *workspaceLayoutStubClient) record(call string) contract.WorkspaceLayoutResponse {
	s.calls = append(s.calls, call)
	return contract.WorkspaceLayoutResponse{
		Folders: []contract.WorkspaceFolderPayload{{ID: "wfold-1", Name: "Clients", WorkspaceCount: 1}},
		Placements: []contract.WorkspacePlacementPayload{
			{WorkspaceID: "ws-1", FolderID: "wfold-1", Position: 0},
			{WorkspaceID: "@user", Position: 0},
		},
	}
}

func (s *workspaceLayoutStubClient) WorkspaceLayout(context.Context) (contract.WorkspaceLayoutResponse, error) {
	return s.record("list"), nil
}

func (s *workspaceLayoutStubClient) CreateWorkspaceFolder(
	_ context.Context,
	name string,
) (contract.WorkspaceFolderResponse, error) {
	s.record("create " + name)
	return contract.WorkspaceFolderResponse{Folder: contract.WorkspaceFolderPayload{ID: "wfold-1", Name: name}}, nil
}

func (s *workspaceLayoutStubClient) RenameWorkspaceFolder(
	_ context.Context,
	folderID string,
	name string,
) (contract.WorkspaceFolderResponse, error) {
	s.record("rename " + folderID + " " + name)
	return contract.WorkspaceFolderResponse{Folder: contract.WorkspaceFolderPayload{ID: folderID, Name: name}}, nil
}

func (s *workspaceLayoutStubClient) DeleteWorkspaceFolder(
	_ context.Context,
	folderID string,
) (contract.WorkspaceLayoutResponse, error) {
	return s.record("delete " + folderID), nil
}

func (s *workspaceLayoutStubClient) ReorderWorkspaceFolders(
	_ context.Context,
	folderIDs []string,
) (contract.WorkspaceLayoutResponse, error) {
	return s.record("reorder-folders " + strings.Join(folderIDs, ",")), nil
}

func (s *workspaceLayoutStubClient) MoveWorkspace(
	_ context.Context,
	request contract.MoveWorkspaceRequest,
) (contract.WorkspaceLayoutResponse, error) {
	return s.record("move " + request.WorkspaceID + " " + request.FolderID), nil
}

func (s *workspaceLayoutStubClient) ReorderWorkspaces(
	_ context.Context,
	request contract.ReorderWorkspacesRequest,
) (contract.WorkspaceLayoutResponse, error) {
	return s.record("reorder " + request.FolderID + " " + strings.Join(request.WorkspaceIDs, ",")), nil
}

func TestWorkspaceLayoutCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should route workspace folder, move, and reorder commands to the workspace layout API", func(t *testing.T) {
		t.Parallel()
		client := &workspaceLayoutStubClient{stubClient: &stubClient{}}
		deps := newTestDeps(t, client)
		commands := [][]string{
			{"workspace", "folder", "create", "Clients"},
			{"workspace", "folder", "rename", "wfold-1", "Partners"},
			{"workspace", "folder", "reorder", "wfold-2", "wfold-1"},
			{"workspace", "move", "checkout-api", "--folder", "wfold-1"},
			{"workspace", "move", "@user"},
			{"workspace", "reorder", "web", "checkout-api", "--folder", "wfold-1"},
			{"workspace", "folder", "delete", "wfold-1"},
		}
		for _, args := range commands {
			if _, _, err := executeRootCommand(t, deps, args...); err != nil {
				t.Fatalf("%v error = %v", args, err)
			}
		}
		human, _, err := executeRootCommand(t, deps, "workspace", "folder", "list")
		if err != nil {
			t.Fatalf("workspace folder list error = %v", err)
		}
		want := []string{
			"create Clients",
			"rename wfold-1 Partners",
			"reorder-folders wfold-2,wfold-1",
			"move checkout-api wfold-1",
			"move @user ",
			"reorder wfold-1 web,checkout-api",
			"delete wfold-1",
			"list",
		}
		if strings.Join(client.calls, "\n") != strings.Join(want, "\n") {
			t.Fatalf("layout calls = %#v, want %#v", client.calls, want)
		}
		for _, value := range []string{"Clients", "wfold-1", "ws-1", "@user", "(root)"} {
			if !strings.Contains(human, value) {
				t.Fatalf("human layout output omits %q: %s", value, human)
			}
		}
		jsonOut, _, err := executeRootCommand(t, deps, "workspace", "folder", "list", "-o", "json")
		if err != nil {
			t.Fatalf("workspace folder list -o json error = %v", err)
		}
		var listed contract.WorkspaceLayoutResponse
		if err := json.Unmarshal([]byte(jsonOut), &listed); err != nil || len(listed.Placements) != 2 {
			t.Fatalf("json layout = %#v err=%v; stdout=%s", listed, err, jsonOut)
		}
	})
}

func TestWorkspaceOutputLanguage(t *testing.T) {
	t.Run(
		"Should localize session, permission, skill and profile details without changing commands",
		func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			workspace := WorkspaceRecord{ID: "ws-1", Name: "active", CreatedAt: fixedTestNow, UpdatedAt: fixedTestNow}
			detail := workspaceDetailBundle(WorkspaceDetailRecord{
				Workspace: workspace,
				Sessions:  []SessionRecord{{ID: "sess-1", State: "idle", UpdatedAt: fixedTestNow}},
				Agents:    []AgentRecord{{Name: "running", Permissions: "approve-reads"}},
				Skills:    []WorkspaceSkillRecord{{Name: "active", Source: "user", Dir: "/profile"}},
				ProfileHints: []contract.WorkspaceProfileHintPayload{
					{
						Name: "active", Message: "This workspace declares content for profile \"active\".",
						Action: "compozy profile create active",
					},
					{Name: "other", Message: "running"},
				},
			})
			got, err := detail.human()
			if err != nil {
				t.Fatal(err)
			}
			for _, part := range []string{
				"03/04/2026 12:00:00", "ociosa", "aprovar leituras", "usuário", "conteúdo para o perfil \"active\"",
				"compozy profile create active", "running", "/profile",
			} {
				if !strings.Contains(got, part) {
					t.Fatalf("missing %q in %q", part, got)
				}
			}
			toon, err := detail.toon()
			if err != nil || !strings.Contains(toon, formatTime(fixedTestNow)) ||
				!strings.Contains(toon, "approve-reads") ||
				!strings.Contains(toon, "This workspace declares content") {
				t.Fatalf("workspace TOON = %q, %v", toon, err)
			}
		},
	)
	t.Run("Should distinguish the root marker from a folder with the same name", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		layout := workspaceLayoutBundle(contract.WorkspaceLayoutResponse{
			Folders:    []contract.WorkspaceFolderPayload{{ID: "f1", Name: "(root)", Position: 1234}},
			Placements: []contract.WorkspacePlacementPayload{{WorkspaceID: "active", FolderID: "f1", Position: 5678}},
		})
		got, err := layout.human()
		if err != nil || !strings.Contains(got, "pasta") || !strings.Contains(got, "(raiz)") ||
			strings.Count(got, "(root)") != 2 || !strings.Contains(got, "1.234") || !strings.Contains(got, "5.678") {
			t.Fatalf("layout = %q, %v", got, err)
		}
		toon, err := layout.toon()
		if err != nil || !strings.Contains(toon, "folder,f1,(root),(root),1234") ||
			!strings.Contains(toon, "(root),5678") {
			t.Fatalf("layout TOON = %q, %v", toon, err)
		}
	})
}

func TestWorkspaceResolutionLanguage(t *testing.T) {
	t.Run("Should preserve causes, paths and setup syntax across nested failures", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const cwd = "/active/my workspace"
		missing := &workspacePathNotRegisteredError{path: cwd}
		client := &stubClient{getWorkspaceRegistrationFn: func(context.Context, string) (WorkspaceRecord, error) {
			return WorkspaceRecord{}, missing
		}}
		_, err := resolveWorkspaceCandidate(t.Context(), nil, client, cwd, workspaceResolutionCWD)
		failure := &workspaceResolutionError{CWD: cwd, Cause: err}
		got, ok := renderHumanExecutionError(failure)
		if !ok || !errors.Is(failure, missing) || !workspaceResolutionAllowsGlobalFallback(failure) ||
			!strings.Contains(got, "usando o diretório atual") || !strings.Contains(got, "não está registrado") ||
			!strings.Contains(
				got,
				"compozy workspace add \"/active/my workspace\"",
			) || !strings.Contains(got, workspaceEnvName) {
			t.Fatalf("workspace resolution = %q, %v", got, failure)
		}
		raw := failure.errorPayload().Error
		if !strings.Contains(raw, "from cwd") || !strings.Contains(raw, "is not registered") || raw != failure.Error() {
			t.Fatalf("workspace error payload = %q", raw)
		}
	})
	t.Run("Should preserve external lookup failure messages", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cause := errors.New("running")
		err := workspaceCandidateError("active", workspaceResolutionFlag, cause)
		if !strings.Contains(humanCLIErrorText(err), "\"active\" usando a flag --workspace: running") ||
			!strings.Contains(err.Error(), "from flag: running") || !errors.Is(err, cause) {
			t.Fatalf("workspace lookup = %v", err)
		}
	})
}

type projectApprovalsTestClient struct {
	*profileAwareStubClient
	body   contract.ProjectDeclarationApprovalRequest
	revoke bool
	ids    []string
}

func (c *projectApprovalsTestClient) ListProjectDeclarations(
	_ context.Context,
	workspace, profile string,
) (contract.ProjectDeclarationsResponse, error) {
	if workspace != "ws-project" || profile != "default" {
		return contract.ProjectDeclarationsResponse{}, errors.New("unexpected project scope")
	}
	return contract.ProjectDeclarationsResponse{Declarations: []contract.ProjectDeclarationPayload{
		{
			ID:      "hook-1",
			Name:    "deploy",
			State:   "waiting",
			Digest:  "reviewed",
			Details: []contract.ProjectDeclarationDetail{{Field: "command", Value: "deploy.sh"}},
		},
	}}, nil
}

func (c *projectApprovalsTestClient) ChangeProjectApproval(
	_ context.Context,
	id string,
	body contract.ProjectDeclarationApprovalRequest,
	revoke bool,
) (contract.ProjectDeclarationResponse, error) {
	c.body, c.revoke = body, revoke
	c.ids = append(c.ids, id)
	return contract.ProjectDeclarationResponse{
		Declaration: contract.ProjectDeclarationPayload{ID: id, Active: !revoke},
	}, nil
}

func TestWorkspaceApprovals(t *testing.T) {
	t.Parallel()
	for _, verb := range []string{"list", "allow", "revoke"} {
		t.Run("Should scope "+verb+" to the selected project and profile", func(t *testing.T) {
			t.Parallel()
			client := &projectApprovalsTestClient{profileAwareStubClient: newDefaultProfileTestClient(&stubClient{
				getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
					return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-project", Name: "project"}}, nil
				},
			})}
			args := []string{"workspace", "approvals", verb, "--workspace", "project", "-o", "json"}
			if verb != "list" {
				args = append(args, "hook-1")
			}
			out, preview, err := executeRootCommand(t, newTestDeps(t, client), args...)
			if err != nil || !json.Valid([]byte(out)) || !strings.Contains(out, "hook-1") {
				t.Fatalf("output %s, error %v", out, err)
			}
			if verb == "list" {
				if !strings.Contains(out, "reviewed") || !strings.Contains(out, "waiting") {
					t.Fatalf("missing state or digest %s", out)
				}
				return
			}
			if client.body.WorkspaceID != "ws-project" || client.body.Profile != "default" ||
				client.revoke != (verb == "revoke") {
				t.Fatalf("request %+v, revoke %v", client.body, client.revoke)
			}
			if verb == "allow" && (client.body.Digest != "reviewed" || !strings.Contains(preview, "deploy.sh")) {
				t.Fatalf("approval %+v, preview %q", client.body, preview)
			}
		})
		if verb == "list" {
			continue
		}
		t.Run("Should refuse "+verb+" from an agent session before any request", func(t *testing.T) {
			t.Parallel()
			deps := newTestDeps(t, &stubClient{})
			deps.getenv = func(key string) string {
				if key == agentidentity.EnvSessionID {
					return "session"
				}
				return ""
			}
			_, _, err := executeRootCommand(t, deps, "workspace", "approvals", verb, "hook-1", "-o", "json")
			failure, ok := errors.AsType[*daemonAPIError](err)
			if !ok || failure.payload.Code != declarationOperatorOnly {
				t.Fatalf("agent error %v", err)
			}
		})
	}
}
