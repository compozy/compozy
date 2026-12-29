package sessioncheckpoint

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/projectfiles"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/worktree"
	"golang.org/x/sys/execabs"
)

// gitOutputDrainLimit bounds the wait for output after Git exits.
const gitOutputDrainLimit = 5 * time.Second

var errNotRepository = errors.New("no Git repository found")

type gitRepo struct {
	dir, gitDir, workTree, index, excludes string
	nice                                   int
}

func (g gitRepo) run(ctx context.Context, args ...string) ([]byte, error) {
	return g.input(ctx, nil, args...)
}

func (g gitRepo) input(ctx context.Context, in io.Reader, args ...string) ([]byte, error) {
	var out bytes.Buffer
	if err := g.stream(ctx, in, &out, args...); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (g gitRepo) stream(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	prefix := []string{
		"--no-pager",
		"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false",
		"-c", "status.showUntrackedFiles=all", "-c", "gc.auto=0", "-c", "gc.autoDetach=false",
		"-c", "pack.threads=2", "-c", "index.threads=2", "-c", "protocol.allow=never",
	}
	if args[0] != "check-ignore" {
		prefix = append(prefix, "--literal-pathspecs")
	}
	if g.excludes != "" {
		prefix = append(prefix, "-c", "core.excludesFile="+g.excludes)
	}
	// Cancellation goes through StopCommandProcessGroup: an immediate kill would leave ref and index lock files.
	// #nosec G204 -- The package selects Git subcommands. Paths use separate arguments or stdin. No shell runs.
	cmd := execabs.CommandContext(context.WithoutCancel(ctx), "git", append(prefix, args...)...)
	if g.nice > 0 && (args[0] == "pack-objects" || args[0] == "index-pack") {
		lowerSeedDiskPriority(cmd)
	}
	cmd.WaitDelay = gitOutputDrainLimit
	cmd.Dir, cmd.Stdin, cmd.Stdout = g.dir, in, out
	cmd.Env = g.commandEnv(args)
	var diagnostic bytes.Buffer
	if slices.Equal(args, []string{"rev-parse", "--show-toplevel"}) {
		cmd.Env = append(cmd.Env, "LC_ALL=C")
		cmd.Stderr = &diagnostic
	}
	procutil.ConfigureCommandProcessGroup(cmd)
	if err := subprocess.StartWithLaunchNiceness(nil, g.nice, cmd, cmd.Start); err != nil {
		return fmt.Errorf("start checkpoint Git command: %w", err)
	}
	if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
		return errors.Join(err, procutil.KillCommandProcessGroupAndWait(cmd, time.Second), cmd.Wait())
	}
	subprocess.ApplyLaunchNiceness(nil, cmd.Process.Pid, g.nice)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		err = errors.Join(ctx.Err(), procutil.StopCommandProcessGroup(cmd, done, procutil.CommandStopGrace))
	}
	if err = errors.Join(ctx.Err(), err, procutil.ReleaseCommandProcessGroup(cmd)); err != nil {
		if exited(err, 128) && bytes.HasPrefix(diagnostic.Bytes(), []byte("fatal: not a git repository (or any ")) {
			return errors.Join(errNotRepository, err)
		}
		command := args[0]
		if command == "--no-pager" {
			command = "read"
		}
		return fmt.Errorf("checkpoint Git %s failed: %w", command, err)
	}
	return nil
}

func (g gitRepo) commandEnv(args []string) []string {
	env := slices.DeleteFunc(procutil.FilteredDaemonEnv(nil), func(entry string) bool {
		return strings.HasPrefix(strings.ToUpper(entry), "GIT_")
	})
	// Only this read-only lookup can consult user configuration. Commands that
	// read or write repository data still run without global filters or hooks.
	if slices.Equal(args, []string{"config", "--path", "--get", "core.excludesFile"}) {
		if global, ok := os.LookupEnv("GIT_CONFIG_GLOBAL"); ok {
			env = append(env, "GIT_CONFIG_GLOBAL="+global)
		}
	} else {
		env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull)
	}
	env = append(env, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0")
	if g.gitDir != "" {
		env = append(env, "GIT_DIR="+g.gitDir)
	}
	if g.workTree != "" {
		env = append(env, "GIT_WORK_TREE="+g.workTree)
	}
	if g.index != "" {
		env = append(env, "GIT_INDEX_FILE="+g.index)
	}
	return env
}

// Seed imports can continue after the capture deadline. Keep interactive Git commands at normal disk priority.
func lowerSeedDiskPriority(cmd *exec.Cmd) {
	if runtime.GOOS != "darwin" || cmd.Err != nil || !filepath.IsAbs(cmd.Path) {
		return
	}
	policy, err := execabs.LookPath("/usr/sbin/taskpolicy")
	if err != nil {
		return
	}
	cmd.Args = append([]string{policy, "-d", "throttle", cmd.Path}, cmd.Args[1:]...)
	cmd.Path = policy
}

func exited(err error, code int) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	return ok && exit.ExitCode() == code
}

// Reuse the file reader's filter policy with the same isolated environment as the source probe.
func (g gitRepo) RunStreaming(
	ctx context.Context,
	dir string,
	emit worktree.GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	g.dir = dir
	data, err := g.run(ctx, args...)
	if err == nil {
		emit(worktree.GitOutput{Stream: worktree.GitOutputStdout, Chunk: data})
	}
	return data, nil, err
}

func (g gitRepo) status(ctx context.Context, scope string) ([]byte, error) {
	args, err := projectfiles.GitReadArgs(
		ctx,
		g,
		g.dir,
		"status",
		"--porcelain=v1",
		"-z",
		"--untracked-files=all",
		"--ignored=matching",
		"--no-renames",
		"--ignore-submodules=all",
		"--",
		scope,
	)
	if err != nil {
		return nil, err
	}
	return g.run(ctx, args...)
}
