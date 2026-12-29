package daemon

import (
	"testing"

	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func TestActChildLimits(t *testing.T) {
	t.Parallel()
	const unlimited = workspaceaccess.Unrestricted
	for _, tc := range []struct{ name, author, level, grant, wantLevel, wantGrant string }{
		{"Should keep an operator schedule in the main session", "operator", "", "", "", ""},
		{"Should keep equal authority in the main session", "agent", "auto", unlimited, "", ""},
		{"Should lower the level for equal reach", "agent", "approve-edits", unlimited, "approve-edits", unlimited},
		{"Should restrict reach for equal levels", "agent", "auto", "", "auto", ""},
		{"Should keep the lower main level with less author reach", "agent", "approve-all", "", "auto", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			main := &session.Info{EffectivePermissions: "auto", EffectiveWorkspaceAccess: unlimited}
			limits, err := actChildLimits(
				automation.Job{AuthoredBy: tc.author, AuthorLevel: tc.level, GrantCeiling: tc.grant},
				main,
			)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantLevel == "" {
				if limits != nil {
					t.Fatalf("unexpected child limits: %+v", limits)
				}
			} else if limits == nil || limits.Level != tc.wantLevel || limits.WorkspaceAccess != tc.wantGrant {
				t.Fatalf("child limits: %+v", limits)
			}
			if main.EffectivePermissions != "auto" || main.EffectiveWorkspaceAccess != unlimited {
				t.Fatal("main authority changed")
			}
		})
	}
}
