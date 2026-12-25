// Package sshsetup owns the controller's SSH onboarding and upgrade workflow.
package sshsetup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

const (
	StepAdmit   = "admit"
	StepVerify  = "verify"
	StepConnect = "connect"
	StepInstall = "install"
	StepService = "service"
	StepLink    = "link"
	StepForward = "forward"
	StepDone    = "done"

	Running             = "running"
	NeedsInput          = "needs_input"
	NeedsOperatorSecret = "needs_operator_secret"
	Failed              = "failed"
	Canceled            = "cancelled" //nolint:misspell // Public setup state.

	TrustHost = "trust_host"
	Secret    = "secret"

	KindAdd    = "add"
	KindUpdate = "update"

	CodeAuthFailed     = "ssh_auth_failed"
	CodeHostKeyChanged = "ssh_host_key_changed"
)

type Request struct {
	Host, User, Name, TrustFingerprint string
	Port                               int
}

type Answer struct {
	Kind   string
	Accept bool
	Value  string
}

type Prompt struct {
	Kind        string
	Fingerprint string
	Host        string
}

type Status struct {
	ID         string
	Step       string
	State      string
	Prompt     *Prompt
	Error      *Failure
	ComputerID remoteproto.ComputerID
	Answered   bool
}

type Failure struct {
	HTTPStatus int
	Code       string
	Message    string
	Step       string
	Details    map[string]string
}

func (f *Failure) Error() string { return f.Message }

var (
	ErrNotFound   = failure(http.StatusNotFound, "computer_setup_not_found", "Computer setup not found.")
	ErrInProgress = failure(http.StatusConflict, "computer_setup_in_progress",
		"This computer already has a setup in progress.")
	ErrLinked = failure(
		http.StatusConflict,
		"computer_setup_linked",
		"This computer is already linked. Remove it instead.",
	)
	ErrSecretOperatorOnly = failure(http.StatusForbidden, "secret_answer_operator_only",
		"An operator must answer this SSH prompt.")
	ErrNoPrompt = failure(
		http.StatusConflict,
		"computer_setup_no_prompt",
		"This setup is not waiting for that answer.",
	)
	ErrUpdateManual = failure(http.StatusConflict, "computer_update_manual", "Run compozy update on this computer.")

	errProvenance = failure(http.StatusBadGateway, "ssh_install_provenance_failed",
		"Couldn't verify this Compozy release. Nothing was installed.")
	errChecksum = failure(http.StatusBadGateway, "ssh_install_checksum_mismatch",
		"Download didn't match the published checksum.")
	errInstallBusy = failure(http.StatusConflict, "ssh_install_busy",
		"Another install is running on this computer. Try again in a few minutes.")
	errPlatform = failure(http.StatusUnprocessableEntity, "ssh_platform_unsupported",
		"This computer's system isn't supported over SSH. Link it with compozy remote link instead.")
	errInterrupted = failure(http.StatusServiceUnavailable, "computer_setup_interrupted",
		"SSH setup was interrupted. Retry to resume.")
	errDeclined = failure(http.StatusConflict, "ssh_host_key_declined", "The host key was declined.")
)

func failure(status int, code, message string) *Failure {
	return &Failure{HTTPStatus: status, Code: code, Message: message}
}

const (
	detailStep     = "step"
	detailCause    = "cause"
	detailExitCode = "exit_code"
	detailLastLine = "last_line"
)

var ansiCSI = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")

func interruptedSSH(result commandResult, err error) *Failure {
	lastLine := lastOutputLine(result.stderr)
	details := make(map[string]string)
	// A context kill makes OpenSSH exit 255 on some hosts. That status comes from the kill, not the remote command.
	stopped := errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
	if result.code > 0 && !stopped {
		details[detailExitCode] = strconv.Itoa(result.code)
	}
	if lastLine != "" {
		details[detailLastLine] = lastLine
	}
	cause := sshFailureCause(result.code, lastLine, err)
	if cause != "" {
		details[detailCause] = cause
	}
	return interruptedFailure(cause, details)
}

func interruptedCause(cause string) *Failure {
	cause = sanitizeOutputLine(cause)
	if cause == "" {
		return errInterrupted
	}
	return interruptedFailure(cause, map[string]string{detailCause: cause})
}

func interruptedOutput(cause string, result commandResult) *Failure {
	lastLine := cmp.Or(lastOutputLine(result.stderr), lastOutputLine(result.stdout))
	details := map[string]string{detailCause: cause}
	if lastLine != "" {
		details[detailLastLine] = lastLine
		cause = cause + ": " + lastLine
		details[detailCause] = cause
	}
	return interruptedFailure(cause, details)
}

