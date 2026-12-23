package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCasesConfig(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		retention time.Duration
		valid     bool
	}{
		{"Should keep cases indefinitely at zero", 0, true},
		{"Should accept the minimum retention", 48 * time.Hour, true},
		{"Should reject a retention below the minimum", time.Hour, false},
		{"Should reject a negative retention", -time.Hour, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := (CasesConfig{Retention: test.retention}).Validate()
			if test.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "cases.retention")
			}
		})
	}
	t.Run("Should preserve an explicit zero through the global overlay", func(t *testing.T) {
		t.Parallel()
		cfg := Config{Cases: CasesConfig{Retention: 8760 * time.Hour}}
		zero := time.Duration(0)
		err := applyConfigOverlay(&cfg, &configOverlay{Cases: casesOverlay{Retention: &zero}}, RoleFieldSourceGlobal)
		require.NoError(t, err)
		require.Zero(t, cfg.Cases.Retention)
	})
}
