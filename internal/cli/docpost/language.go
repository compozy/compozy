package docpost

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed pt-BR.json
var portugueseSource []byte

var portugueseCatalog = sync.OnceValue(func() map[string]string {
	var entries map[string]string
	if err := json.Unmarshal(portugueseSource, &entries); err != nil {
		panic("invariant: invalid embedded CLI reference catalog: " + err.Error())
	}
	return entries
})

func docText(source string) string {
	if local, ok := portugueseCatalog()[source]; ok {
		return local
	}
	return source
}

// Cobra owns command text. Only headings, output tables and option annotations remain here.
func portugueseDocument(body string) string {
	lines := strings.Split(body, "\n")
	var fence, options, output bool
	for i, line := range lines {
		if strings.HasPrefix(line, "~~~") || strings.HasPrefix(line, "```") {
			fence = !fence
			continue
		}
		if fence {
			if options {
				lines[i] = strings.Replace(line, " (default ", " (padrão ", 1)
			}
			continue
		}
		if strings.HasPrefix(line, "##") {
			options = line == "### Options" || line == "### Options inherited from parent commands"
			output = line == "## Output Formats"
			lines[i] = docText(line)
			continue
		}
		if strings.HasPrefix(line, "| Command ") {
			lines[i] = strings.Replace(
				strings.Replace(line, "| Command ", "| Comando ", 1),
				"| Description ",
				"| Descrição ",
				1,
			)
		}
		if !output {
			continue
		}
		if !strings.HasPrefix(line, "|") {
			lines[i] = docText(line)
			continue
		}
		cells := strings.Split(line, "|")
		for j, cell := range cells {
			text := strings.TrimSpace(cell)
			if text != "" {
				cells[j] = strings.Replace(cell, text, docText(text), 1)
			}
		}
		lines[i] = strings.Join(cells, "|")
	}
	return strings.Join(lines, "\n")
}
