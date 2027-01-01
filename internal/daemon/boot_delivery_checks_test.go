package daemon

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

// UT-006
func TestDeliveryReport(t *testing.T) {
	t.Run("Should report the redacted finding with only the tool and status", func(t *testing.T) {
		t.Parallel()
		report, err := deliveryReport(
			store.DeliveryCheck{
				OriginSessionID: "first",
				RequestID:       "request",
				CheckedTurnID:   "last",
				State:           "blocked",
				Gap:             "TestBilling did not run. token=gap-secret",
				NextAction:      "Run TestBilling. token=step-secret",
				EvidenceJSON:    `[{"tool":"edit","status":"ok","result":"private"}]`,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := report.Validate(); err != nil {
			t.Fatal(err)
		}
		var payload struct {
			Gap        string              `json:"gap"`
			NextAction string              `json:"next_action"`
			Evidence   []map[string]string `json:"evidence"`
			Detail     string              `json:"detail"`
		}
		if err := json.Unmarshal(report.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if report.Kind != "activity" || report.SourceKey != "turn:delivery:first:last" ||
			payload.Detail != "Delivery state: blocked." || !strings.Contains(payload.Gap, "TestBilling") ||
			!strings.Contains(
				payload.NextAction,
				"Run TestBilling",
			) || strings.Contains(string(report.Payload), "-secret") ||
			len(payload.Evidence) != 1 || len(payload.Evidence[0]) != 2 ||
			payload.Evidence[0]["tool"] != "edit" || payload.Evidence[0]["status"] != "ok" {
			t.Fatalf("delivery report = %s", report.Payload)
		}
	})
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
			for _, key := range []string{"gap", "next_action", "evidence"} {
				if _, ok := payload[key]; ok {
					t.Errorf("unexpected field %s", key)
				}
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
