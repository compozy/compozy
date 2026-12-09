package subprocess

import (
	"strings"
)

// windowsBaseName returns the final path element using Windows separator
// semantics (both "\" and "/"), so the shaping logic is testable on non-Windows
// hosts with literal Windows paths.
func windowsBaseName(path string) string {
	if i := strings.LastIndexAny(path, `\/`); i >= 0 {
		return path[i+1:]
	}
	return path
}

// isWindowsBatchFile reports whether path names a Windows batch file
// (.cmd or .bat). The extension match is case-insensitive because PATHEXT
// entries and the resolved executable may preserve uppercase extensions such
// as "npx.CMD".
func isWindowsBatchFile(path string) bool {
	base := windowsBaseName(path)
	dot := strings.LastIndexByte(base, '.')
	if dot < 0 {
		return false
	}
	switch strings.ToLower(base[dot:]) {
	case ".cmd", ".bat":
		return true
	default:
		return false
	}
}

// quoteWindowsCommandToken encodes one argument for the cmd.exe /c command
// line built by windowsBatchLaunchCommand. The argument crosses two parsers
// with different quote rules:
//
//   - The final child (for example node) decodes the line with the CRT
//     CommandLineToArgvW rules, ported from the Go 1.27 standard library
//     syscall.EscapeArg/appendEscapeArg: backslashes immediately before a quote
//     are doubled and embedded quotes are escaped as \".
//   - cmd.exe treats every raw '"' as a quote toggle and does not treat the
//     backslash in \" as an escape, so the CRT-escaped quote still flips cmd's
//     quote state. When an argument contains a literal quote, that parity shift
//     can leave a later cmd metacharacter (& | < > ^ ( )) outside cmd quotes,
//     where it becomes a command separator.
//
// Arguments without a literal quote only need one outer quote pair, which also
// protects whitespace and metacharacters. Arguments containing a literal quote
// start from the CRT encoding and wrap each metacharacter run that is still
// outside cmd quotes in its own pair of grouping quotes. Those grouping quotes
// are removed by the CRT decoder, so the child receives the original value,
// while cmd treats the enclosed metacharacters as literal. A grouping quote
// inserted after a run of backslashes is preceded by an extra copy of that run
// so the CRT layer still reads it as a delimiter rather than an escaped quote.
//
// cmd's batch variable expansion (%VAR%) is a separate mechanism that quoting
// does not suppress and is intentionally left to cmd.
//
// One residual grammar limit applies to arbitrary multi-argument vectors: cmd
// keeps a single quote state for the whole line, while CRT represents each
// literal quote with one raw '"' in \" . An argument with an odd number of
// literal quotes therefore leaves cmd in the quoted state, and a later
// argument that itself contains a metacharacter can expose it. No per-argument
// encoding can make such an odd-quote token parity-even for cmd without adding
// a raw quote that CRT treats as an unmatched delimiter across the following
// separator; the same double-parser hazard is why Node disallows directly
// spawning .bat/.cmd files (CVE-2024-27980). Compozy's own arguments (flags,
// package specs, paths and URL queries) contain no literal quote characters,
// and the multi-argument Windows regression locks those shapes.
func quoteWindowsCommandToken(s string) string {
	if s == "" {
		return `""`
	}
	if strings.IndexByte(s, '"') < 0 {
		if !windowsTokenNeedsOuterQuote(s) {
			return s
		}
		return windowsCRTEscape(s, true)
	}
	return windowsParityGroup(windowsCRTEscape(s, false))
}

// windowsTokenNeedsOuterQuote reports whether a quote-free token contains a
// character that must be protected as a single cmd argument: whitespace or a
// cmd metacharacter. Backslashes alone do not require quoting because they are
// literal unless they immediately precede a quote.
func windowsTokenNeedsOuterQuote(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '&', '|', '<', '>', '^', '(', ')':
			return true
		}
	}
	return false
}

// isWindowsCmdMetachar reports whether ch is a cmd.exe operator that must stay
// inside quotes when it appears in an argument.
func isWindowsCmdMetachar(ch byte) bool {
	switch ch {
	case '&', '|', '<', '>', '^', '(', ')':
		return true
	default:
		return false
	}
}

