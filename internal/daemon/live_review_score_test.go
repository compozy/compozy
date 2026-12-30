//go:build integration && release_score && !windows

package daemon

import (
	"testing"

	"github.com/compozy/compozy/internal/testutil/reviewscore"
)

// TestLiveReviewerScore consumes up to 130 billable calls. Only the release harness enables this test.
func TestLiveReviewerScore(t *testing.T) {
	provider := releaseScoreValue(t, "PROVIDER")
	model := releaseScoreValue(t, "MODEL")
	instance := releaseScoreValue(t, "INSTANCE")
	output := releaseScoreOutput(t)
	report, err := reviewscore.Run(t.Context(), liveScoreRunner(t), provider, model, instance)
	if writeErr := output.Encode(report); writeErr != nil {
		t.Fatal(writeErr)
	}
	if err != nil || !report.Passed {
		t.Fatalf("The reviewer failed the release criteria. See the score report. %v", err)
	}
}
