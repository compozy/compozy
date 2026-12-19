package panel_test

import (
	"testing"
	"testing/fstest"

	"github.com/compozy/compozy/sdk/go/panel"
)

func TestPanelMessages(t *testing.T) {
	catalog := func(translation string) fstest.MapFS {
		return fstest.MapFS{
			"messages/en.json":    {Data: []byte(`{"report":"{member} used {count} tokens"}`)},
			"messages/pt-BR.json": {Data: []byte(translation)},
		}
	}
	t.Run("views share a catalog without changing the other view or its input", func(t *testing.T) {
		m, err := panel.LoadMessages(catalog(`{"report":"{count} tokens usados por {member}"}`))
		if err != nil {
			t.Fatal(err)
		}
		args := map[string]any{"count": 1200, "member": "{count}"}
		if got := m.Format("pt-BR", "report", args); got != "1.200 tokens usados por {count}" {
			t.Fatalf("Portuguese report = %q", got)
		}
		for _, locale := range []string{"en", "", "other"} {
			if got := m.Format(locale, "report", args); got != "{count} used 1200 tokens" {
				t.Fatalf("report for %q = %q", locale, got)
			}
		}
	})
	t.Run("rejects missing keys or incompatible inputs", func(t *testing.T) {
		for _, invalid := range []string{`{}`, `{"unknown":"{member} {count}"}`, `{"report":"{actor} {count}"}`, `{"report":"{member} {count} {"}`} {
			if _, err := panel.LoadMessages(catalog(invalid)); err == nil {
				t.Fatalf("accepted %s", invalid)
			}
		}
	})
}
