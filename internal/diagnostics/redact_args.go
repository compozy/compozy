package diagnostics

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/redact"
	"mvdan.cc/sh/v3/syntax"
)

// RedactArgs masks a complete command line for storage.
func RedactArgs(argv []string) []string {
	return redactArgs(argv, commandScriptIndex(argv), false)
}

// RedactCommandArgs handles records that store the executable separately.
func RedactCommandArgs(command string, args []string) []string {
	return redactArgs(args, shellScriptIndex(command, args), false)
}

// RedactReviewArgs keeps executable substitutions visible in approval previews.
// The second result identifies the script argument, or -1 for an ordinary command.
func RedactReviewArgs(argv []string) ([]string, int) {
	index := commandScriptIndex(argv)
	return redactArgs(argv, index, true), index
}

func redactArgs(args []string, scriptIndex int, review bool) []string {
	if args == nil {
		return nil
	}
	result := make([]string, len(args))
	sensitive := false
	for i, arg := range args {
		flag, isFlag := strings.CutPrefix(arg, "--")
		name, _, inline := strings.Cut(flag, "=")
		switch {
		case sensitive:
			result[i] = redactedValue
		case i == scriptIndex:
			result[i] = Redact(maskShellSecrets(arg, review))
		case inline && ((isFlag && redact.IsSensitiveKey(name)) || redact.IsSensitiveAssignmentName(name)):
			// The whole inline value is secret, even when it holds spaces or commas.
			key, _, _ := strings.Cut(arg, "=")
			result[i] = Redact(key) + "=" + redactedValue
		default:
			result[i] = Redact(arg)
		}
		sensitive = !sensitive && isSensitiveFlag(arg)
	}
	return result
}

func isSensitiveFlag(arg string) bool {
	flag, ok := strings.CutPrefix(arg, "-")
	return ok && !strings.ContainsAny(flag, "= \t\r\n") && redact.IsSensitiveKey(strings.TrimPrefix(flag, "-"))
}

var shellShortOptions = regexp.MustCompile(`^[-+][a-zA-Z]+$`)

func commandScriptIndex(argv []string) int {
	for i, command := range argv {
		if name, _, ok := strings.Cut(command, "="); ok && syntax.ValidName(name) {
			continue
		}
		if index := shellScriptIndex(command, argv[i+1:]); index >= 0 {
			return i + 1 + index
		}
		break
	}
	return -1
}

func shellScriptIndex(command string, args []string) int {
	if isShell(command) {
		return scriptArgument(args)
	}
	// Wrappers can add options, environment assignments and other wrappers.
	// Require a shell executable and its command option before parsing any argument.
	switch filepath.Base(command) {
	case "env", "sudo", "doas", "timeout", "gtimeout", "nice", "stdbuf",
		"command", "exec", "nohup", "time", "builtin":
		for i, arg := range args {
			if !isShell(arg) {
				continue
			}
			if index := scriptArgument(args[i+1:]); index >= 0 {
				return i + 1 + index
			}
		}
	}
	return -1
}

func isShell(command string) bool {
	switch filepath.Base(command) {
	case "sh", "bash", "dash", "zsh", "ksh", "fish":
		return true
	default:
		return false
	}
}

func scriptArgument(args []string) int {
	script, operand := false, false
	for i, arg := range args {
		if operand {
			operand = false
			continue
		}
		switch {
		case arg == "--":
			if script && i+1 < len(args) {
				return i + 1
			}
			return -1
		case arg == "--rcfile" || arg == "--init-file":
			operand = true
		case arg == "--command":
			script = true
		case shellShortOptions.MatchString(arg):
			script = script || strings.HasPrefix(arg, "-") && strings.Contains(arg, "c")
			operand = strings.HasSuffix(arg, "o") || strings.HasSuffix(arg, "O")
		case strings.HasPrefix(arg, "--") && !strings.ContainsAny(arg, " \t\n"):
			continue
		case script:
			return i
		default:
			return -1
		}
	}
	return -1
}

