package daemon

import (
	"reflect"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestSessionPolicyGateAppliesEvidencePermissionPolicy(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve configured permission mode while appending evidence guidance", func(t *testing.T) {
		t.Parallel()

		opts := session.CreateOpts{Permissions: compozyconfig.PermissionModeDenyAll}
		applySessionPermissionPolicy(&opts, SessionPolicy{
			Runtime: SessionRuntimePolicy{Mode: SessionRuntimeModeEvidence},
		})

		if got, want := opts.Permissions, compozyconfig.PermissionModeDenyAll; got != want {
			t.Fatalf("Permissions = %q, want configured %q", got, want)
		}
		if !strings.Contains(opts.PromptOverlay, "Runtime evidence mode is enabled") {
			t.Fatalf("PromptOverlay = %q, want evidence guidance", opts.PromptOverlay)
		}
	})
}

func TestSessionPolicyGateAppliesAllowedToolsNarrowing(t *testing.T) {
	t.Parallel()

	t.Run("Should normalize concrete allowed tools", func(t *testing.T) {
		t.Parallel()

		opts := session.CreateOpts{}
		err := applyAllowedToolsNarrowing(&opts, []string{
			" " + toolspkg.ToolIDLoopStatus.String() + " ",
			toolspkg.ToolIDLoopRun.String(),
			toolspkg.ToolIDLoopRun.String(),
		})
		if err != nil {
			t.Fatalf("applyAllowedToolsNarrowing() error = %v", err)
		}
		want := []string{toolspkg.ToolIDLoopRun.String(), toolspkg.ToolIDLoopStatus.String()}
		if !reflect.DeepEqual(opts.AllowedToolsOverride, want) {
			t.Fatalf("AllowedToolsOverride = %#v, want %#v", opts.AllowedToolsOverride, want)
		}
	})

	t.Run("Should reject non canonical requested tools", func(t *testing.T) {
		t.Parallel()

		err := applyAllowedToolsNarrowing(&session.CreateOpts{}, []string{"Read"})
		if err == nil || !strings.Contains(err.Error(), "allowed_tools[0]") {
			t.Fatalf("applyAllowedToolsNarrowing() error = %v, want indexed validation error", err)
		}
	})
}