func interruptedFailure(cause string, details map[string]string) *Failure {
	out := failure(http.StatusServiceUnavailable, errInterrupted.Code, errInterrupted.Message)
	if trimmed := strings.TrimRight(cause, "."); trimmed != "" {
		out.Message = fmt.Sprintf("SSH setup was interrupted: %s. Retry to resume.", trimmed)
	}
	if len(details) != 0 {
		out.Details = details
	}
	return out
}

func withSetupStep(step string, fault *Failure) *Failure {
	if fault == nil {
		fault = errInterrupted
	}
	out := *fault
	out.Step = cmp.Or(out.Step, step)
	if len(fault.Details) != 0 {
		out.Details = maps.Clone(fault.Details)
	}
	if out.Step != "" {
		if out.Details == nil {
			out.Details = make(map[string]string, 1)
		}
		out.Details[detailStep] = out.Step
	}
	if out.Code == errInterrupted.Code && out.Step != "" {
		if cause := strings.TrimRight(out.Details[detailCause], "."); cause != "" {
			out.Message = fmt.Sprintf("SSH setup failed during %s: %s. Retry to resume.", out.Step, cause)
		} else {
			out.Message = fmt.Sprintf("SSH setup was interrupted during %s. Retry to resume.", out.Step)
		}
	}
	return &out
}

func sshFailureCause(code int, lastLine string, err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "SSH command timed out"
	case code > 0 && lastLine != "":
		return fmt.Sprintf("SSH command exited with status %d: %s", code, lastLine)
	case lastLine != "":
		return lastLine
	case code > 0:
		return fmt.Sprintf("SSH command exited with status %d", code)
	case err != nil && !errors.Is(err, context.Canceled):
		return sanitizeOutputLine(err.Error())
	default:
		return ""
	}
}

func lastOutputLine(raw []byte) string {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		if clean := sanitizeOutputLine(line); clean != "" {
			lines = append(lines, clean)
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if isCaretLine(lines[i]) {
			if i >= 2 {
				i-- // Skip the underlined source line above the caret marker.
			}
			continue
		}
		return lines[i]
	}
	return ""
}

func sanitizeOutputLine(line string) string {
	line = ansiCSI.ReplaceAllString(line, "")
	var b strings.Builder
	b.Grow(len(line))
	for _, r := range line {
		switch {
		case r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
			continue
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.TrimSpace(b.String())
	const maxRunes = 240
	if utf8.RuneCountInString(clean) > maxRunes {
		runes := []rune(clean)
		return strings.TrimSpace(string(runes[:maxRunes-3])) + "..."
	}
	return clean
}

func isCaretLine(line string) bool {
	hasCaret := false
	for _, r := range line {
		switch r {
		case '^', '~':
			hasCaret = true
		case ' ', '\t':
		default:
			return false
		}
	}
	return hasCaret
}

type Accounts interface {
	IdentityLifetime() (context.Context, account.Installation)
	UseDevice(context.Context, func(context.Context, cloudclient.Credentials) error) error
	GetHostSecret(string) (string, bool, error)
	PutHostSecret(string, string) error
	DeleteHostSecret(string) error
}

type Cloud interface {
	ReserveComputer(context.Context, cloudclient.Credentials, string) (cloudclient.ComputerReservation, error)
	ReleaseComputerReservation(context.Context, cloudclient.Credentials, string) error
	NewComputerLinkToken(context.Context, cloudclient.Credentials, string) (cloudclient.ComputerLinkToken, error)
	Computers(context.Context, cloudclient.Credentials) ([]remoteproto.AccountComputer, error)
}

type Registry interface {
	HasSSHRoute(ctx context.Context, owner, address string) (bool, error)
	SSHUpdateTarget(ctx context.Context, owner string, id remoteproto.ComputerID) (store.ComputerRoute, error)
	RegisterSSHComputer(
		ctx context.Context,
		owner, name string,
		id remoteproto.ComputerID,
		route store.ComputerRoute,
	) error
	WaitForSSHComputer(ctx context.Context, owner string, id remoteproto.ComputerID) error
	PublishSSHSetup(owner string, generation int64, status Status)
}

const (
	connectBudget = 10 * time.Second
	commandBudget = time.Minute
	installBudget = 600 * time.Second
	MaxStatusWait = 30 * time.Second
)
