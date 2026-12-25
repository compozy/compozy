package config

import (
	"strings"
	"testing"
	"time"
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
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), "cases.retention") {
					t.Fatalf("err = %v, want an error containing %q", err, "cases.retention")
				}
			}
		})
	}
	t.Run("Should preserve an explicit zero through the global overlay", func(t *testing.T) {
		t.Parallel()
		cfg := Config{Cases: CasesConfig{Retention: 8760 * time.Hour}}
		zero := time.Duration(0)
		err := applyConfigOverlay(&cfg, &configOverlay{Cases: casesOverlay{Retention: &zero}}, RoleFieldSourceGlobal)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := cfg.Cases.Retention; actual != 0 {
			t.Fatalf("cfg.Cases.Retention = %v, want zero", actual)
		}
	})
}
