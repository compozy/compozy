package sshsetup

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/service"
)

func (m *Manager) run(job *setupRun, fingerprint string) (err error) {
	defer m.closeConnection(job)
	t, err := targetFromAddress(job.row.TargetAlias, job.row.HostKey)
	if err != nil {
		return err
	}
	if job.row.Kind == KindAdd && job.row.ComputerID == "" {
		if err := m.reserve(job); err != nil {
			return err
		}
	}
	if job.row.Step == StepAdmit {
		if err := m.advance(job, StepVerify); err != nil {
			return err
		}
	}
	manifest, err := m.releases.verify(job.ctx, job.row.ReleaseVersion)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(manifest.dir)) }()
	if job.row.Step == StepVerify {
		if err := m.advance(job, StepConnect); err != nil {
			return err
		}
	}
	if err := m.ensureReservation(job); err != nil {
		return err
	}
	if err := m.ensurePins(); err != nil {
		return err
	}
	if err := m.hostKey(job.ctx, job, t, fingerprint); err != nil {
		return err
	}
	for job.row.Step != StepDone {
		if err := m.ensureReservation(job); err != nil {
			return err
		}
		if err := m.runStep(job, t, manifest); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) runStep(job *setupRun, t target, manifest releaseManifest) error {
	switch job.row.Step {
	case StepConnect:
		if err := m.platform(job, t); err != nil {
			return err
		}
		return m.advance(job, StepInstall)
	case StepInstall:
		current, err := m.servesRelease(job, t)
		if err != nil {
			return err
		}
		if current {
			// The update of a current host only opens the connection again, so the sessions there continue.
			return m.advance(job, StepForward)
		}
		if err := m.install(job, t, manifest); err != nil {
			return err
		}
		return m.advance(job, StepService)
	case StepService:
		if err := m.installService(job, t, manifest); err != nil {
			return err
		}
		if job.row.Kind == KindUpdate {
			return m.advance(job, StepForward)
		}
		return m.advance(job, StepLink)
	case StepLink:
		return m.link(job, t)
	case StepForward:
		if err := m.connectComputer(job, t); err != nil {
			return err
		}
		return m.advance(job, StepDone)
	default:
		return interruptedCause("unknown setup step " + job.row.Step)
	}
}

func (m *Manager) advance(job *setupRun, step string) error {
	previous := job.row.Step
	job.row.Step = step
	job.row.ErrorCode, job.row.ErrorDetail = "", ""
	if err := m.persist(job.ctx, &job.row); err != nil {
		job.row.Step = previous
		return err
	}
	m.logger.InfoContext(job.ctx, "computers.setup_step", "setup_id", job.row.ID, "step", previous, "result", "done")
	m.mu.Lock()
	defer m.mu.Unlock()
	m.publish(job, runningStatus(job.row))
	return nil
}

func (m *Manager) remote(
	job *setupRun, t target, command string, stdin io.Reader, budget time.Duration,
) (commandResult, error) {
	shared, result, err := m.shareConnection(job, t)
	if err != nil {
		return result, err
	}
	args := commandArgs(t, m.pins, command)
	if shared != nil {
		args = slices.Concat(shared.args, args)
	}
	limit := limitCommand(job.ctx, budget)
	defer limit.stop()
	env, stop, err := serveAskpass(limit.ctx, limit.prompts(m.ask(job)))
	if err != nil {
		return commandResult{}, err
	}
	defer stop()
	return m.ssh.run(limit.ctx, args, stdin, env)
}

const findCompozy = "if test -x \"$HOME/.compozy/bin/compozy\"; then printf '%s\\n' \"$HOME/.compozy/bin/compozy\"; " +
	"else command -v compozy || :; fi"

const installedCompozy = "\"$HOME/.compozy/bin/compozy\""

func (m *Manager) platform(job *setupRun, t target) error {
	result, err := m.remote(job, t, "uname -sm", nil, commandBudget)
	if err != nil {
		return sshFailure(t, result, err)
	}
	job.row.Platform, err = parseUname(string(result.stdout))
	return err
}

func (m *Manager) install(job *setupRun, t target, manifest releaseManifest) error {
	if job.row.Kind == KindAdd {
		existing, err := m.compatibleBinary(job, t)
		if err != nil {
			return err
		}
		if existing != "" {
			job.row.BinaryPath = existing
			return nil
		}
	}
	return m.installRelease(job, t, manifest)
}

func (m *Manager) installRelease(job *setupRun, t target, manifest releaseManifest) error {
	command, err := manifest.installCommand(job.row.Platform)
	if err != nil {
		return err
	}
	result, err := m.remote(job, t, command, strings.NewReader(installScript), installBudget)
	if err := installFailure(t, result, err); err != nil {
		return err
	}
	job.row.BinaryPath = ""
	return nil
}

