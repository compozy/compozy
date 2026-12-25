package support

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	// The structured log keeps "<name>-<time><ext>" copies. A raw process log keeps one ".1" copy.
	rotatedLogTimeLayout = "2006-01-02T15-04-05.000"
	replacedLogSuffix    = ".1"
	compressedLogSuffix  = ".gz"
	logReadBufferBytes   = 32 << 10
)

type tailArtifact struct {
	path     string
	source   string
	maxBytes int64
}

func (b *Builder) tailArtifacts() []tailArtifact {
	artifactMax := b.artifactMaxBytes()
	return []tailArtifact{
		{path: "logs-tail.txt", source: b.HomePaths.LogFile, maxBytes: b.logTailMaxBytes()},
		{path: "daemon-stdio-tail.txt", source: b.HomePaths.DaemonStdioLogFile, maxBytes: artifactMax},
		{path: "update-history-tail.jsonl", source: b.HomePaths.UpdateHistoryFile, maxBytes: artifactMax},
	}
}

func (b *Builder) addTailArtifacts(ctx context.Context, writer *bundleArchiveWriter, manifest *Manifest) error {
	for _, artifact := range b.tailArtifacts() {
		if err := addTailArtifact(ctx, writer, manifest, artifact); err != nil {
			return err
		}
	}
	return nil
}

func addTailArtifact(
	ctx context.Context,
	writer *bundleArchiveWriter,
	manifest *Manifest,
	artifact tailArtifact,
) error {
	if err := buildContextError(ctx); err != nil {
		return err
	}
	source := strings.TrimSpace(artifact.source)
	if source == "" {
		manifest.omit(artifact.path, "log file path unavailable")
		return nil
	}
	data, truncated, err := readLogTail(ctx, source, artifact.maxBytes)
	if contextErr := buildContextError(ctx); contextErr != nil {
		return contextErr
	}
	if errors.Is(err, os.ErrNotExist) {
		manifest.omit(artifact.path, "log file not found")
		return nil
	}
	if err != nil {
		manifest.omit(artifact.path, diagnostics.RedactAndBound(err.Error(), 512))
		return nil
	}
	redacted := []byte(diagnostics.Redact(string(data)))
	// A redaction marker can be longer than the secret that it replaces.
	if over := int64(len(redacted)) - artifact.maxBytes; over > 0 {
		redacted = dropCutLine(redacted[over:])
		truncated = true
	}
	if err := writer.addBytes(artifact.path, redacted, truncated, redactionVersion, manifest); err != nil {
		manifest.omit(artifact.path, diagnostics.RedactAndBound(err.Error(), 512))
	}
	return buildContextError(ctx)
}

// readLogTail returns the last maxBytes of a log, and whether older text is missing from them.
// Rotated copies supply the text that a rotation took out of the active file.
func readLogTail(ctx context.Context, path string, maxBytes int64) ([]byte, bool, error) {
	active, err := readLogFile(ctx, path, maxBytes)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return nil, false, err
	}
	missingErr := err
	copies, err := rotatedLogs(path)
	if err != nil {
		return nil, false, err
	}
	tail, truncated := active.data, active.cut
	for _, name := range copies {
		remaining := maxBytes - int64(len(tail))
		if truncated || remaining <= 0 {
			truncated = true
			break
		}
		older, readErr := readLogFile(ctx, name, remaining)
		if readErr != nil {
			// The newer text is still useful without an unreadable older copy.
			truncated = true
			break
		}
		missing = false
		if os.SameFile(active.info, older.info) {
			// The log rotated after the read of the active file.
			continue
		}
		tail, truncated = slices.Concat(older.data, tail), older.cut
	}
	if missing {
		return nil, false, missingErr
	}
	return tail, truncated, nil
}

type logFileTail struct {
	info os.FileInfo
	data []byte
	cut  bool
}

func readLogFile(ctx context.Context, path string, maxBytes int64) (tail logFileTail, err error) {
	file, err := os.Open(path)
	if err != nil {
		return logFileTail{}, fmt.Errorf("support: open log tail: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("support: close log tail: %w", closeErr))
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return logFileTail{}, fmt.Errorf("support: stat log tail: %w", err)
	}
	skipped := int64(0)
	var reader io.Reader
	if strings.HasSuffix(path, compressedLogSuffix) {
		reader, err = gzip.NewReader(file)
		if err != nil {
			return logFileTail{}, fmt.Errorf("support: open compressed log tail: %w", err)
		}
	} else {
		// The daemon can append during the read. The section ends at the present size.
		skipped = max(info.Size()-maxBytes, 0)
		reader = io.NewSectionReader(file, skipped, info.Size()-skipped)
	}
	data, cut, err := lastBytes(ctx, reader, maxBytes)
	if err != nil {
		return logFileTail{}, fmt.Errorf("support: read log tail: %w", err)
	}
	if skipped > 0 || cut {
		data, cut = dropCutLine(data), true
	}
	return logFileTail{info: info, data: data, cut: cut}, nil
}

// lastBytes reads the complete stream and keeps its last maxBytes.
func lastBytes(ctx context.Context, reader io.Reader, maxBytes int64) ([]byte, bool, error) {
	var data []byte
	cut := false
	buffer := make([]byte, logReadBufferBytes)
	for {
		if err := buildContextError(ctx); err != nil {
			return nil, false, err
		}
		read, err := reader.Read(buffer)
		data = append(data, buffer[:read]...)
		if over := int64(len(data)) - maxBytes; over > maxBytes || (over > 0 && err != nil) {
			data = append(data[:0], data[over:]...)
			cut = true
		}
		if errors.Is(err, io.EOF) {
			return data, cut, nil
		}
		if err != nil {
			return nil, false, err
		}
	}
}

// dropCutLine removes the first line of a cut text. Redaction cannot recognize the end of a cut secret.
func dropCutLine(data []byte) []byte {
	_, rest, _ := bytes.Cut(data, []byte("\n"))
	return rest
}

// rotatedLogs returns the paths of the rotated copies of a log, newest first.
func rotatedLogs(path string) ([]string, error) {
	dir, name := filepath.Dir(path), filepath.Base(path)
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("support: list rotated logs: %w", err)
	}
	extension := filepath.Ext(name)
	prefix := strings.TrimSuffix(name, extension) + "-"
	previous := ""
	var copies []string
	for _, file := range files {
		if file.Name() == name+replacedLogSuffix {
			copies = append(copies, filepath.Join(dir, file.Name()))
			continue
		}
		rotated, ok := strings.CutPrefix(strings.TrimSuffix(file.Name(), compressedLogSuffix), prefix)
		if !ok {
			continue
		}
		stamp, ok := strings.CutSuffix(rotated, extension)
		if !ok || stamp == previous {
			// During a compression both copies exist. The names sort the complete plain copy first.
			continue
		}
		if _, err := time.Parse(rotatedLogTimeLayout, stamp); err != nil {
			continue
		}
		previous = stamp
		copies = append(copies, filepath.Join(dir, file.Name()))
	}
	slices.Reverse(copies)
	return copies, nil
}
