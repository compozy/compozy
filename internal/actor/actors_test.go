package actor

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDeriveAgentSessionContextForOrigin(t *testing.T) {
	t.Parallel()

	t.Run("Should derive actor context for HTTP agent ingress", func(t *testing.T) {
		t.Parallel()

		actor, err := DeriveAgentSessionContextForOrigin(
			"sess-http",
			"ws-alpha",
			OriginKindHTTP,
			"agent.context",
		)
		if err != nil {
			t.Fatalf("DeriveAgentSessionContextForOrigin() error = %v", err)
		}
		if actor.Actor.Kind != KindAgentSession ||
			actor.Actor.Ref != "sess-http" ||
			actor.Origin.Kind != OriginKindHTTP ||
			actor.Origin.Ref != "agent.context" ||
			actor.Scope.SessionID != "sess-http" ||
			actor.Scope.WorkspaceID != "ws-alpha" {
			t.Fatalf("actor = %#v, want HTTP agent-session origin", actor)
		}
	})

	t.Run("Should bind User actor to its authenticated profile", func(t *testing.T) {
		t.Parallel()
		actor, err := DeriveUserSessionContextForOrigin("sess-user", "profile-a", OriginKindHTTP, "agent.context")
		if err != nil {
			t.Fatal(err)
		}
		if actor.Scope.WorkspaceID != "" || actor.Scope.UserProfileID != "profile-a" ||
			actor.ReadScope.ProfileID != "profile-a" {
			t.Fatalf("unexpected User actor: %#v", actor)
		}
		if err := actor.Validate(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should reject User actor without profile", func(t *testing.T) {
		t.Parallel()
		if _, err := DeriveUserSessionContextForOrigin(
			"sess-user",
			"",
			OriginKindHTTP,
			"agent.context",
		); err == nil {
			t.Fatal("expected missing profile rejection")
		}
	})

	t.Run("Should reject browser web origin for agent-session ingress", func(t *testing.T) {
		t.Parallel()

		_, err := DeriveAgentSessionContextForOrigin(
			"sess-web",
			"ws-alpha",
			OriginKindWeb,
			"agent.context",
		)
		if err == nil {
			t.Fatal("DeriveAgentSessionContextForOrigin() error = nil, want validation error")
		}
	})

	t.Run("Should reject contradictory caller scope", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name  string
			scope CallerScope
		}{
			{
				name:  "Should reject User identity with a workspace",
				scope: CallerScope{SessionID: "sess-http", WorkspaceID: "ws-alpha", UserProfileID: "profile-a"},
			},
			{
				name:  "Should reject an empty agent workspace",
				scope: CallerScope{SessionID: "sess-http"},
			},
			{
				name: "Should reject a mismatched scoped session",
				scope: CallerScope{
					SessionID:   "sess-other",
					WorkspaceID: "ws-alpha",
				},
			},
			{
				name: "Should reject operator authority for an agent session",
				scope: CallerScope{
					SessionID:   "sess-http",
					WorkspaceID: "ws-alpha",
					Operator:    true,
				},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				actor := Context{
					Actor:     Identity{Kind: KindAgentSession, Ref: "sess-http"},
					Origin:    Origin{Kind: OriginKindHTTP, Ref: "agent.context"},
					Authority: FullAccessAuthority(),
					Scope:     tt.scope,
				}
				if err := actor.Validate(); err == nil {
					t.Fatal("Context.Validate() error = nil, want scope validation error")
				}
			})
		}
	})
}

func TestIdentityValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		run     func() error
		wantErr error
	}{
		{name: "actor kind valid", run: func() error { return KindHuman.Validate("actor.kind") }},
		{
			name:    "actor kind invalid",
			run:     func() error { return Kind("bot").Validate("actor.kind") },
			wantErr: ErrValidation,
		},
		{name: "origin kind valid", run: func() error { return OriginKindCLI.Validate("origin.kind") }},
		{
			name:    "origin kind invalid",
			run:     func() error { return OriginKind("mqtt").Validate("origin.kind") },
			wantErr: ErrValidation,
		},
		{
			name: "actor identity valid",
			run:  func() error { return (Identity{Kind: KindHuman, Ref: "user-1"}).Validate("actor") },
		},
		{
			name:    "actor identity invalid",
			run:     func() error { return Identity{Kind: KindHuman}.Validate("actor") },
			wantErr: ErrValidation,
		},
		{
			name: "actor identity oversized reference",
			run: func() error {
				return Identity{
					Kind: KindHuman,
					Ref:  strings.Repeat("a", MaxReferenceBytes+1),
				}.Validate("actor")
			},
			wantErr: ErrValidation,
		},
		{
			name: "origin valid",
			run:  func() error { return (Origin{Kind: OriginKindCLI, Ref: "compozy loop start"}).Validate("origin") },
		},
		{
			name:    "origin invalid",
			run:     func() error { return Origin{Kind: OriginKindCLI}.Validate("origin") },
			wantErr: ErrValidation,
		},
		{
			name: "origin oversized reference",
			run: func() error {
				return Origin{
					Kind: OriginKindCLI,
					Ref:  strings.Repeat("o", MaxReferenceBytes+1),
				}.Validate("origin")
			},
			wantErr: ErrValidation,
		},
		{name: "authority valid", run: func() error { return validContext().Authority.Validate("authority") }},
		{name: "authority invalid", run: func() error {
			return Authority{CreateGlobal: true}.Validate("authority")
		}, wantErr: ErrValidation},
		{name: "actor context valid", run: func() error { return validContext().Validate() }},
		{name: "actor context invalid", run: func() error {
			ctx := validContext()
			ctx.Actor.Ref = ""
			return ctx.Validate()
		}, wantErr: ErrValidation},
		{name: "actor context oversized workspace scope", run: func() error {
			ctx := validContext()
			ctx.Scope.WorkspaceID = strings.Repeat("w", MaxReferenceBytes+1)
			return ctx.Validate()
		}, wantErr: ErrValidation},
	}
	for _, tt := range tests {
		t.Run("Should validate "+tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.run()
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("validation error = %v", err)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("validation error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestContextReadScope(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		scope   ReadScope
		wantErr bool
	}{
		{name: "Should accept an internal empty scope"},
		{name: "Should accept one profile", scope: ReadScope{ProfileID: "profile-a"}},
		{name: "Should accept the explicit aggregate", scope: ReadScope{AllProfiles: true}},
		{name: "Should reject a mixed scope", scope: ReadScope{ProfileID: "profile-a", AllProfiles: true}, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := validContext()
			ctx.ReadScope = tt.scope
			err := ctx.Validate()
			if !tt.wantErr {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, ErrValidation) || !errors.Is(err, ErrReadScopeInvalid) {
				t.Fatalf("Validate(mixed scope) error = %v, want both validation sentinels", err)
			}
		})
	}
}

func TestContextReadOnlyFlag(t *testing.T) {
	t.Parallel()

	t.Run("Should mark only the returned copy read-only and omit it from JSON", func(t *testing.T) {
		t.Parallel()

		base := validContext()
		if base.IsReadOnly() {
			t.Fatal("validContext().IsReadOnly() = true, want false")
		}
		ro := base.WithReadOnly()
		if base.IsReadOnly() {
			t.Fatal("WithReadOnly() mutated receiver")
		}
		if !ro.IsReadOnly() {
			t.Fatal("WithReadOnly().IsReadOnly() = false, want true")
		}
		encoded, err := json.Marshal(ro)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		var decoded Context
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.IsReadOnly() {
			t.Fatal("unmarshaled Context.IsReadOnly() = true, want false")
		}
	})
}

func validContext() Context {
	return Context{
		Actor:  Identity{Kind: KindHuman, Ref: "user-1"},
		Origin: Origin{Kind: OriginKindCLI, Ref: "compozy loop start"},
		Scope:  CallerScope{Operator: true}, Authority: FullAccessAuthority(),
	}
}