// servesRelease reports whether the service of an updated computer already runs the release.
func (m *Manager) servesRelease(job *setupRun, t target) (bool, error) {
	if job.row.Kind != KindUpdate {
		return false, nil
	}
	binary, err := m.compatibleBinary(job, t)
	if err != nil || binary == "" {
		return false, err
	}
	var status service.Result
	var runtime struct {
		Daemon struct {
			Version string `json:"version"`
		} `json:"daemon"`
	}
	// The first line describes the daemon. The complete status can be larger than the output that ssh.go keeps.
	const daemonStatus = " status -o jsonl | head -n 1"
	if !m.readHost(job, t, shellQuote(binary)+" service status --json", &status) || !status.Running ||
		!m.readHost(job, t, shellQuote(binary)+daemonStatus, &runtime) ||
		strings.TrimPrefix(runtime.Daemon.Version, "v") != strings.TrimPrefix(job.row.ReleaseVersion, "v") {
		return false, nil
	}
	job.row.BinaryPath, job.row.ServiceWarning = binary, status.Warning
	return true, nil
}

// readHost decodes the JSON output of a command. After a failure, the installation repairs the host.
func (m *Manager) readHost(job *setupRun, t target, command string, out any) bool {
	result, err := m.remote(job, t, command, nil, commandBudget)
	return err == nil && json.Unmarshal(result.stdout, out) == nil
}

func (m *Manager) compatibleBinary(job *setupRun, t target) (string, error) {
	result, err := m.remote(job, t, findCompozy, nil, commandBudget)
	if err != nil {
		return "", sshFailure(t, result, err)
	}
	binary := strings.TrimSpace(string(result.stdout))
	if !strings.HasPrefix(binary, "/") || strings.ContainsAny(binary, "\x00\r\n") {
		return "", nil
	}
	result, err = m.remote(job, t, shellQuote(binary)+" version --json", nil, commandBudget)
	if err != nil {
		if result.code == 255 {
			return "", sshFailure(t, result, err)
		}
		return "", nil
	}
	var installed struct {
		Protocol remoteproto.ProtocolRange `json:"remote_protocol"`
	}
	if err := json.Unmarshal(result.stdout, &installed); err != nil {
		return "", nil
	}
	if _, ok := remoteproto.CurrentProtocol.Overlap(installed.Protocol); ok {
		return binary, nil
	}
	return "", nil
}

func (m *Manager) installService(job *setupRun, t target, manifest releaseManifest) error {
	const command = " service install --json --" + service.InstallOwnerFlag
	result, err := m.remote(job, t, binaryCommand(job)+command, nil, commandBudget)
	if err != nil && job.row.BinaryPath != "" && serviceOwnershipFlagUnsupported(result) {
		if err := m.installRelease(job, t, manifest); err != nil {
			return err
		}
		if err := m.persist(job.ctx, &job.row); err != nil {
			return err
		}
		result, err = m.remote(job, t, binaryCommand(job)+command, nil, commandBudget)
	}
	if err != nil {
		switch {
		case result.code == service.ConflictExitCode:
			return failure(http.StatusConflict, "service_daemon_conflict", service.ConflictMessage+".")
		case result.code == service.NotReadyExitCode:
			return serviceNotReady()
		case serviceOwnershipFlagUnsupported(result):
			return failure(http.StatusUnprocessableEntity, "service_upgrade_required",
				"Update CompozyOS on the controller. Cancel this setup and add the computer again.")
		case result.code == 0 || result.code == 255:
			return sshFailure(t, result, err)
		default:
			out := failure(http.StatusUnprocessableEntity, "service_install_failed",
				"The host could not install the user service. Run 'compozy service install' on the host for details.")
			if result.code > 0 {
				out.Details = map[string]string{detailExitCode: strconv.Itoa(result.code)}
			}
			if lastLine := lastOutputLine(result.stderr); lastLine != "" {
				if out.Details == nil {
					out.Details = make(map[string]string, 1)
				}
				out.Details[detailLastLine] = lastLine
				out.Message = fmt.Sprintf(
					"The host could not install the user service (%s). "+
						"Run 'compozy service install' on the host for details.",
					strings.TrimRight(lastLine, "."),
				)
			}
			return out
		}
	}
	var status service.Result
	if err := json.Unmarshal(result.stdout, &status); err != nil {
		return interruptedOutput("service install returned invalid output", result)
	}
	if status.Warning == service.NoManager {
		return failure(http.StatusUnprocessableEntity, service.NoManager,
			"This computer has no supported user service manager.")
	}
	if !status.Running {
		return serviceNotReady()
	}
	job.row.ServiceWarning = status.Warning
	return nil
}

func serviceOwnershipFlagUnsupported(result commandResult) bool {
	return result.code != 255 && strings.Contains(string(result.stderr), "unknown flag: --"+service.InstallOwnerFlag)
}

func serviceNotReady() *Failure {
	return failure(
		http.StatusUnprocessableEntity,
		"service_not_ready",
		"The service daemon did not become ready. "+
			"Check 'compozy service status' and logs/compozy.log in the CompozyOS home on the host.",
	)
}

func binaryCommand(job *setupRun) string {
	if job.row.BinaryPath != "" {
		return shellQuote(job.row.BinaryPath)
	}
	return installedCompozy
}

func describeFailure(err error) *Failure {
	if fault, ok := errors.AsType[*Failure](err); ok {
		return fault
	}
	if fault, ok := errors.AsType[*cloudclient.Failure](err); ok {
		return &Failure{HTTPStatus: fault.Status, Code: fault.Code, Message: fault.Message}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return interruptedCause("operation timed out")
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		if cause := interruptedCause(err.Error()); cause != errInterrupted {
			return cause
		}
	}
	return errInterrupted
}
