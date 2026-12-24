package source

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestSourceCaseFields(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"", strings.Repeat("a", 200), strings.Repeat("a", 201), "invalid key"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			result := Result{Items: []Item{{Key: "issue", Title: "Issue", CaseKey: key, Status: "invalid"}}}
			if err := ValidateResult(result, Limits{MaxItems: 10}); err != nil {
				t.Fatal(err)
			}
			want := key
			if len(key) > 200 || key == "invalid key" {
				want = ""
			}
			if result.Items[0].CaseKey != want || result.Items[0].Status != "open" {
				t.Fatalf("normalized item = %+v", result.Items[0])
			}
		})
	}
}

func TestSourceCaseFieldDecoding(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		body    string
		warning bool
		invalid bool
	}{
		{body: `{"key":"A","title":"Alert"}`},
		{body: `{"key":"A","title":"Alert","case_key":""}`, warning: true},
		{body: `{"key":"A","title":"Alert","case_key":"incident","status":"resolved"}`},
		{body: `{"key":"A","title":"Alert","unknown":true}`, invalid: true},
	} {
		var item Item
		err := json.Unmarshal([]byte(test.body), &item, json.RejectUnknownMembers(true))
		if (err != nil) != test.invalid {
			t.Fatalf("decode %s: %v", test.body, err)
		}
		if !test.invalid && (len(item.Warnings) > 0) != test.warning {
			t.Fatalf("empty explicit key warning: %+v", item)
		}
		if !test.invalid && (item.Key != "A" || item.Title != "Alert") {
			t.Fatalf("source identity lost during decoding: %+v", item)
		}
		if strings.Contains(test.body, "incident") && (item.CaseKey != "incident" || item.Status != "resolved") {
			t.Fatalf("case fields lost during decoding: %+v", item)
		}
	}
}
