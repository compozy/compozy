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
// line built by windowsBatchLaunchCommand. It combines two parsing layers:
//
//   - CRT/CommandLineToArgvW escaping, ported from the Go 1.27 standard library
//     syscall.EscapeArg/appendEscapeArg (syscall.EscapeArg is Windows-only,
//     while the table tests must run on every host): backslashes immediately
//     before a quote are doubled and embedded quotes are escaped.
//   - cmd.exe quoting: a token is wrapped in double quotes when it contains
//     whitespace or a cmd metacharacter (& | < > ^ ( )), so characters such
//     as the '&' in a URL query are not read as command separators after the
//     outer /c wrapper quotes are stripped. The CRT layer removes the quotes
//     when the child process reads its argv.
//
// Backslashes immediately before a quote (or before the closing quote) are
// doubled so the CRT parser preserves the trailing backslashes and treats the
// quote as intended.
func quoteWindowsCommandToken(s string) string {
	if s == "" {
		return `""`
	}

	needsBackslash := false
	needsQuoting := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\\':
			needsBackslash = true
		case ' ', '\t', '&', '|', '<', '>', '^', '(', ')':
			needsQuoting = true
		}
	}
	if !needsBackslash && !needsQuoting {
		return s
	}
	if !needsBackslash {
		// No backslashes or embedded quotes: wrapping is sufficient for both
		// whitespace and cmd metacharacters.
		return `"` + s + `"`
	}

	var b strings.Builder
	b.Grow(len(s) + 2)
	if needsQuoting {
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

	if needsQuoting {
		for ; slashes > 0; slashes-- {
			b.WriteByte('\\')
		}
		b.WriteByte('"')
	}
	return b.String()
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
