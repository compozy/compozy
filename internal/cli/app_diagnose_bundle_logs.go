package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
)

const (
	appDiagnosticBundleLogMessageMaxBytes = 512
	appDiagnosticBundleInfoLogLevel       = "INFO"
	appDiagnosticBundleSecretTerm         = "secret"
	appDiagnosticBundleTokenTerm          = "token"
	appDiagnosticBundleConfigTerm         = "config"
	appDiagnosticBundleSessionTerm        = "session"
	appDiagnosticBundleRedacted           = "[redacted]"
)

type appDiagnosticBundleLogRecord struct {
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	BootID    string `json:"boot_id"`
	Message   string `json:"message"`
	appDiagnosticBundleLogDetails
}

// appDiagnosticBundleLogDetails names the cause and the place of an event.
type appDiagnosticBundleLogDetails struct {
	Error  appDiagnosticBundleLogText `json:"error,omitempty"`
	Step   appDiagnosticBundleLogText `json:"step,omitempty"`
	Phase  appDiagnosticBundleLogText `json:"phase,omitempty"`
	Status appDiagnosticBundleLogText `json:"status,omitempty"`
}

// appDiagnosticBundleLogText ignores a value that is not a string, so the line stays readable.
type appDiagnosticBundleLogText string

func (text *appDiagnosticBundleLogText) UnmarshalJSON(raw []byte) error {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	if decoded, ok := value.(string); ok {
		*text = appDiagnosticBundleLogText(decoded)
	}
	return nil
}

func collectAppDiagnosticBundleEntries(
	homePaths compozyconfig.HomePaths,
	report appDiagnosticReport,
	manifest []byte,
) ([]appDiagnosticBundleEntry, error) {
	if int64(len(manifest)) > appDiagnosticBundleContentMaxBytes {
		return nil, cliErrorf("app diagnose: diagnostic bundle manifest exceeds its size limit")
	}
	entries := []appDiagnosticBundleEntry{{Name: appDiagnosticBundleManifestFile, Data: manifest}}
	totalBytes := int64(len(manifest))
	for _, source := range []appDiagnosticBundleLogSource{
		{
			Name: appDiagnosticBundleDesktopLogFile,
			Path: filepath.Join(homePaths.LogsDir, appDiagnosticBundleDesktopLogFile),
		},
		{
			Name: appDiagnosticBundleBootstrapLogFile,
			Path: filepath.Join(homePaths.LogsDir, appDiagnosticBundleBootstrapLogFile),
		},
	} {
		entry, err := collectAppDiagnosticBundleLogEntry(source, report, homePaths)
		if err != nil {
			slog.Debug("skip optional desktop diagnostic log tail", "entry", source.Name, automationErrorKey, err)
			continue
		}
		if entry == nil || totalBytes+int64(len(entry.Data)) > appDiagnosticBundleContentMaxBytes {
			continue
		}
		totalBytes += int64(len(entry.Data))
		entries = append(entries, *entry)
	}
	return entries, nil
}

type appDiagnosticBundleLogSource struct {
	Name string
	Path string
}

func collectAppDiagnosticBundleLogEntry(
	source appDiagnosticBundleLogSource,
	report appDiagnosticReport,
	homePaths compozyconfig.HomePaths,
) (*appDiagnosticBundleEntry, error) {
	tail, whole, err := readAppDiagnosticBundleLogTail(source.Path, appDiagnosticBundleLogTailMaxBytes)
	if err != nil {
		return nil, err
	}
	// The app rotates its logs, so an earlier file can hold the start of the run.
	if missing := appDiagnosticBundleLogTailMaxBytes - int64(len(tail)); whole && missing > 0 {
		earlier, _, earlierErr := readAppDiagnosticBundleLogTail(source.Path+".1", missing)
		if earlierErr != nil {
			return nil, earlierErr
		}
		tail = slices.Concat(earlier, tail)
	}
	if len(tail) == 0 {
		return nil, nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return nil, wrapCLIError("app diagnose: resolve user home for log redaction", err)
	}
	redacted := redactAppDiagnosticBundleLogTail(tail, report, homePaths, userHome)
	if len(redacted) == 0 {
		return nil, nil
	}
	return &appDiagnosticBundleEntry{Name: source.Name, Data: redacted}, nil
}

// readAppDiagnosticBundleLogTail returns the last complete lines of a log. The second result is
// true when they are all the lines of the log.
func readAppDiagnosticBundleLogTail(path string, limit int64) (tail []byte, whole bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || info != nil && (info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular()) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, wrapCLIError("app diagnose: inspect diagnostic log", err)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false, wrapCLIError("app diagnose: open diagnostic log", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			closeErr = wrapCLIError("app diagnose: close diagnostic log", closeErr)
			if err == nil {
				err = closeErr
			} else {
				err = errors.Join(err, closeErr)
			}
		}
	}()
	whole = info.Size() <= limit
	if !whole {
		if _, err := file.Seek(-limit, io.SeekEnd); err != nil {
			return nil, false, wrapCLIError("app diagnose: seek diagnostic log tail", err)
		}
	}
	tail, err = io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return nil, false, wrapCLIError("app diagnose: read diagnostic log tail", err)
	}
	if !whole {
		if index := bytes.IndexByte(tail, '\n'); index >= 0 {
			tail = tail[index+1:]
		} else {
			tail = nil
		}
	}
	return tail, whole, nil
}

