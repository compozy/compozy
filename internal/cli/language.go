package cli

import (
	_ "embed"
	"encoding/json"
	"os"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const cliPortuguese = "pt-BR"

//go:embed locale/pt-BR.json
var portugueseSource []byte

//go:embed locale/output-pt-BR.json
var humanOutputSource []byte

var (
	portugueseCatalog = loadCatalog(portugueseSource)
	portugueseOutput  = loadCatalog(humanOutputSource)
)

func loadCatalog(source []byte) func() map[string]string {
	return sync.OnceValue(func() map[string]string {
		var entries map[string]string
		if err := json.Unmarshal(source, &entries); err != nil {
			panic("invariant: invalid embedded CLI language catalog: " + err.Error())
		}
		return entries
	})
}

// Translate only presentation labels. Values may contain user or provider text.
func humanLabel(source string) string {
	if usePortuguese() {
		if translated, ok := portugueseOutput()[source]; ok {
			return translated
		}
	}
	return source
}

func humanTableLabels(title string, headers []string) (string, []string) {
	if !usePortuguese() {
		return title, headers
	}
	local := make([]string, len(headers))
	for i, header := range headers {
		local[i] = humanLabel(header)
	}
	return humanLabel(title), local
}

// CLI output stays in English unless the caller explicitly requests Portuguese.
func usePortuguese() bool {
	return os.Getenv("COMPOZY_LANG") == cliPortuguese
}

func portugueseText(source string) string {
	if local, ok := portugueseCatalog()[source]; ok {
		return local
	}
	return source
}

func helpLines(source string, examples bool) string {
	lines := strings.Split(source, "\n")
	for i, line := range lines {
		text := strings.TrimSpace(line)
		if examples {
			comment, ok := strings.CutPrefix(text, "# ")
			if !ok {
				continue
			}
			text = comment
		}
		if text != "" {
			lines[i] = strings.Replace(line, text, portugueseText(text), 1)
		}
	}
	return strings.Join(lines, "\n")
}

func translateCommand(cmd *cobra.Command) {
	cmd.Short = portugueseText(cmd.Short)
	cmd.Long = helpLines(cmd.Long, false)
	cmd.Example = helpLines(cmd.Example, true)
	cmd.InitDefaultHelpFlag()
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		switch {
		case strings.HasPrefix(f.Usage, "help for "):
			f.Usage = "ajuda para " + strings.TrimPrefix(f.Usage, "help for ")
		case strings.HasPrefix(f.Usage, "version for "):
			f.Usage = "versão de " + strings.TrimPrefix(f.Usage, "version for ")
		default:
			f.Usage = portugueseText(f.Usage)
		}
	})
}

func translateCommandTree(cmd *cobra.Command) error {
	cmd.InitDefaultCompletionCmd()
	if err := requireCommandTranslations(cmd); err != nil {
		return err
	}
	var visit func(*cobra.Command)
	visit = func(c *cobra.Command) {
		translateCommand(c)
		for _, child := range c.Commands() {
			visit(child)
		}
	}
	visit(cmd)
	return nil
}

func configureLocalizedHelp(root *cobra.Command) {
	if !usePortuguese() {
		return
	}
	show := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		// Do not build a second tree or parse the catalog for machine output.
		translateCommand(cmd)
		for _, child := range cmd.Commands() {
			child.Short = portugueseText(child.Short)
		}
		usage := strings.NewReplacer(
			"Usage:", "Uso:",
			"Examples:", "Exemplos:",
			"Available Commands:", "Comandos disponíveis:",
			"Additional Commands:", "Comandos adicionais:",
			"Global Flags:", "Opções globais:",
			"Flags:", "Opções:",
			"Additional help topics:", "Outros tópicos de ajuda:",
			"[command]", "[comando]",
			"for more information about a command.", "para obter mais informações sobre um comando.",
		).Replace(cmd.UsageTemplate())
		cmd.SetUsageTemplate(usage)
		show(cmd, args)
	})
}
