package daemon

import (
	"encoding/json"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func TestDeliveryReport(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"unchecked", "done", "blocked", "waiting", "needs_you"} {
		t.Run("Should report "+state+" with the original request identity", func(t *testing.T) {
			t.Parallel()
			report, err := deliveryReport(
				store.DeliveryCheck{
					OriginSessionID: "first",
					RequestID:       "request",
					CheckedTurnID:   "last",
					State:           state,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := report.Validate(); err != nil {
				t.Fatal(err)
			}
			var payload map[string]string
			if err := json.Unmarshal(report.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if payload["origin_session_id"] != "first" || payload["request_id"] != "request" ||
				payload["turn_id"] != "last" ||
				payload["delivery_state"] != state ||
				(state == "unchecked") != (report.Kind == "delivery_unchecked") {
				t.Fatalf("report=%+v", report)
			}
		})
	}
}
