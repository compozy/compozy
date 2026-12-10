package transcript_test

import (
	"encoding/json"
	"testing"

	"github.com/compozy/compozy/sdk/go/transcript"
)

func TestBlock(t *testing.T) {
	t.Parallel()

	t.Run("Should serialize the v1 envelope and node props [UT-037]", func(t *testing.T) {
		t.Parallel()
		block := transcript.NewBlock(transcript.Card(transcript.CardProps{Title: "Issue"},
			transcript.Badge("Done", transcript.ToneSuccess),
		))
		data, err := json.Marshal(block)
		const expected = `{"block":"v1","root":{"type":"card","props":{"title":"Issue"},"children":[{"type":"badge","props":{"label":"Done","tone":"success"}}]}}`
		if err != nil || string(data) != expected {
			t.Fatalf("Marshal() = %s, %v; want %s", data, err, expected)
		}
	})
}
