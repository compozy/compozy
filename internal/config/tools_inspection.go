package config

import (
	"fmt"
	"slices"
	"strings"
)

type InspectionPattern struct {
	Argv []string `toml:"argv" json:"argv"`
}

type ToolsTerminalConfig struct {
	Inspection []InspectionPattern `toml:"inspection" json:"inspection"`
}

func (c ToolsTerminalConfig) Patterns() [][]string {
	out := make([][]string, len(c.Inspection))
	for i, p := range c.Inspection {
		out[i] = slices.Clone(p.Argv)
	}
	return out
}

func (c ToolsTerminalConfig) Clone() ToolsTerminalConfig {
	c.Inspection = slices.Clone(c.Inspection)
	for i := range c.Inspection {
		c.Inspection[i].Argv = slices.Clone(c.Inspection[i].Argv)
	}
	return c
}

func (c ToolsTerminalConfig) Validate() error {
	for i, p := range c.Inspection {
		path := fmt.Sprintf("tools.terminal.inspection[%d].argv", i)
		if len(p.Argv) == 0 || strings.ContainsAny(p.Argv[0], "*/\\ \t") {
			return ValidationError{Path: path, Message: "Specify an executable name as the first argument."}
		}
		for _, arg := range p.Argv {
			if strings.TrimSpace(arg) == "" || strings.ContainsAny(arg, "\x00\r\n") ||
				(arg != "*" && strings.Contains(arg, "*")) {
				return ValidationError{Path: path, Message: "Use a nonempty argument or a single * for a wildcard."}
			}
		}
	}
	return nil
}
