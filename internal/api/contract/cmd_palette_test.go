package contract

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/tools"
)

func TestToolApprovalStatusFromDomain(t *testing.T) {
	t.Parallel()
	expiry := time.Date(2027, 1, 4, 9, 12, 0, 0, time.UTC)
	for _, origin := range []tools.ApprovalOrigin{
		tools.ApprovalOriginHostedTool, tools.ApprovalOriginProviderRequest,
		tools.ApprovalOriginPalette, tools.ApprovalOriginComponent,
	} {
		t.Run("Should preserve the expiry on a timed out held action for "+string(origin), func(t *testing.T) {
			t.Parallel()
			response := ToolApprovalStatusFromDomain(&tools.ApprovalStatus{
				Origin: origin, ApprovalStatus: tools.ApprovalTimedOut,
				ExpiresAt: expiry, ResolvedAt: new(expiry.Add(time.Hour)),
			})
			if origin.Held() {
				if response.ExpiresAt == nil || !response.ExpiresAt.Equal(expiry) {
					t.Fatalf("expires_at = %v, want %v", response.ExpiresAt, expiry)
				}
			} else if response.ExpiresAt != nil {
				t.Fatalf("unexpected expires_at = %v", response.ExpiresAt)
			}
		})
	}
}
