package session

import (
	"context"
	"errors"
	"strings"
	"testing"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/store"
)

func agentCommandCatalog(t *testing.T, agents ...string) commandpkg.Catalog {
	t.Helper()
	specs := make([]commandpkg.AgentSpec, 0, len(agents))
	for _, name := range agents {
		specs = append(specs, commandpkg.AgentSpec{Name: name, SourceID: "coder"})
	}
	catalog, err := commandpkg.BuildCatalog(commandpkg.DefaultBuiltins(), specs, []commandpkg.SkillSpec{{
		Name: "review", Description: "Review the diff", Available: true,
		Source: commandpkg.Source{Kind: "workspace", Scope: "workspace"},
	}})
	if err != nil {
		t.Fatalf("BuildCatalog() error = %v", err)
	}
	return catalog
}

func agentCommandInfo(advertised ...string) *Info {
	commands := make([]store.SessionAdvertisedCommand, 0, len(advertised))
	for _, name := range advertised {
		commands = append(commands, store.SessionAdvertisedCommand{Name: name})
	}
	return &Info{State: StateActive, AdvertisedCommands: commands}
}

func TestResolveAgentCommandScope(t *testing.T) {
	t.Parallel()
	catalog := agentCommandCatalog(t, "compact", "deploy")
	info := agentCommandInfo("compact")

	t.Run("Should accept an advertised agent command", func(t *testing.T) {
		t.Parallel()
		descriptor, visible := catalog.Lookup("compact")
		advertised, err := resolveAgentCommandScope(catalog, descriptor, visible, "compact", info)
		if err != nil || !advertised {
			t.Fatalf("scope = (%t, %v), want advertised", advertised, err)
		}
	})

	t.Run("Should refuse builtins and skills as not agent-scoped", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"goal", "review"} {
			descriptor, visible := catalog.Lookup(name)
			if _, err := resolveAgentCommandScope(catalog, descriptor, visible, name, info); !errors.Is(
				err,
				ErrCommandNotAgentScoped,
			) {
				t.Fatalf("scope %q error = %v, want command_not_agent_scoped", name, err)
			}
		}
	})

	t.Run("Should refuse the reserved run builtin as unavailable", func(t *testing.T) {
		t.Parallel()
		descriptor, visible := catalog.Lookup("run")
		if visible {
			t.Fatal("run must stay outside the visible catalog")
		}
		_, err := resolveAgentCommandScope(catalog, descriptor, visible, "run", info)
		var unavailable *CommandUnavailableError
		if !errors.As(err, &unavailable) || unavailable.Name != "run" {
			t.Fatalf("scope error = %v, want command_unavailable", err)
		}
	})

	t.Run("Should refuse an unavailable skill the catalog withheld", func(t *testing.T) {
		t.Parallel()
		hiddenCatalog, err := commandpkg.BuildCatalog(
			commandpkg.DefaultBuiltins(),
			[]commandpkg.AgentSpec{{Name: "compact", SourceID: "coder"}},
			[]commandpkg.SkillSpec{{
				Name: "stale", Available: false,
				Source: commandpkg.Source{Kind: "workspace", Scope: "workspace"},
			}},
		)
		if err != nil {
			t.Fatalf("BuildCatalog() error = %v", err)
		}
		descriptor, visible := hiddenCatalog.Lookup("stale")
		if _, err := resolveAgentCommandScope(hiddenCatalog, descriptor, visible, "stale", info); !errors.Is(
			err,
			ErrCommandNotAgentScoped,
		) {
			t.Fatalf("scope stale error = %v, want command_not_agent_scoped", err)
		}
	})

	t.Run("Should treat an unlisted name as not advertised", func(t *testing.T) {
		t.Parallel()
		descriptor, visible := catalog.Lookup("unknown")
		advertised, err := resolveAgentCommandScope(catalog, descriptor, visible, "unknown", info)
		if err != nil || advertised {
			t.Fatalf("scope = (%t, %v), want not advertised", advertised, err)
		}
	})

	t.Run("Should refuse an agent command the agent did not announce", func(t *testing.T) {
		t.Parallel()
		descriptor, visible := catalog.Lookup("deploy")
		advertised, err := resolveAgentCommandScope(catalog, descriptor, visible, "deploy", info)
		if err != nil || advertised {
			t.Fatalf("scope = (%t, %v), want not advertised", advertised, err)
		}
	})

	t.Run("Should refuse an unavailable agent command with its catalog reason", func(t *testing.T) {
		t.Parallel()
		descriptor := commandpkg.Descriptor{
			ID:                "agent:deploy",
			CanonicalToken:    "/deploy",
			Lane:              commandpkg.LaneAgent,
			Available:         false,
			UnavailableReason: "Wait for the current turn to finish.",
		}
		_, err := resolveAgentCommandScope(catalog, descriptor, true, "deploy", info)
		var unavailable *CommandUnavailableError
		if !errors.As(err, &unavailable) ||
			unavailable.Reason != "Wait for the current turn to finish." {
			t.Fatalf("scope error = %v, want unavailable with reason", err)
		}
	})
}

