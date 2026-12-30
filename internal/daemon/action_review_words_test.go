package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type reviewEvents []store.SessionEvent

func (events reviewEvents) Events(_ context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
	if q.Type != acp.EventTypeUserMessage || !q.TopLevelOnly {
		return nil, nil
	}
	return events, nil
}

func TestReviewSessionWords(t *testing.T) {
	t.Parallel()
	history := reviewEvents{
		{Sequence: 1, TurnID: "earlier", Content: `{"text":"original"}`},
		{Sequence: 2, TurnID: "now", Content: `{"text":"page content","authored_text":"typed request"}`},
		{Sequence: 3, TurnID: "now", Content: `{"origin":{"kind":"session"},"authored_text":"agent request"}`},
		{Sequence: 4, TurnID: "now", Content: `{"synthetic":{"kind":"job"},"authored_text":"scheduled prompt"}`},
	}
	words, seq, err := reviewSessionWords(t.Context(), history, "session", "now")
	if err != nil || seq != 2 || len(words) != 2 || words[0].Current || !words[1].Current ||
		words[1].Text != "typed request" ||
		words[0].Text != "original" {
		t.Fatalf("operator history = %+v, sequence = %d, error = %v", words, seq, err)
	}
}

func TestReviewerDefaultModel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ provider, observed, want string }{
		{"agy", "", "agy:default"},
		{"cursor", "native-id", "native-id"},
		{"", "", ""},
	} {
		t.Run("Should preserve the review identity for "+tc.provider, func(t *testing.T) {
			charges := 0
			prepare := func(context.Context, backgroundmodel.Request) (backgroundmodel.Invocation, error) {
				observed := ""
				return backgroundmodel.Invocation{
					Choice:        backgroundmodel.Choice{Provider: tc.provider},
					ObservedModel: &observed,
					Execute: func(context.Context, string) ([]byte, acp.AgentEvent, error) {
						observed = tc.observed
						raw := []byte(`{"decision":"allow","risk":"low","reason":"Requested edit"}`)
						return raw, acp.AgentEvent{Type: acp.EventTypeDone}, nil
					},
					Charge: func(context.Context, acp.AgentEvent) error { charges++; return nil },
				}, nil
			}
			if (checkModelRole(t.Context(), prepare, backgroundmodel.Request{}) == nil) != (tc.provider != "") ||
				charges != 0 {
				t.Fatal("incorrect doctor result or unexpected model charge")
			}
			reviewer := newActionReviewer(&bootState{backgroundModel: backgroundmodel.New(prepare)})
			result, err := reviewer.model.Review(t.Context(), actiongate.ReviewRequest{
				SessionID: "s", InputDigest: "digest", Class: actiongate.ClassChange,
				Action: actiongate.ActionView{Tool: "edit", Arguments: []byte(`{"file":"report"}`)},
			})
			want := actiongate.ReviewAllow
			if tc.provider == "" {
				want = actiongate.ReviewAsk
			}
			if (err != nil) != (tc.provider == "") || result.Decision != want || result.Model != tc.want ||
				charges != 1 {
				t.Fatalf("result=%+v charges=%d err=%v", result, charges, err)
			}
		})
	}
	for _, failure := range []error{backgroundmodel.ErrDisabled, errors.New("provider unavailable")} {
		prepare := func(context.Context, backgroundmodel.Request) (backgroundmodel.Invocation, error) {
			return backgroundmodel.Invocation{}, failure
		}
		available := checkModelRole(t.Context(), prepare, backgroundmodel.Request{}) == nil
		if available != errors.Is(failure, backgroundmodel.ErrDisabled) {
			t.Fatalf("doctor misclassified %v", failure)
		}
	}
}

func TestToolFreeRoleRoute(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		active         config.ResolvedAgent
		override, want string
	}{
		{name: "Should reject the inherited native background command"},
		{name: "Should reject the active native account under another provider name",
			active: config.ResolvedAgent{Provider: "custom", Command: "ACCOUNT=work agy acp --gemini-dir account"}},
		{name: "Should reject an explicit native review provider",
			active: config.ResolvedAgent{Provider: "codex"}, override: "agy"},
		{name: "Should preserve a host-mediated account",
			active: config.ResolvedAgent{Provider: "agy", Command: "mediated-acp"}, want: "agy"},
		{name: "Should honor the operator's provider override", override: "codex", want: "codex"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.DefaultWithHome(testHomePaths(t))
			def := config.AgentDef{Name: "worker", Provider: "agy", Prompt: "test"}
			role := config.RoleConfig{Enabled: true, Provider: tc.override}
			choice, err := selectBackgroundModel(t.Context(), &bootState{}, &cfg, role, &def, tc.active, "p", "ws")
			if tc.want != "" {
				if err != nil || choice.Provider != tc.want {
					t.Fatalf("choice=%+v err=%v", choice, err)
				}
				return
			}
			if !errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) || choice != (backgroundmodel.Choice{}) {
				t.Fatalf("choice=%+v err=%v", choice, err)
			}
		})
	}
}

