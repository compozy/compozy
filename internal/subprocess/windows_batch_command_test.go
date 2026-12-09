package subprocess

import (
	"strings"
	"testing"
)

func TestIsWindowsBatchFile(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		path string
		want bool
	}{
		{"Should recognize uppercase CMD under Program Files", `C:\Program Files\nodejs\npx.CMD`, true},
		{"Should recognize lowercase cmd", `C:\Program Files\nodejs\npx.cmd`, true},
		{"Should recognize uppercase BAT", `D:\tools\setup.BAT`, true},
		{"Should not treat cmd.exe as a batch", `C:\Windows\System32\cmd.exe`, false},
		{"Should reject extensionless executable", `C:\Program Files\nodejs\npx`, false},
		{"Should match extension when a directory contains a dot", `C:\dir.with.dot\script.CMD`, true},
		{"Should reject dotted directory with extensionless file", `C:\foo.bar\baz`, false},
		{"Should reject unix path", `/usr/local/bin/npx`, false},
		{"Should accept forward slashes", `C:/Program Files/nodejs/npx.cmd`, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := isWindowsBatchFile(tc.path); got != tc.want {
				t.Fatalf("isWindowsBatchFile(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestQuoteWindowsCommandToken(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		token string
		want  string
	}{
		{"Should quote empty token", "", `""`},
		{"Should leave plain flag unquoted", "-y", `-y`},
		{
			"Should leave package assignment unquoted",
			"--package=@agentclientprotocol/claude-agent-acp@latest",
			`--package=@agentclientprotocol/claude-agent-acp@latest`,
		},
		{"Should quote space containing value", "exit 0", `"exit 0"`},
		{
			"Should quote space containing batch path",
			`C:\Program Files\nodejs\npx.CMD`,
			`"C:\Program Files\nodejs\npx.CMD"`,
		},
		{"Should escape an embedded quote without adding outer quotes", `a"b`, `a\"b`},
		{
			"Should double a trailing backslash before the closing quote",
			`C:\Program Files\`,
			`"C:\Program Files\\"`,
		},
		{
			"Should encode a backslash immediately before a literal quote",
			`a\"b`,
			`a\\\"b`,
		},
		{
			"Should quote a token containing a cmd ampersand",
			`--url=https://host/?a=1&b=2`,
			`"--url=https://host/?a=1&b=2"`,
		},
		{"Should quote tokens containing cmd pipe and redirect", `a|b>c`, `"a|b>c"`},
		{
			"Should keep an ampersand inside an embedded-quote JSON argument literal",
			`{"url":"https://host/?a=1&b=2"}`,
			"{\\\"url\\\":\\\"https://host/?a=1&b=2\\\"}",
		},
		{
			"Should protect an ampersand after an embedded quote",
			`a"b&c`,
			"a\\\"b&c",
		},
		{
			"Should group a metacharacter when spaces and embedded quotes shift cmd parity",
			`{"a b":"x&y","c":1}`,
			"\"{\\\"a b\\\":\\\"x\"&\"y\\\",\\\"c\\\":1}\"",
		},
		{
			"Should preserve a backslash before a quote alongside a metacharacter",
			`a\"&b`,
			"a\\\\\\\"&b",
		},
		{
			"Should keep multiple metacharacters in one clean quoted token when there is no embedded quote",
			`a|b&c<d>`,
			`"a|b&c<d>"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := quoteWindowsCommandToken(tc.token); got != tc.want {
				t.Fatalf("quoteWindowsCommandToken(%q) = %q, want %q", tc.token, got, tc.want)
			}
		})
	}
}

// TestWindowsBatchLaunchCommandNPXShape locks the exact raw command line used
// for the compozy#2176 warm-up invocation: an uppercase npx.CMD resolved under
// "C:\Program Files" with the single space-containing argument "exit 0".
//
// The expected line has the cmd /c tail wrapped in one extra pair of quotes;
// cmd.exe's /s quote stripping removes only that outer pair, leaving the
// batch path and "exit 0" correctly quoted.
func TestWindowsBatchLaunchCommandNPXShape(t *testing.T) {
	t.Parallel()

	t.Run("Should build the exact npx warm-up line with one outer quote pair", func(t *testing.T) {
		t.Parallel()

		batchPath := `C:\Program Files\nodejs\npx.CMD`
		args := []string{
			"-y",
			"--package=@agentclientprotocol/claude-agent-acp@latest",
			"--call",
			"exit 0",
		}

		cmdExe, commandLine := windowsBatchLaunchCommand(batchPath, args, `C:\Windows`)

		if wantCmdExe := `C:\Windows\System32\cmd.exe`; cmdExe != wantCmdExe {
			t.Fatalf("cmdExe = %q, want %q", cmdExe, wantCmdExe)
		}

		wantLine := `C:\Windows\System32\cmd.exe /d /s /c "` +
			`"C:\Program Files\nodejs\npx.CMD" -y ` +
			`--package=@agentclientprotocol/claude-agent-acp@latest --call "exit 0""`
		if commandLine != wantLine {
			t.Fatalf("commandLine mismatch:\n got: %s\nwant: %s", commandLine, wantLine)
		}

		// Structural invariants that the Windows fixture test exercises end to end.
		if !strings.HasSuffix(commandLine, `"exit 0""`) {
			t.Fatalf("command line must end with the quoted space argument plus the outer quote: %s", commandLine)
		}
		if !strings.Contains(commandLine, `/d /s /c ""`) {
			t.Fatalf("command line must open the doubled outer/inner quote after /c: %s", commandLine)
		}
	})
}

func TestWindowsBatchLaunchCommandSystemRoot(t *testing.T) {
	t.Parallel()

	t.Run("Should default SystemRoot and trim a trailing separator", func(t *testing.T) {
		t.Parallel()

		if got := windowsSystemCmdExe(""); got != `C:\Windows\System32\cmd.exe` {
			t.Fatalf("empty SystemRoot cmdExe = %q", got)
		}
		if got := windowsSystemCmdExe(`C:\Windows\`); got != `C:\Windows\System32\cmd.exe` {
			t.Fatalf("trailing-separator SystemRoot cmdExe = %q", got)
		}
	})
}

func TestValidateWindowsBatchArgs(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
		want error
	}{
		{
			"Should reject a later cmd metacharacter after an odd quote count",
			[]string{`a"b`, `plain`, `caret^`},
			ErrUnsafeWindowsBatchArgs,
		},
		{"Should allow a later cmd metacharacter after an even quote count", []string{`"alpha"`, `caret^`}, nil},
		{
			"Should allow a later cmd metacharacter after quote parity returns to even",
			[]string{`a"b`, `c"d`, `caret^`},
			nil,
		},
		{"Should allow a quote and metacharacter in the same argument", []string{`a"b^c`, `plain`}, nil},
		{"Should allow an odd quote count before ordinary arguments", []string{`a"b`, `plain`, `two words`}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := validateWindowsBatchArgs(tc.args); err != tc.want {
				t.Fatalf("validateWindowsBatchArgs(%q) = %v, want %v", tc.args, err, tc.want)
			}
		})
	}
}
