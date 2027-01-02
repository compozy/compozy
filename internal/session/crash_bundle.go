package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
)

const (
	crashBundleDirName      = "crash-bundles"
	crashBundleSchema       = "compozy.session_crash_bundle.v2"
	maxCrashEvidenceBytes   = 32 << 10
	crashBundleFileMode     = 0o600
	crashBundleDirMode      = 0o700
	crashBundleNameMaxBytes = 160
	crashBundleUnknownName  = "unknown"
)

type crashBundleDocument struct {
	Schema    string               `json:"schema"`
	SessionID string               `json:"session_id"`
	AgentName string               `json:"agent_name,omitempty"`
	Provider  string               `json:"provider,omitempty"`
	State     State                `json:"state,omitempty"`
	Failure   store.SessionFailure `json:"failure"`
	Process   *crashBundleProcess  `json:"process,omitzero"`
	Error     string               `json:"error,omitempty"`
	Stderr    string               `json:"stderr,omitempty"`
	CreatedAt time.Time            `json:"created_at"`
}

type crashBundleProcess struct {
	PID       int       `json:"pid,omitzero"`
	Command   string    `json:"command,omitempty"`
	Args      []string  `json:"args,omitempty"`
	Cwd       string    `json:"cwd,omitempty"`
	StartedAt time.Time `json:"started_at"`
	ExitCode  *int      `json:"exit_code,omitzero"`
	Signal    string    `json:"signal,omitempty"`
}

func (m *Manager) attachCrashBundleToFailure(
	ctx context.Context,
	session *Session,
	failure *store.SessionFailure,
	err error,
	stderr string,
) (*store.SessionFailure, error) {
	if failure == nil || !failureShouldHaveCrashBundle(failure.Kind) {
		return store.CloneSessionFailure(failure), nil
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return store.CloneSessionFailure(failure), err
		}
	}

	normalized := normalizeSessionFailure(failure, "")
	if normalized == nil {
		return nil, nil
	}
	path, err := m.writeCrashBundle(session, *normalized, err, stderr)
	if err != nil {
		return normalized, err
	}
	normalized.CrashBundlePath = path
	return normalized, nil
}

func (m *Manager) attachPromptFailureDiagnostics(
	ctx context.Context,
	session *Session,
	event acp.AgentEvent,
) acp.AgentEvent {
	if event.Failure == nil {
		return event
	}
	proc := session.processHandle()
	exited := proc != nil && isProcessDone(proc)
	if !exited && isProviderRefusal(event.Failure) {
		// The transcript and the event summaries keep the refusal of a live provider.
		// A bundle for each one hides the real crashes.
		event.Failure = normalizeSessionFailure(event.Failure, "")
		event.Error = failureSummary(event.Failure, event.Error)
		return event
	}
	var eventErr error
	if strings.TrimSpace(event.Error) != "" {
		eventErr = errors.New(event.Error)
	}
	stderr := ""
	if exited {
		stderr = proc.Stderr()
	}
	failure, err := m.attachCrashBundleToFailure(ctx, session, event.Failure, eventErr, stderr)
	if err != nil {
		m.sessionLogger(session).Warn(
			"session: write prompt failure crash bundle failed",
			"turn_id", event.TurnID,
			"failure_kind", event.Failure.Kind,
			"error", err,
		)
	}
	event.Failure = failure
	event.Error = failureSummary(failure, event.Error)
	return event
}

func (m *Manager) writeCrashBundle(
	session *Session,
	failure store.SessionFailure,
	err error,
	stderr string,
) (string, error) {
	return m.writeCrashBundleAtPath(session, failure, err, stderr, "")
}