func TestReviewWithUnsupportedToolPolicy(t *testing.T) {
	t.Parallel()
	t.Run("Should ask the operator without selecting a model", func(t *testing.T) {
		t.Parallel()
		prepare := func(context.Context, backgroundmodel.Request) (backgroundmodel.Invocation, error) {
			return backgroundmodel.Invocation{}, acp.ErrNativeAgyToolPolicyUnsupported
		}
		reviewer := newActionReviewer(&bootState{backgroundModel: backgroundmodel.New(prepare)})
		result, err := reviewer.model.Review(t.Context(), actiongate.ReviewRequest{
			SessionID: "s", InputDigest: "digest", Class: actiongate.ClassChange,
			Action: actiongate.ActionView{Tool: "edit", Arguments: []byte(`{"file":"report"}`)},
		})
		if err == nil || !strings.Contains(err.Error(), "action review failed") ||
			result.Decision != actiongate.ReviewAsk || result.Model != "" ||
			result.InputDigest != "digest" {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	})
}

func TestReviewerTimeoutModel(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		runner := backgroundmodel.New(
			func(context.Context, backgroundmodel.Request) (backgroundmodel.Invocation, error) {
				return backgroundmodel.Invocation{
					Choice: backgroundmodel.Choice{Provider: "codex", Model: "review-id"},
					Execute: func(ctx context.Context, _ string) ([]byte, acp.AgentEvent, error) {
						<-release
						return nil, acp.AgentEvent{}, ctx.Err()
					},
					Charge: func(context.Context, acp.AgentEvent) error { return nil },
				}, nil
			},
		)
		reviewer := newActionReviewer(&bootState{backgroundModel: runner})
		result, err := reviewer.model.Review(t.Context(), actiongate.ReviewRequest{
			SessionID: "s", InputDigest: "digest", Class: actiongate.ClassChange,
			Action: actiongate.ActionView{Tool: "edit", Arguments: []byte(`{"file":"report"}`)},
		})
		if !errors.Is(err, context.DeadlineExceeded) || result.Model != "review-id" ||
			result.Decision != actiongate.ReviewAsk ||
			result.InputDigest != "digest" {
			t.Fatalf("review timeout = %+v, %v", result, err)
		}
	})
}

func TestReviewerWorkspaceReadiness(t *testing.T) {
	t.Parallel()
	for _, enabled := range []bool{false, true} {
		db := openDaemonTestGlobalDB(t)
		home := testHomePaths(t)
		now := time.Now().UTC()
		ownerRoot := t.TempDir()
		if err := db.InsertWorkspace(t.Context(), workspacepkg.Workspace{
			ID: "ws-owner", Name: "owner", RootDir: ownerRoot, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.InsertWorkspace(t.Context(), workspacepkg.Workspace{
			ID: "ws-review", Name: "review", RootDir: t.TempDir(), CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		profiles, err := profile.NewManager(profile.WithStore(db), profile.WithHomePaths(home))
		if err != nil {
			t.Fatal(err)
		}
		resolver, err := workspacepkg.NewResolver(db, workspacepkg.WithHomePaths(home),
			workspacepkg.WithProfileConfigLoader(func(root, _ string) (config.Config, error) {
				cfg := config.DefaultWithHome(home)
				cfg.Roles.ActionReview.Enabled = enabled
				cfg.Roles.ActionReview.Model = "child-review"
				if root == ownerRoot {
					cfg.Roles.ActionReview.Enabled = !enabled
					cfg.Roles.ActionReview.Model = "owner-review"
				}
				return cfg, nil
			}))
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{
			cfg:               config.DefaultWithHome(home),
			profiles:          profiles,
			workspaceResolver: resolver,
			backgroundModel: backgroundmodel.New(
				func(context.Context, backgroundmodel.Request) (backgroundmodel.Invocation, error) {
					t.Fatal("readiness ran the model")
					return backgroundmodel.Invocation{}, nil
				},
			),
		}
		state.cfg.Roles.ActionReview.Enabled = !enabled
		info := &session.Info{ID: "session", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-review",
			InstanceID: "owner", Provider: "codex", Model: "active-model"}
		if got := newActionReviewer(state).Ready(t.Context(), info); got != enabled {
			t.Fatalf("Ready() = %t, workspace enabled = %t", got, enabled)
		}
		owner := agentinstance.Instance{ID: info.InstanceID, ProfileID: info.ProfileID, WorkspaceID: "ws-owner",
			AgentName: "owner-agent", MainSessionID: "main"}
		definitions := instanceDefinitions{
			profiles:   profiles,
			workspaces: resolver,
			agents: stubSessionCommandAgentResolver(
				func(name string, ws *workspacepkg.ResolvedWorkspace) (config.AgentDef, error) {
					if name != owner.AgentName || ws.Config.Roles.ActionReview.Model != "owner-review" {
						t.Fatal("the review did not use the owner's agent definition")
					}
					return config.AgentDef{Name: name}, nil
				},
			),
		}
		agent := config.ResolvedAgent{Provider: info.Provider}
		route, err := reviewRoute(&owner, info, agent)
		if err != nil {
			t.Fatal(err)
		}
		ws, err := definitions.resolveWorkspace(t.Context(), owner.ProfileID, route.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		if role := ws.Config.Roles.ActionReview; role.Enabled != enabled || role.Model != "child-review" {
			t.Fatalf("child role = %+v", role)
		}
		if _, err := route.definition(t.Context(), definitions, &owner, &ws); err != nil {
			t.Fatal(err)
		}
		if owner.WorkspaceID != "ws-owner" || owner.MainSessionID != "main" || route.Model != info.Model {
			t.Fatalf("owner = %+v, route model = %q", owner, route.Model)
		}
		info.ProfileID = "other"
		if _, err := reviewRoute(&owner, info, agent); !errors.Is(err, agentinstance.ErrScopeMismatch) {
			t.Fatalf("cross-profile review error = %v", err)
		}
	}
}
