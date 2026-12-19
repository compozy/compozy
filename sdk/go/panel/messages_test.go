package panel_test

import (
	"testing"
	"testing/fstest"

	"github.com/compozy/compozy/sdk/go/panel"
)

func TestPanelMessages(t *testing.T) {
	t.Parallel()
	catalog := func(translation string) fstest.MapFS {
		return fstest.MapFS{
			"messages/demo/en.json":    {Data: []byte(`{"demo_report":"{member} used {count} tokens"}`)},
			"messages/demo/pt-BR.json": {Data: []byte(translation)},
		}
	}
	t.Run("Should share messages across views without replacing input values", func(t *testing.T) {
		m, err := panel.LoadMessages(catalog(`{"demo_report":"{count} tokens usados por {member}"}`))
		if err != nil {
			t.Fatal(err)
		}
		args := map[string]any{"count": 1200, "member": "{count}"}
		if got := m.Format("pt-BR", "demo_report", args); got != "1.200 tokens usados por {count}" {
			t.Fatalf("Portuguese report = %q", got)
		}
		for _, locale := range []string{"en", "", "other"} {
			if got := m.Format(locale, "demo_report", args); got != "{count} used 1200 tokens" {
				t.Fatalf("report for %q = %q", locale, got)
			}
		}
	})
	t.Run("Should reject missing keys or incompatible inputs", func(t *testing.T) {
		for _, invalid := range []string{`{}`, `{"unknown":"{member} {count}"}`, `{"demo_report":"{actor} {count}"}`, `{"demo_report":"{member} {count} {"}`} {
			if _, err := panel.LoadMessages(catalog(invalid)); err == nil {
				t.Fatalf("accepted %s", invalid)
			}
		}
	})
}

func TestPanelNumbers(t *testing.T) {
	t.Parallel()
	t.Run("Should group signed counts only for the requested locale", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			locale string
			input  int64
			want   string
		}{
			{"pt-BR", 0, "0"},
			{"pt-BR", 999, "999"},
			{"pt-BR", 1234567, "1.234.567"},
			{"pt-BR", -1234567, "-1.234.567"},
			{"en", 1234567, "1234567"},
			{"", 1234567, "1234567"},
		} {
			if got := panel.FormatCount(tc.locale, tc.input); got != tc.want {
				t.Errorf("FormatCount(%q, %d) = %q, want %q", tc.locale, tc.input, got, tc.want)
			}
		}
	})
	t.Run("Should round costs before grouping the whole amount", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			locale string
			input  float64
			want   string
		}{
			{"pt-BR", 0, "0,00"},
			{"pt-BR", -1000.126, "-1.000,13"},
			{"pt-BR", 999.999, "1.000,00"},
			{"pt-BR", 0.004, "0,00"},
			{"en", -1000.126, "-1000.13"},
		} {
			if got := panel.FormatCost(tc.locale, tc.input); got != tc.want {
				t.Errorf("FormatCost(%q, %v) = %q, want %q", tc.locale, tc.input, got, tc.want)
			}
		}
	})
}
