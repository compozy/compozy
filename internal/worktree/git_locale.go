package worktree

import (
	"cmp"
	"context"
	"runtime"
	"strings"
)

// GitLocale selects the locale of one read, so that its answer does not depend on the locale of the
// daemon. Commits, hooks and commands of the user keep the locale of the operator.
type GitLocale string

const (
	// GitLocaleMessages keeps the messages of Git in English for a caller that reads them. Git then
	// compares characters as bytes.
	GitLocaleMessages GitLocale = "messages"
	// GitLocaleText compares characters as UTF-8. launchd starts the daemon without a locale, and
	// Git then does not match "Ação" with "ação".
	GitLocaleText GitLocale = "text"
)

// GitLocaleStreamRunner streams the output of one read under a selected locale.
type GitLocaleStreamRunner interface {
	RunStreamingWithLocale(context.Context, string, GitLocale, GitOutputHandler, ...string) ([]byte, []byte, error)
}

var _ GitLocaleStreamRunner = (*RealGitRunner)(nil)

// RunStreamingWithLocale is RunStreaming under locale.
func (r *RealGitRunner) RunStreamingWithLocale(
	ctx context.Context,
	dir string,
	locale GitLocale,
	onOutput GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	return r.runCommand(ctx, dir, "", "", onOutput, 0, &moveGitOptions{locale: locale}, args...)
}

// StreamGitWithLocale streams one read under locale. A runner without that capability keeps its own locale.
func StreamGitWithLocale(
	ctx context.Context,
	runner StreamingGitRunner,
	dir string,
	locale GitLocale,
	onOutput GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	if localized, ok := runner.(GitLocaleStreamRunner); ok {
		return localized.RunStreamingWithLocale(ctx, dir, locale, onOutput, args...)
	}
	return runner.RunStreaming(ctx, dir, onOutput, args...)
}

// environment returns the entries that env needs for the locale. The last entry of a name wins.
func (l GitLocale) environment(env []string) []string {
	switch l {
	case GitLocaleMessages:
		return []string{"LC_ALL=C"}
	case GitLocaleText:
		// A name that the system does not know becomes the C locale, so replace only a locale without characters.
		switch characterLocale(env) {
		case "", "C", "POSIX":
			if runtime.GOOS == "darwin" {
				return []string{"LC_ALL=en_US.UTF-8"}
			}
			return []string{"LC_ALL=C.UTF-8"}
		}
	}
	return nil
}

// characterLocale returns the locale of characters in the precedence that the C library applies.
func characterLocale(env []string) string {
	values := make(map[string]string, 3)
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		switch name {
		case "LC_ALL", "LC_CTYPE", "LANG":
			values[name] = value
		}
	}
	return cmp.Or(values["LC_ALL"], values["LC_CTYPE"], values["LANG"])
}
