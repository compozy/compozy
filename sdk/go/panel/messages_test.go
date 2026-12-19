package panel_test

import (
	"testing"
	"testing/fstest"

	"github.com/compozy/compozy/sdk/go/panel"
)

func TestPanelMessages(t *testing.T) {
	catalog := func(translation string) fstest.MapFS {
		return fstest.MapFS{
			"messages/demo/en.json":    {Data: []byte(`{"demo_report":"{member} used {count} tokens"}`)},
			"messages/demo/pt-BR.json": {Data: []byte(translation)},
		}
	}
	t.Run("views share a catalog without changing the other view or its input", func(t *testing.T) {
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
	t.Run("rejects missing keys or incompatible inputs", func(t *testing.T) {
		for _, invalid := range []string{`{}`, `{"unknown":"{member} {count}"}`, `{"demo_report":"{actor} {count}"}`, `{"demo_report":"{member} {count} {"}`} {
			if _, err := panel.LoadMessages(catalog(invalid)); err == nil {
				t.Fatalf("accepted %s", invalid)
			}
		}
	})
}
