package daemon

import (
	"errors"
	"net/http"
	"testing"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

// UT-097. Check the caller before resolving or forwarding an agent's computer argument.
func TestReleaseCheckoutForwardingPrincipal(t *testing.T) {
	t.Run("Should refuse an agent before resolving the remote computer", func(t *testing.T) {
		t.Parallel()
		forwarder := &nativeComputerForwarder{}
		id := toolspkg.ToolIDSessionComputerMoveReleaseCheckout
		target, err := forwarder.ResolveComputer(t.Context(), toolspkg.Scope{SessionID: "sess_agent"},
			toolspkg.Descriptor{ID: id}, toolspkg.CallRequest{ToolID: id, ForwardComputer: "remote"})
		reply, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || reply.Code != "move_operator_only" || reply.HTTPStatus != http.StatusForbidden || target != "" {
			t.Fatalf("resolve returned target %q and error %v", target, err)
		}
	})
}
