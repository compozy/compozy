package heartbeat

import (
	"testing"

	"github.com/compozy/compozy/internal/heartbeat/source"
)

func TestSourceCaseDigest(t *testing.T) {
	t.Parallel()
	batch := PollBatch{Sources: []PolledSource{{Ref: source.Ref{ID: "issues", Script: "poll"},
		Result: source.Result{Items: []source.Item{{Key: "A", Title: "Alert"}}}}}}
	before := CheckDigest{}
	if err := AppendSourceDigest(&before, batch, 3); err != nil {
		t.Fatal(err)
	}
	batch.Sources[0].Result.Items[0].CaseKey = "incident"
	batch.Sources[0].Result.Items = append(batch.Sources[0].Result.Items,
		source.Item{Key: "B", Title: "Resolved", Status: "resolved"})
	after := CheckDigest{}
	if err := AppendSourceDigest(&after, batch, 3); err != nil {
		t.Fatal(err)
	}
	if before.Fingerprint != after.Fingerprint || len(after.Items) != 1 {
		t.Fatalf("case metadata changed the digest: before=%+v after=%+v", before, after)
	}
	batch.Sources[0].Result.Items[0].Status = "resolved"
	if items := batch.DigestItems(3); len(items) != 0 {
		t.Fatalf("resolved items entered digest: %+v", items)
	}
}
