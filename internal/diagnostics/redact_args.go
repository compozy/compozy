package diagnostics

import (
	"strings"

	"github.com/compozy/compozy/internal/redact"
	"mvdan.cc/sh/v3/syntax"
)

// RedactArgs redacts argument values while preserving sensitive flag context and argument boundaries.
func RedactArgs(args []string) []string {
	if args == nil {
		return nil
	}
	result := make([]string, len(args))
	sensitive, shellScript := false, false
	for i, arg := range args {
		flag, isFlag := strings.CutPrefix(arg, "--")
		name, _, inline := strings.Cut(flag, "=")
		switch {
		case sensitive:
			result[i] = redactedValue
		case shellScript && (inline || strings.Contains(arg, "--")):
			result[i] = Redact(maskShellSecrets(arg))
		case inline && ((isFlag && redact.IsSensitiveKey(name)) || redact.IsSensitiveAssignmentName(name)):
			// The whole inline value is secret, even when it holds spaces or commas.
			key, _, _ := strings.Cut(arg, "=")
			result[i] = Redact(key) + "=" + redactedValue
		default:
			result[i] = Redact(arg)
		}
		shellScript = !sensitive && isShellCommandFlag(arg)
		sensitive = !sensitive && isSensitiveFlag(arg)
	}
	return result
}

func isSensitiveFlag(arg string) bool {
	flag, ok := strings.CutPrefix(arg, "--")
	return ok && !strings.ContainsAny(flag, "= \t\r\n") && redact.IsSensitiveKey(flag)
}

func isShellCommandFlag(arg string) bool {
	flags, ok := strings.CutPrefix(arg, "-")
	return ok && !strings.HasPrefix(flags, "-") && strings.Contains(flags, "c")
}

// Shell words can join escaped, quoted and literal fragments in one value.
// Parse the source without expanding it, then keep the following commands intact.
func maskShellSecrets(script string) string {
	file, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return redactedValue
	}
	var out strings.Builder
	copied := 0
	values := make(map[*syntax.Word]bool)
	syntax.Walk(file, func(node syntax.Node) bool {
		var flagValue bool
		switch n := node.(type) {
		case *syntax.CallExpr:
			markSensitiveValues(n.Args, values)
			return true
		case *syntax.Word:
			flagValue = values[n]
		case *syntax.Assign:
		default:
			return true
		}
		start, end := int(node.Pos().Offset()), int(node.End().Offset())
		if start < copied || end > len(script) || end <= start {
			return true
		}
		if !flagValue {
			key, _, ok := strings.Cut(script[start:end], "=")
			if !ok || !redact.IsSensitiveAssignmentName(key) {
				return true
			}
			start += len(key) + 1
		}
		out.WriteString(script[copied:start])
		out.WriteString(redactedValue)
		copied = end
		return false
	})
	if copied == 0 {
		return script
	}
	out.WriteString(script[copied:])
	return out.String()
}

// Flag values belong to one command, even when the script contains nested calls.
func markSensitiveValues(args []*syntax.Word, values map[*syntax.Word]bool) {
	sensitive := false
	for _, word := range args {
		if sensitive {
			values[word] = true
			sensitive = false
			continue
		}
		sensitive = isSensitiveFlag(word.Lit())
	}
}
