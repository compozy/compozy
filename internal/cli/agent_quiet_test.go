package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
)

func testQuietTimeFilters(t *testing.T) {
	t.Helper()
	t.Run("Should normalize both time bounds with the shared duration and timestamp parser", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		for _, name := range []string{"since", "until"} {
			for _, tc := range []struct {
				value, want string
				fail        bool
			}{
				{"24h", "2026-11-30T12:00:00Z", false},
				{"2026-11-30T09:00:00-03:00", "2026-11-30T12:00:00Z", false},
				{"-1h", "", true}, {"invalid", "", true},
			} {
				got, err := checkInTimeFilter(name, tc.value, func() time.Time { return now })
				if (err != nil) != tc.fail || got != tc.want {
					t.Fatalf("%s %q: %q %v", name, tc.value, got, err)
				}
			}
		}
	})
}

func testQuietFooter(t *testing.T) {
	t.Helper()
	t.Run("Should show the documented human footer and count failed agent source pairs", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", "en")
		at := time.Date(2026, 2, 24, 12, 0, 0, 0, time.Local)
		result := contract.QuietCheckInsResponse{QuietCheckSummary: agentinstance.QuietCheckSummary{
			HistoryFrom: at.Format(time.RFC3339),
			Groups: []agentinstance.QuietCheckGroup{
				{
					AgentName: "Triage Lead",
					Reason:    "nothing_changed",
					Count:     31,
					FirstAt: at.Format(
						time.RFC3339,
					),
					LastAt:   at.Add(time.Hour).Format(time.RFC3339),
					Evidence: "recorded",
				},
			},
			SourceFailures: []agentinstance.QuietSourceFailure{
				{AgentInstanceID: "first", SourceID: "alarms", CalledModelCount: 1},
			},
		}}
		text := instanceQuietText(result)
		for _, want := range []string{"Triage Lead\tNothing changed\t31\t12:00\t13:00", "\n\nHistory starts on 24 Feb. 1 source failed in this period.\n"} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q: %q", want, text)
			}
		}
		result.SourceFailures = append(
			result.SourceFailures,
			agentinstance.QuietSourceFailure{AgentInstanceID: "second", SourceID: "alarms"},
		)
		result.UnknownTotal = 1
		text = instanceQuietText(result)
		if !strings.Contains(text, "2 sources failed in this period. Unrecorded source results: 1.") {
			t.Fatal(text)
		}
	})
}