func TestDeriveActorContextsForSupportedSurfaces(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		derive  func() (Context, error)
		want    Context
		wantErr error
	}{
		{
			name: "Should derive human cli context",
			derive: func() (Context, error) {
				return DeriveHumanContext("user-1", OriginKindCLI, "compozy loop start")
			},
			want: Context{
				Actor:     Identity{Kind: KindHuman, Ref: "user-1"},
				Origin:    Origin{Kind: OriginKindCLI, Ref: "compozy loop start"},
				Authority: FullAccessAuthority(),
				Scope:     CallerScope{Operator: true},
			},
		},
		{
			name: "Should derive agent session context",
			derive: func() (Context, error) {
				return DeriveAgentSessionContext("sess-1", "ws-1")
			},
			want: Context{
				Actor:     Identity{Kind: KindAgentSession, Ref: "sess-1"},
				Origin:    Origin{Kind: OriginKindAgentSession, Ref: "sess-1"},
				Authority: FullAccessAuthority(),
				Scope:     CallerScope{SessionID: "sess-1", WorkspaceID: "ws-1"},
			},
		},
		{
			name: "Should derive automation-linked agent session context",
			derive: func() (Context, error) {
				return DeriveAutomationLinkedAgentSessionContext("sess-1", "ws-1", "run:run-1")
			},
			want: Context{
				Actor:     Identity{Kind: KindAgentSession, Ref: "sess-1"},
				Origin:    Origin{Kind: OriginKindAutomation, Ref: "run:run-1"},
				Authority: FullAccessAuthority(),
				Scope:     CallerScope{SessionID: "sess-1", WorkspaceID: "ws-1"},
			},
		},
		{
			name: "Should derive automation context",
			derive: func() (Context, error) {
				return DeriveAutomationContext("rule:nightly", "")
			},
			want: Context{
				Actor:     Identity{Kind: KindAutomation, Ref: "rule:nightly"},
				Origin:    Origin{Kind: OriginKindAutomation, Ref: "rule:nightly"},
				Authority: FullAccessAuthority(),
			},
		},
		{
			name: "Should derive workspace automation with its policy home",
			derive: func() (Context, error) {
				return DeriveAutomationContextForWorkspace("job:nightly", "ws-1", "run:run-1")
			},
			want: Context{
				Actor:     Identity{Kind: KindAutomation, Ref: "job:nightly"},
				Origin:    Origin{Kind: OriginKindAutomation, Ref: "run:run-1"},
				Authority: FullAccessAuthority(),
				Scope:     CallerScope{WorkspaceID: "ws-1"},
			},
		},
		{
			name: "Should derive extension context",
			derive: func() (Context, error) {
				return DeriveExtensionContext("ext.telegram", "cap.loop.write")
			},
			want: Context{
				Actor:     Identity{Kind: KindExtension, Ref: "ext.telegram"},
				Origin:    Origin{Kind: OriginKindExtension, Ref: "cap.loop.write"},
				Authority: FullAccessAuthority(),
			},
		},
		{
			name: "Should reject human invalid origin",
			derive: func() (Context, error) {
				return DeriveHumanContext("user-1", OriginKindAutomation, "rule:nightly")
			},
			wantErr: ErrValidation,
		},
		{
			name: "Should reject manual actor origin mismatch",
			derive: func() (Context, error) {
				ctx := validContext()
				ctx.Actor.Kind = KindHuman
				ctx.Origin.Kind = OriginKindAutomation
				return ctx, ctx.Validate()
			},
			wantErr: ErrValidation,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := tt.derive()
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("derive() error = %v", err)
				}
				if got != tt.want {
					t.Fatalf("derive() = %#v, want %#v", got, tt.want)
				}
				return
			}
			if err == nil {
				t.Fatal("derive() error = nil, want non-nil")
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("derive() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