func (m *Manager) writeCrashBundleAtPath(
	session *Session,
	failure store.SessionFailure,
	err error,
	stderr string,
	targetPath string,
) (string, error) {
	if session == nil {
		return "", nil
	}
	info := session.Info()
	if info == nil {
		return "", nil
	}
	dir := crashBundleDir(m.homePaths.LogsDir)
	if err := os.MkdirAll(dir, crashBundleDirMode); err != nil {
		return "", fmt.Errorf("session: create crash bundle directory %q: %w", dir, err)
	}

	normalizedFailure := normalizeSessionFailure(&failure, "")
	if normalizedFailure == nil {
		return "", nil
	}
	document := crashBundleDocument{
		Schema:    crashBundleSchema,
		SessionID: strings.TrimSpace(info.ID),
		AgentName: strings.TrimSpace(info.AgentName),
		Provider:  strings.TrimSpace(info.Provider),
		State:     info.State,
		Failure:   *normalizedFailure,
		Error:     diagnostics.RedactAndBound(errorText(err), maxCrashEvidenceBytes),
		Stderr:    diagnostics.RedactAndBound(stderr, maxCrashEvidenceBytes),
		CreatedAt: m.now().UTC(),
	}
	if proc := session.processHandle(); proc != nil {
		process := &crashBundleProcess{
			PID:       proc.PID,
			Command:   diagnostics.RedactAndBound(proc.Command, maxCrashEvidenceBytes),
			Args:      redactStringSlice(proc.Command, proc.Args),
			Cwd:       diagnostics.RedactAndBound(proc.Cwd, maxCrashEvidenceBytes),
			StartedAt: proc.StartedAt.UTC(),
		}
		if status, ok := proc.ExitStatus(); ok {
			if exitCode, available := status.ExitCodeValue(); available {
				process.ExitCode = &exitCode
			}
			process.Signal = status.Signal
		}
		document.Process = process
	}

	payload, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return "", fmt.Errorf("session: marshal crash bundle: %w", err)
	}
	payload = append(payload, '\n')

	path := filepath.Clean(targetPath)
	if targetPath == "" {
		path = filepath.Join(dir, crashBundleFileName(info.ID, failure.Kind, document.CreatedAt))
	} else if filepath.Dir(path) != filepath.Clean(dir) {
		return "", fmt.Errorf("session: crash bundle path %q is outside %q", targetPath, dir)
	}
	if err := fileutil.AtomicWriteFile(path, payload, crashBundleFileMode); err != nil {
		return "", fmt.Errorf("session: write crash bundle %q: %w", path, err)
	}
	return path, nil
}

func reusableCrashBundleFailure(
	existing *store.SessionFailure,
	classified *store.SessionFailure,
) (*store.SessionFailure, bool) {
	if existing == nil || classified == nil {
		return nil, false
	}
	normalizedExisting := existing.Normalize()
	normalizedClassified := classified.Normalize()
	if normalizedExisting.CrashBundlePath == "" || normalizedExisting.Kind != normalizedClassified.Kind {
		return nil, false
	}
	normalizedClassified.CrashBundlePath = normalizedExisting.CrashBundlePath
	return &normalizedClassified, true
}

func failureShouldHaveCrashBundle(kind store.FailureKind) bool {
	switch kind {
	case store.FailureStartup,
		store.FailureHandshake,
		store.FailureLoad,
		store.FailureProtocol,
		store.FailurePrompt,
		store.FailureProcess,
		store.FailureTransport:
		return true
	default:
		return false
	}
}

// isProviderRefusal reports a prompt failure that is a classified answer of the provider.
func isProviderRefusal(failure *store.SessionFailure) bool {
	if failure.Kind != store.FailurePrompt {
		return false
	}
	diagnostic, ok := acp.ProviderFailureDiagnosticFromSummary(failure.Summary)
	if !ok {
		return false
	}
	switch diagnostic.Kind {
	case acp.ProviderFailureRateLimited,
		acp.ProviderFailureUnauthenticated,
		acp.ProviderFailureInvalidModel,
		acp.ProviderFailureModelUnavailable:
		return true
	default:
		return false
	}
}

func crashBundleFileName(sessionID string, kind store.FailureKind, ts time.Time) string {
	sessionName := sanitizeCrashBundleName(sessionID)
	kindName := sanitizeCrashBundleName(string(kind))
	suffix := kindName + "-" + fmt.Sprintf("%d", ts.UnixNano())
	maxSessionNameBytes := crashBundleNameMaxBytes - len(suffix) - 1
	if maxSessionNameBytes > 0 && len(sessionName) > maxSessionNameBytes {
		sessionName = strings.Trim(sessionName[:maxSessionNameBytes], "-_")
		if sessionName == "" {
			sessionName = crashBundleUnknownName
		}
	}

	base := sessionName + "-" + suffix
	if len(base) > crashBundleNameMaxBytes {
		base = base[len(base)-crashBundleNameMaxBytes:]
	}
	return base + crashBundleExtension
}

func sanitizeCrashBundleName(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return crashBundleUnknownName
	}
	var builder strings.Builder
	for _, r := range trimmed {
		switch {
		case r >= 'a' && r <= 'z':
			builder.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			builder.WriteRune(r)
		case r >= '0' && r <= '9':
			builder.WriteRune(r)
		case r == '-' || r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteByte('-')
		}
	}
	sanitized := strings.Trim(builder.String(), "-")
	if sanitized == "" {
		return crashBundleUnknownName
	}
	return sanitized
}

func redactStringSlice(command string, values []string) []string {
	if len(values) == 0 {
		return nil
	}
	redacted := make([]string, 0, len(values))
	// A sensitive flag and its value are two separate arguments.
	for _, value := range diagnostics.RedactCommandArgs(command, values) {
		redacted = append(redacted, diagnostics.RedactAndBound(value, maxCrashEvidenceBytes))
	}
	return redacted
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