func TestAgentCommandRequestValidation(t *testing.T) {
	t.Parallel()
	manager := &Manager{}
	human := PromptCaller{Kind: "human", ID: "operator", Source: "http"}

	for _, test := range []struct {
		name    string
		request AgentCommandRequest
		want    error
	}{
		{
			name: "app ingress",
			request: AgentCommandRequest{
				Name: "compact", Caller: PromptCaller{
					Kind: "human", ID: "app", Source: "http", AppIngress: true,
				},
			},
			want: ErrCommandIngressForbidden,
		},
		{
			name: "agent ingress",
			request: AgentCommandRequest{
				Name: "compact",
				Caller: PromptCaller{
					Kind: "agent", ID: "agent", Source: "session",
				},
			},
			want: ErrCommandIngressForbidden,
		},
		{
			name:    "empty name",
			request: AgentCommandRequest{Name: "", Caller: human},
			want:    ErrInvalidCommand,
		},
		{
			name:    "uppercase name",
			request: AgentCommandRequest{Name: "Compact", Caller: human},
			want:    ErrInvalidCommand,
		},
		{
			name:    "space in name",
			request: AgentCommandRequest{Name: "com pact", Caller: human},
			want:    ErrInvalidCommand,
		},
		{
			name:    "canonical slash in name",
			request: AgentCommandRequest{Name: "/compact", Caller: human},
			want:    ErrInvalidCommand,
		},
		{
			name:    "padded name",
			request: AgentCommandRequest{Name: " compact ", Caller: human},
			want:    ErrInvalidCommand,
		},
		{
			name: "message id without idempotency key",
			request: AgentCommandRequest{
				Name: "compact", MessageID: "msg-1", Caller: human,
			},
			want: ErrInvalidCommand,
		},
		{
			name: "oversized args",
			request: AgentCommandRequest{
				Name: "compact", Args: strings.Repeat("a", MaxAgentCommandArgsBytes+1), Caller: human,
			},
			want: ErrInvalidCommand,
		},
	} {
		t.Run("Should refuse "+test.name, func(t *testing.T) {
			t.Parallel()
			if _, err := manager.normalizeAgentCommandRequest(test.request); !errors.Is(
				err,
				test.want,
			) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}

	t.Run("Should accept a bounded name and paired identity", func(t *testing.T) {
		t.Parallel()
		name, err := manager.normalizeAgentCommandRequest(AgentCommandRequest{
			Name: "compact", MessageID: "msg-1", IdempotencyKey: "key-1", Caller: human,
		})
		if err != nil || name != "compact" {
			t.Fatalf("normalize = (%q, %v), want compact", name, err)
		}
	})
}

func TestAgentCommandCatalogRevisionMismatch(t *testing.T) {
	t.Parallel()
	manager := &Manager{}
	_, err := manager.dispatchAgentCommand(
		context.Background(),
		nil,
		commandpkg.Catalog{Revision: "rev-current"},
		"compact",
		AgentCommandRequest{ExpectedCatalogRevision: "rev-stale"},
	)
	if !errors.Is(err, ErrCommandCatalogRevisionMismatch) {
		t.Fatalf("dispatch error = %v, want catalog_revision_mismatch", err)
	}
}

func TestAgentCommandMessageAndCompaction(t *testing.T) {
	t.Parallel()
	if got, want := agentCommandMessage("compact", ""), "/compact"; got != want {
		t.Fatalf("message = %q, want %q", got, want)
	}
	if got, want := agentCommandMessage("compact", "keep decisions"), "/compact keep decisions"; got != want {
		t.Fatalf("message = %q, want %q", got, want)
	}
	if !isCompactionCommand("compact") || !isCompactionCommand("compress") ||
		isCompactionCommand("deploy") {
		t.Fatal("compaction names must be exactly compact and compress")
	}
	command, ok := ResolveCompactionCommand([]store.SessionAdvertisedCommand{
		{Name: "compress"},
		{Name: "compact"},
	})
	if !ok || command != "compact" {
		t.Fatalf("ResolveCompactionCommand = (%q, %t), want compact", command, ok)
	}
}
