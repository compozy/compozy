package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"

	"os"

	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	automationmodel "github.com/compozy/compozy/internal/automation/model"

	settingspkg "github.com/compozy/compozy/internal/settings"
)

func settingsRestartStatusURL(operationID string) string {
	return settingsRestartStatusPathPrefix + strings.TrimSpace(operationID)
}

func openSettingsLogTailFile(path string) (*os.File, os.FileInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open settings log tail file %q: %w", path, err)
	}
	info, err := file.Stat()
	if err != nil {
		return nil, nil, closeSettingsLogTailFileOnError(
			file,
			path,
			fmt.Errorf("stat settings log tail file %q: %w", path, err),
		)
	}
	if _, err := file.Seek(0, io.SeekEnd); err != nil {
		return nil, nil, closeSettingsLogTailFileOnError(
			file,
			path,
			fmt.Errorf("seek settings log tail file %q: %w", path, err),
		)
	}
	return file, info, nil
}

func closeSettingsLogTailFileOnError(file *os.File, path string, cause error) error {
	closeErr := file.Close()
	if closeErr == nil {
		return cause
	}
	return errors.Join(cause, fmt.Errorf("close settings log tail file %q: %w", path, closeErr))
}

func settingsLogTailPollInterval(interval time.Duration) time.Duration {
	if interval > 0 {
		return interval
	}
	return defaultPollInterval
}

func settingsLogTailRotated(path string, initial os.FileInfo, file *os.File) (bool, error) {
	current, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return true, nil
		}
		return false, fmt.Errorf("stat settings log tail file %q: %w", path, err)
	}
	if initial != nil && !os.SameFile(initial, current) {
		return true, nil
	}
	if file != nil {
		offset, seekErr := file.Seek(0, io.SeekCurrent)
		if seekErr != nil {
			return false, fmt.Errorf("read settings log tail offset: %w", seekErr)
		}
		if current.Size() < offset {
			return true, nil
		}
	}
	return false, nil
}

// drainSettingsLogTail sends each complete line that the file holds. It reports false when the viewer left. The
// caller must not log that: the daemon writes its log to this file, so a warning for each lost line would add a
// line in front of the reader and the read would not reach the end of the file.
func drainSettingsLogTail(
	ctx context.Context,
	writer FlushWriter,
	reader *bufio.Reader,
	partial *string,
) (bool, error) {
	for ctx.Err() == nil {
		line, err := reader.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				*partial += line
				return true, nil
			}
			return true, fmt.Errorf("read settings log tail: %w", err)
		}
		line = *partial + line
		*partial = ""
		if err := WriteSSE(writer, SSEMessage{
			Name: "log",
			Data: contract.SettingsLogTailEventPayload{Line: strings.TrimRight(line, "\r\n")},
		}); err != nil {
			return false, nil
		}
	}
	return false, nil
}

func findSettingsProvider(values []settingspkg.ProviderItem, name string) (settingspkg.ProviderItem, bool) {
	for idx := range values {
		value := &values[idx]
		if strings.TrimSpace(value.Name) == name {
			return *value, true
		}
	}
	return settingspkg.ProviderItem{}, false
}

func automationFireLimitFromPayload(
	payload automationmodel.FireLimitConfig,
) automationmodel.FireLimitConfig {
	return payload
}
