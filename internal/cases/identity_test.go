package cases

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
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
			require.Equal(t, test.want, got)
			require.Equal(t, test.conflict, errors.Is(err, ErrKeyConflict))
			if !test.conflict {
				require.NoError(t, err)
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
			require.Equal(t, test.keys, got.Keys)
			require.Equal(t, test.rule, got.Rule)
			require.Equal(t, test.evidence, got.Evidence)
			require.Equal(t, test.shared, got.Shared)
		})
	}
	t.Run("Should warn about unknown keys without rejecting the delegation", func(t *testing.T) {
		t.Parallel()
		got := Attribute(AttributionInput{SignalKeys: []string{"missing"}, PickKeys: []string{"A"}})
		require.Equal(t, []string{"missing"}, got.UnknownKeys)
		require.Equal(t, []string{"A"}, got.Keys)
		require.Equal(t, "derived", got.Evidence)
	})
}
