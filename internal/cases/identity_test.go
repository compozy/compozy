package cases

import (
	"errors"
	"reflect"
	"testing"
)

func TestResolveIdentity(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name             string
		explicit, signal *CaseRef
		want             Decision
		conflict         bool
	}{
		{"Should open a case without aliases", nil, nil, Decision{Create: true, AttachExplicit: true}, false},
		{"Should use the explicit alias", &CaseRef{ID: "case-a"}, nil, Decision{CaseID: "case-a"}, false},
		{"Should attach an explicit alias to the signal case", nil, &CaseRef{ID: "case-b"}, Decision{CaseID: "case-b", AttachExplicit: true}, false},
		{"Should preserve matching aliases", &CaseRef{ID: "case-a"}, &CaseRef{ID: "case-a"}, Decision{CaseID: "case-a"}, false},
		{"Should preserve signal membership on conflict", &CaseRef{ID: "case-a"}, &CaseRef{ID: "case-b"}, Decision{CaseID: "case-b"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := ResolveIdentity(test.explicit, test.signal)
			if actual := got; actual != test.want {
				t.Fatalf("got = %#v, want %#v", actual, test.want)
			}
			if actual := errors.Is(err, ErrKeyConflict); actual != test.conflict {
				t.Fatalf("errors.Is(err, ErrKeyConflict) = %#v, want %#v", actual, test.conflict)
			}
			if !test.conflict {
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
			}
		})
	}
}

func TestAttribute(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name           string
		input          AttributionInput
		keys           []string
		rule, evidence string
		shared         bool
	}{
		{"Should prefer explicit attribution", AttributionInput{SignalKeys: []string{"B"}, PickKeys: []string{"A", "B"}, CallerKeys: []string{"A"}}, []string{"B"}, "signal_keys", "recorded", false},
		{"Should derive a single signal pick", AttributionInput{PickKeys: []string{"A"}}, []string{"A"}, "single_signal_pick", "derived", false},
		{"Should inherit the caller signal", AttributionInput{PickKeys: []string{"A", "B"}, CallerKeys: []string{"B"}}, []string{"B"}, "inherited_from_caller", "derived", false},
		{"Should match a unique signal key", AttributionInput{PickKeys: []string{"SHOP-48", "SHOP-482"}, Title: "Investigate SHOP-482"}, []string{"SHOP-482"}, "unique_signal_key", "derived", false},
		{"Should share an ambiguous batch", AttributionInput{PickKeys: []string{"B", "A"}, Title: "A and B"}, []string{"A", "B"}, "shared", "derived", true},
		{"Should share an unmatched batch", AttributionInput{PickKeys: []string{"A", "B"}}, []string{"A", "B"}, "shared", "derived", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := Attribute(test.input)
			if actual := got.Keys; !reflect.DeepEqual(actual, test.keys) {
				t.Fatalf("got.Keys = %#v, want %#v", actual, test.keys)
			}
			if actual := got.Rule; actual != test.rule {
				t.Fatalf("got.Rule = %#v, want %#v", actual, test.rule)
			}
			if actual := got.Evidence; actual != test.evidence {
				t.Fatalf("got.Evidence = %#v, want %#v", actual, test.evidence)
			}
			if actual := got.Shared; actual != test.shared {
				t.Fatalf("got.Shared = %#v, want %#v", actual, test.shared)
			}
		})
	}
	t.Run("Should warn about unknown keys without rejecting the delegation", func(t *testing.T) {
		t.Parallel()
		got := Attribute(AttributionInput{SignalKeys: []string{"missing"}, PickKeys: []string{"A"}})
		if actual := got.UnknownKeys; !reflect.DeepEqual(actual, []string{"missing"}) {
			t.Fatalf("got.UnknownKeys = %#v, want %#v", actual, []string{"missing"})
		}
		if actual := got.Keys; !reflect.DeepEqual(actual, []string{"A"}) {
			t.Fatalf("got.Keys = %#v, want %#v", actual, []string{"A"})
		}
		if actual := got.Evidence; actual != "derived" {
			t.Fatalf("got.Evidence = %#v, want %#v", actual, "derived")
		}
	})
}