func redactAppDiagnosticBundleLogTail(
	tail []byte,
	report appDiagnosticReport,
	homePaths compozyconfig.HomePaths,
	userHome string,
) []byte {
	var lines []string
	size := 0
	// The newest lines name the failure, so the limit drops the oldest ones.
	for _, line := range slices.Backward(bytes.Split(tail, []byte{'\n'})) {
		redacted, ok := redactAppDiagnosticBundleLogLine(line, report, homePaths, userHome)
		if !ok {
			continue
		}
		size += len(redacted) + 1
		if size > int(appDiagnosticBundleLogTailMaxBytes) {
			break
		}
		lines = append(lines, redacted+"\n")
	}
	slices.Reverse(lines)
	return []byte(strings.Join(lines, ""))
}

func redactAppDiagnosticBundleLogLine(
	line []byte,
	report appDiagnosticReport,
	homePaths compozyconfig.HomePaths,
	userHome string,
) (string, bool) {
	var record appDiagnosticBundleLogRecord
	if err := json.Unmarshal(line, &record); err != nil || !isAppDiagnosticBundleRun(report, record.BootID) {
		return "", false
	}
	timestamp, err := time.Parse(time.RFC3339, record.Timestamp)
	if err != nil || !isAppDiagnosticBundleLogLevelAllowed(record.Level) ||
		containsAppDiagnosticBundleNonShareableContent(record.Message) {
		return "", false
	}
	message := redactAppDiagnosticBundleLogMessage(record.Message, homePaths, userHome)
	if message == "" {
		return "", false
	}
	encoded, err := json.Marshal(appDiagnosticBundleLogRecord{
		Timestamp: timestamp.UTC().Format(time.RFC3339),
		Level:     strings.ToLower(record.Level),
		BootID:    record.BootID,
		Message:   message,
		appDiagnosticBundleLogDetails: appDiagnosticBundleLogDetails{
			Error:  shareableAppDiagnosticBundleLogText(record.Error, homePaths, userHome),
			Step:   shareableAppDiagnosticBundleLogText(record.Step, homePaths, userHome),
			Phase:  shareableAppDiagnosticBundleLogText(record.Phase, homePaths, userHome),
			Status: shareableAppDiagnosticBundleLogText(record.Status, homePaths, userHome),
		},
	})
	if err != nil {
		return "", false
	}
	return string(encoded), true
}

// isAppDiagnosticBundleRun accepts the reported run and the run that crashed before it.
func isAppDiagnosticBundleRun(report appDiagnosticReport, bootID string) bool {
	return bootID == report.BootID ||
		bootID != "" && report.PreviousCrash != nil && bootID == report.PreviousCrash.BootID
}

func shareableAppDiagnosticBundleLogText(
	text appDiagnosticBundleLogText,
	homePaths compozyconfig.HomePaths,
	userHome string,
) appDiagnosticBundleLogText {
	value := strings.TrimSpace(string(text))
	if value == "" {
		return ""
	}
	if containsAppDiagnosticBundleNonShareableContent(value) {
		return appDiagnosticBundleRedacted
	}
	return appDiagnosticBundleLogText(redactAppDiagnosticBundleLogMessage(value, homePaths, userHome))
}

func isAppDiagnosticBundleLogLevelAllowed(level string) bool {
	level = strings.ToLower(level)
	return level == automationErrorKey || level == "warn" ||
		strings.EqualFold(level, appDiagnosticBundleInfoLogLevel) || level == "debug"
}

func containsAppDiagnosticBundleNonShareableContent(message string) bool {
	message = strings.ToLower(message)
	for _, term := range []string{
		appDiagnosticBundleConfigTerm,
		appDiagnosticBundleSessionTerm,
		"transcript",
		"credential",
		"password",
		appDiagnosticBundleSecretTerm,
		appDiagnosticBundleTokenTerm,
		"authorization",
		"compozy.db",
		"sqlite",
	} {
		if strings.Contains(message, term) {
			return true
		}
	}
	return false
}

func redactAppDiagnosticBundleLogMessage(
	message string,
	homePaths compozyconfig.HomePaths,
	userHome string,
) string {
	redacted := message
	for _, path := range []string{
		homePaths.HomeDir,
		homePaths.LogsDir,
		filepath.Join(homePaths.LogsDir, appDiagnosticBundleDesktopLogFile),
	} {
		if path != "" && path != string(filepath.Separator) {
			redacted = strings.ReplaceAll(redacted, path, appDiagnosticBundleRedacted)
		}
	}
	if userHome != "" && userHome != string(filepath.Separator) {
		redacted = strings.ReplaceAll(redacted, userHome, appDiagnosticBundleRedacted)
	}
	return diagnosticspkg.RedactAndBound(redacted, appDiagnosticBundleLogMessageMaxBytes)
}
