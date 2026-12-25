package extensionpkg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/procutil"
)

const (
	buildCommandShutdownGrace    = 500 * time.Millisecond
	buildCommandProcessGroupWait = time.Second
	// buildCommandOutputLimit bounds the standard output that one command can hand to its caller.
	buildCommandOutputLimit = 8 << 20
	// buildCommandErrorTail bounds the output of each stream in an error message.
	buildCommandErrorTail = 64 << 10
)

// buildCommandOutput holds the start of the standard output. Truncated reports that more followed.
type buildCommandOutput struct {
	Stdout    []byte
	Truncated bool
}

func (o *buildCommandOutput) Write(p []byte) (int, error) {
	kept := p[:min(len(p), buildCommandOutputLimit-len(o.Stdout))]
	o.Stdout = append(o.Stdout, kept...)
	o.Truncated = o.Truncated || len(kept) < len(p)
	return len(p), nil
}

type buildCommandRunner interface {
	LookPath(file string) (string, error)
	Run(ctx context.Context, dir string, argv []string) (buildCommandOutput, error)
}

// osBuildCommandRunner runs commands without the credentials in the environment of this process.
// Only inheritEnv passes the complete environment.
type osBuildCommandRunner struct {
	inheritEnv bool
}

func (osBuildCommandRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (r osBuildCommandRunner) Run(
	ctx context.Context,
	dir string,
	argv []string,
) (buildCommandOutput, error) {
	if ctx == nil {
		return buildCommandOutput{}, errors.New("extension: command context is required")
	}
	if len(argv) == 0 || argv[0] == "" {
		return buildCommandOutput{}, fmt.Errorf("extension: command is required")
	}
	// #nosec G204 -- commands are selected from detected toolchains or explicit operator input.
	command := exec.CommandContext(context.WithoutCancel(ctx), argv[0], argv[1:]...)
	command.Dir = dir
	command.Env = r.environment(command)
	var output buildCommandOutput
	stdoutTail := diagnostics.NewTailBuffer(buildCommandErrorTail)
	stderrTail := diagnostics.NewTailBuffer(buildCommandErrorTail)
	command.Stdout = io.MultiWriter(&output, stdoutTail)
	command.Stderr = stderrTail
	configureBuildCommand(command)
	if err := command.Start(); err != nil {
		return buildCommandOutput{}, fmt.Errorf("extension: start build command: %w", err)
	}
	if err := procutil.RegisterCommandProcessGroup(command); err != nil {
		return buildCommandOutput{}, errors.Join(
			fmt.Errorf("extension: register build command process group: %w", err),
			cleanupStartedBuildCommand(command),
		)
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- command.Wait()
	}()

	select {
	case waitErr := <-waitCh:
		groupErr := forceBuildCommandExit(command, buildCommandProcessGroupWait)
		if waitErr != nil {
			return output, errors.Join(
				fmt.Errorf(
					"%w (stdout: %s; stderr: %s)",
					waitErr,
					diagnostics.RedactAndBound(stdoutTail.String(), buildCommandErrorTail),
					diagnostics.RedactAndBound(stderrTail.String(), buildCommandErrorTail),
				),
				groupErr,
			)
		}
		if groupErr != nil {
			return output, fmt.Errorf("extension: clean build command process group: %w", groupErr)
		}
		return output, nil
	case <-ctx.Done():
		shutdownErr := stopBuildCommand(command, waitCh)
		return output, errors.Join(ctx.Err(), shutdownErr)
	}
}

// environment starts from command.Environ, which also sets PWD to the directory of the command.
func (r osBuildCommandRunner) environment(command *exec.Cmd) []string {
	if r.inheritEnv {
		return procutil.WithoutInternalHandoffEnv(command.Environ())
	}
	return procutil.FilteredDaemonEnv(command.Environ())
}

func cleanupStartedBuildCommand(command *exec.Cmd) error {
	waitCh := make(chan error, 1)
	go func() {
		waitCh <- command.Wait()
	}()
	return stopBuildCommand(command, waitCh)
}

func stopBuildCommand(command *exec.Cmd, waitCh <-chan error) error {
	terminateErr := terminateBuildCommand(command)
	timer := time.NewTimer(buildCommandShutdownGrace)
	defer timer.Stop()

	select {
	case waitErr := <-waitCh:
		return errors.Join(
			terminateErr,
			waitErr,
			forceBuildCommandExit(command, buildCommandProcessGroupWait),
		)
	case <-timer.C:
		killErr := killBuildCommand(command)
		waitErr := <-waitCh
		return errors.Join(
			terminateErr,
			killErr,
			waitErr,
			forceBuildCommandExit(command, buildCommandProcessGroupWait),
		)
	}
}
