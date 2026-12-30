package daemon

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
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
			if reviewerAvailable(t.Context(), prepare, backgroundmodel.Request{}) != (tc.provider != "") ||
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
		available := reviewerAvailable(t.Context(), prepare, backgroundmodel.Request{})
		if available != errors.Is(failure, backgroundmodel.ErrDisabled) {
			t.Fatalf("doctor misclassified %v", failure)
		}
	}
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
			workspacepkg.WithProfileConfigLoader(func(string, string) (config.Config, error) {
				cfg := config.DefaultWithHome(home)
				cfg.Roles.ActionReview.Enabled = enabled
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
		info := &session.Info{ID: "session", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-review"}
		if got := newActionReviewer(state).Ready(t.Context(), info); got != enabled {
			t.Fatalf("Ready() = %t, workspace enabled = %t", got, enabled)
		}
	}
}
