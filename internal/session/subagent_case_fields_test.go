package session

import "testing"

func TestSubagentSignalKeysFingerprint(t *testing.T) {
	t.Parallel()
	req := subagentTestRequest()
	want, err := subagentFingerprint(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, keys := range [][]string{{"A"}, {"B", "unknown"}, {"A", "A"}} {
		req.SignalKeys = keys
		got, err := subagentFingerprint(req)
		if err != nil || got != want {
			t.Fatalf("signal keys changed replay identity: %v, %q != %q", err, got, want)
		}
	}
}