// windowsCRTEscape encodes s with the Go syscall EscapeArg rules. When
// forceOuterQuote is true the result is always wrapped in double quotes and a
// trailing run of backslashes is doubled before the closing quote; otherwise
// the outer pair is added only when s contains a space or tab, matching the
// standard library.
func windowsCRTEscape(s string, forceOuterQuote bool) string {
	needsBackslash := false
	hasSpace := forceOuterQuote
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\\':
			needsBackslash = true
		case ' ', '\t':
			hasSpace = true
		}
	}

	if !needsBackslash && !hasSpace {
		return s
	}
	if !needsBackslash {
		// hasSpace is true, so wrap the token without further escaping.
		return `"` + s + `"`
	}

	var b strings.Builder
	b.Grow(len(s) + 2)
	if hasSpace {
		b.WriteByte('"')
	}

	slashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		default:
			slashes = 0
		case '\\':
			slashes++
		case '"':
			for ; slashes > 0; slashes-- {
				b.WriteByte('\\')
			}
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}

	if hasSpace {
		for ; slashes > 0; slashes-- {
			b.WriteByte('\\')
		}
		b.WriteByte('"')
	}
	return b.String()
}

// windowsParityGroup inserts CRT-neutral grouping quote pairs around every
// cmd metacharacter run that is outside cmd's quote state in the already
// CRT-encoded token.
func windowsParityGroup(crt string) string {
	out := make([]byte, 0, len(crt)+8)
	cmdQuoted := false

	for i := 0; i < len(crt); {
		ch := crt[i]
		if ch == '"' {
			cmdQuoted = !cmdQuoted
			out = append(out, ch)
			i++
			continue
		}

		if isWindowsCmdMetachar(ch) && !cmdQuoted {
			start := i
			for i < len(crt) && isWindowsCmdMetachar(crt[i]) {
				i++
			}

			// Double a trailing backslash run already written so the opening
			// grouping quote remains a CRT delimiter.
			trailingSlashes := 0
			for trailingSlashes < len(out) && out[len(out)-1-trailingSlashes] == '\\' {
				trailingSlashes++
			}
			for j := 0; j < trailingSlashes; j++ {
				out = append(out, '\\')
			}

			out = append(out, '"')
			out = append(out, crt[start:i]...)
			out = append(out, '"')
			continue
		}

		out = append(out, ch)
		i++
	}
	return string(out)
}

// windowsSystemCmdExe returns the absolute path to cmd.exe under the given
// Windows system root. The path is built with literal Windows separators so
// the result is deterministic in cross-platform unit tests.
func windowsSystemCmdExe(systemRoot string) string {
	if systemRoot == "" {
		systemRoot = `C:\Windows`
	}
	return strings.TrimRight(systemRoot, `\/`) + `\System32\cmd.exe`
}

// windowsBatchLaunchCommand builds the exact raw Windows command line that
// starts a .cmd/.bat file through cmd.exe.
//
// A batch file is owned by cmd.exe. Starting the .CMD path directly makes
// CreateProcess hand the command line to an implicit cmd.exe. When that line
// contains more than one quoted pair (for example the space in
// "C:\Program Files\nodejs\npx.CMD" and the space in the warm-up argument
// "exit 0"), cmd.exe's /c quote handling falls back to its legacy rule: it
// strips the first quote of the whole tail and the final quote, which removes
// the opening quote around the batch path and truncates the path at its
// first space ("'C:\...\Program' is not recognized as an internal or external
// command").
//
// The command line below wraps the entire /c tail in one additional pair of
// quotes and passes /d /s. With /s, cmd applies the legacy first/last-quote
// stripping to that outer pair only, leaving the inner command with every
// token correctly quoted. The returned commandLine is assigned to
// syscall.SysProcAttr.CmdLine; cmdExe is used as exec.Cmd.Path (and thus as
// CreateProcess's lpApplicationName).
func windowsBatchLaunchCommand(batchPath string, args []string, systemRoot string) (cmdExe string, commandLine string) {
	cmdExe = windowsSystemCmdExe(systemRoot)

	var inner strings.Builder
	inner.WriteString(quoteWindowsCommandToken(batchPath))
	for _, arg := range args {
		inner.WriteByte(' ')
		inner.WriteString(quoteWindowsCommandToken(arg))
	}

	// The outer quotes are the pair cmd.exe strips under /d /s /c.
	commandLine = cmdExe + ` /d /s /c "` + inner.String() + `"`
	return cmdExe, commandLine
}
