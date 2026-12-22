package overview

import (
	"bytes"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"io"
	"strings"
	"sync"

	"github.com/compozy/compozy/sdk/go/panel"
)

//go:embed templates/*.tmpl assets/css/*.css assets/*.woff2 assets/*.tsv
var assets embed.FS

func mustAsset(name string) string {
	data, err := assets.ReadFile(name)
	if err != nil {
		panic(fmt.Errorf("overview: read embedded %s: %w", name, err))
	}
	return string(data)
}

// styleSheets are the parts of the page style sheet in cascade order. The media rules come last.
var styleSheets = []string{
	"1-base.css", "2-figures.css", "3-flows.css", "4-details.css", "5-delivery.css", "6-media.css",
}

// The style sheet embeds Figtree as a data URL. The face is licensed under the SIL Open Font
// License 1.1. See assets/FIGTREE-OFL.txt.
var pageStyle = sync.OnceValue(func() template.CSS {
	font := base64.StdEncoding.EncodeToString([]byte(mustAsset("assets/figtree.woff2")))
	face := "/* Figtree: Copyright 2022 The Figtree Project Authors. SIL Open Font License 1.1. */\n" +
		"@font-face{font-family:Figtree;src:url(data:font/woff2;base64," + font +
		") format(\"woff2\");font-weight:300 900;font-display:swap}\n"
	var sheet strings.Builder
	sheet.WriteString(face)
	for _, name := range styleSheets {
		sheet.WriteString(mustAsset("assets/css/" + name))
	}
	//nolint:gosec // The style sheet and the font are embedded constants, never authored text.
	return template.CSS(sheet.String())
})

var baseTemplate = sync.OnceValue(func() *template.Template {
	funcs := templateFuncs(locale{code: localeEnglish})
	return template.Must(template.New("page").Funcs(funcs).ParseFS(assets, "templates/*.tmpl"))
})

// Render writes page as one self-contained HTML document. The document has no scripts and loads
// nothing from the network. messages must hold the spec_overview domain of the extension
// catalogs (extensions/spec-cycle/messages/spec_overview).
func Render(w io.Writer, messages *panel.Messages, page *Page) error {
	if messages == nil {
		return errors.New("overview: render: nil messages")
	}
	if page == nil {
		return errors.New("overview: render: nil page")
	}
	lang := pageLocale(page.Lang, messages)
	tmpl, err := baseTemplate().Clone()
	if err != nil {
		return fmt.Errorf("overview: render: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Funcs(templateFuncs(lang)).ExecuteTemplate(&buf, "page", newView(page, lang)); err != nil {
		return fmt.Errorf("overview: render: %w", err)
	}
	if _, err := buf.WriteTo(w); err != nil {
		return fmt.Errorf("overview: write: %w", err)
	}
	return nil
}

func templateFuncs(lang locale) template.FuncMap {
	return template.FuncMap{
		"md":       inline,
		"prose":    prose,
		"icon":     icon,
		"style":    pageStyle,
		"t":        lang.text,
		"n":        lang.count,
		"num":      lang.number,
		"int":      lang.integer,
		"tone":     toneClass,
		"heading":  heading,
		"add":      func(a, b int) int { return a + b },
		"answer":   func(a Answer) string { return lang.text("spec_overview_answer_" + string(a)) },
		"other":    otherAnswer,
		"fmt":      func(key string, args ...any) string { return lang.format(key, pairs(args)) },
		"layers":   lang.layers,
		"ctx":      func(level int, value any) map[string]any { return map[string]any{"L": level, "V": value} },
		"toneIcon": toneIcon,
		"toneText": func(t Tone) string {
			if toneClass(t) == "" {
				return ""
			}
			return lang.text("spec_overview_tone_" + string(t))
		},
		"columns": timelineColumns,
	}
}

// pairs turns alternating names and values into message inputs.
func pairs(args []any) map[string]any {
	values := make(map[string]any, len(args)/2)
	for i := 0; i+1 < len(args); i += 2 {
		if name, ok := args[i].(string); ok {
			values[name] = args[i+1]
		}
	}
	return values
}

// toneClass maps a tone to the class suffix of the style sheet.
func toneClass(t Tone) string {
	switch t {
	case ToneGood:
		return "ok"
	case ToneBad:
		return "no"
	case ToneWarn:
		return "at"
	default:
		return ""
	}
}

// toneIcon returns the icon that repeats the meaning of a tone, so color is never the only signal.
func toneIcon(t Tone, neutral string) string {
	switch t {
	case ToneGood:
		return "check"
	case ToneBad:
		return "shield-alert"
	case ToneWarn:
		return "triangle-alert"
	default:
		return neutral
	}
}

func timelineColumns(lanes []Lane) int {
	columns := 1
	for _, lane := range lanes {
		for _, event := range lane.Events {
			columns = max(columns, event.At)
		}
	}
	return columns
}

func otherAnswer(a Answer) Answer {
	if a == AnswerYes {
		return AnswerNo
	}
	return AnswerYes
}

// heading opens or closes a heading of a fixed level. Level is 2 in the lead and 3 in sections.
func heading(level int, closing bool, class string) template.HTML {
	level = min(max(level, 2), 6)
	if closing {
		return template.HTML(fmt.Sprintf("</h%d>", level)) //nolint:gosec // Fixed markup.
	}
	if class == "" {
		return template.HTML(fmt.Sprintf("<h%d>", level)) //nolint:gosec // Fixed markup.
	}
	// The class names come from the templates, never from authored text.
	safe := strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, class)
	return template.HTML(fmt.Sprintf(`<h%d class="%s">`, level, safe)) //nolint:gosec // Filtered class.
}