// Shell words can join escaped, quoted and literal fragments in one value.
// Parse the source without expanding it, then keep the following commands intact.
func maskShellSecrets(script string, review bool) string {
	var file syntax.File
	for stmt, err := range syntax.NewParser().StmtsSeq(strings.NewReader(script)) {
		if err != nil {
			if !review {
				return redactedValue
			}
			// A shell can run complete statements before a syntax error.
			end := int(file.End().Offset())
			return maskShellNode(script, &file, 0, end, true) + reviewShellSuffix(script[end:])
		}
		file.Stmts = append(file.Stmts, stmt)
	}
	return maskShellNode(script, &file, 0, len(script), review)
}

// Fish blocks omit Bash keywords such as then and fi. Recover missing grammar
// tokens only when the parser can still locate every word and substitution.
func reviewShellSuffix(source string) string {
	file, err := syntax.NewParser(syntax.RecoverErrors(12)).Parse(strings.NewReader(source), "")
	if err != nil {
		return redactedValue
	}
	for node := range syntax.Preorder(file) {
		switch node.(type) {
		case *syntax.Word, *syntax.Assign, *syntax.CmdSubst, *syntax.ProcSubst:
			if !node.Pos().IsValid() || !node.End().IsValid() {
				return redactedValue
			}
		}
	}
	return maskShellNode(source, file, 0, len(source), true)
}

func maskShellNode(script string, root syntax.Node, from, to int, review bool) string {
	var out strings.Builder
	copied := from
	values := make(map[*syntax.Word]bool)
	syntax.Walk(root, func(node syntax.Node) bool {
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
		if start < copied || end > to || end <= start {
			return true
		}
		if !flagValue {
			key, _, ok := strings.Cut(script[start:end], "=")
			if !ok || !sensitiveShellKey(key, review) {
				return true
			}
			start += len(key) + 1
		}
		out.WriteString(script[copied:start])
		out.WriteString(redactedValue)
		if review {
			writeSubstitutions(&out, script, node)
		}
		copied = end
		return false
	})
	if copied == from {
		return script[from:to]
	}
	out.WriteString(script[copied:to])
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
		name, dynamic := shellFlagName(word)
		sensitive = isSensitiveFlag(name) || (dynamic && strings.HasPrefix(name, "-") && !strings.Contains(name, "="))
	}
}

var shellKeyQuotes = strings.NewReplacer(`"`, "", "'", "", "\\", "")

func sensitiveShellKey(key string, review bool) bool {
	if review && syntax.ValidName(key) {
		return true
	}
	if strings.HasPrefix(key, "-") {
		return isSensitiveFlag(shellKeyQuotes.Replace(key))
	}
	return redact.IsSensitiveAssignmentName(key)
}

// Keep the command source separate from the masked value so later redaction cannot consume it.
func writeSubstitutions(out *strings.Builder, script string, value syntax.Node) {
	syntax.Walk(value, func(node syntax.Node) bool {
		switch node.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			out.WriteByte(' ')
			start, end := int(node.Pos().Offset()), int(node.End().Offset())
			out.WriteString(maskShellNode(script, node, start, end, true))
			return false
		}
		return true
	})
}

// Join literal pieces without evaluating expansions.
func shellFlagName(word *syntax.Word) (string, bool) {
	var name strings.Builder
	dynamic := false
	syntax.Walk(word, func(node syntax.Node) bool {
		switch part := node.(type) {
		case nil, *syntax.Word, *syntax.DblQuoted:
			return true
		case *syntax.Lit:
			name.WriteString(strings.ReplaceAll(part.Value, `\`, ""))
		case *syntax.SglQuoted:
			name.WriteString(part.Value)
		default:
			dynamic = true
		}
		return false
	})
	return name.String(), dynamic
}
