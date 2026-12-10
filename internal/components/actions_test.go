package components

import (
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/transcriptblock"
)

func TestAuthorizeAction(t *testing.T) {
	t.Parallel()

	t.Run("Should reject tool actions targeting another extension [UT-023]", func(t *testing.T) {
		t.Parallel()
		action := transcriptblock.Action{Kind: transcriptblock.ActionTool, Tool: "ext__other__assign_issue"}
		if err := authorizeAction("fixture", action, true); !errors.Is(err, ErrActionForbidden) {
			t.Fatalf("foreign tool authorization = %v", err)
		}
		action.Tool = "assign_issue"
		if err := authorizeAction("fixture", action, true); err != nil {
			t.Fatalf("owned tool authorization = %v", err)
		}
	})

	t.Run("Should require the current sessions prompt grant [UT-024]", func(t *testing.T) {
		t.Parallel()
		action := transcriptblock.Action{Kind: transcriptblock.ActionPromptSession}
		if err := authorizeAction("fixture", action, false); !errors.Is(err, ErrActionForbidden) {
			t.Fatalf("authorization without grant = %v", err)
		}
		if err := authorizeAction("fixture", action, true); err != nil {
			t.Fatalf("authorization with grant = %v", err)
		}
		if err := authorizeAction("", action, true); !errors.Is(err, ErrActionForbidden) {
			t.Fatalf("authorization without owner = %v", err)
		}
	})
}
