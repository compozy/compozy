package daemon

import (
	"errors"
	"strings"
	"testing"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

func TestUISurfaceToolError(t *testing.T) {
	t.Parallel()
	t.Run("Should expose a repairable path and named reason", func(t *testing.T) {
		t.Parallel()
		err := uiSurfaceToolError(
			toolspkg.ToolIDUI,
			a2ui.Errorf(a2ui.ReasonUnknownProperty, "/messages/0/text", "unknown property"),
		)
		result, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok {
			t.Fatalf("error = %v, want ToolError", err)
		}
		if result.Code != toolspkg.ErrorCodeInvalidInput || len(result.ReasonCodes) != 1 ||
			result.ReasonCodes[0] != toolspkg.ReasonA2UIUnknownProperty ||
			!strings.Contains(result.Message, "/messages/0/text") {
			t.Fatalf("error = %#v", result)
		}
	})
}
