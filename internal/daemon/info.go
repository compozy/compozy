// Package daemon wires the Compozy runtime packages into a single long-lived process.
package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const daemonInfoMaxBytes = 64 << 10

// Info is the persisted daemon discovery record written to daemon.json.
type Info struct {
	// Socket is the absolute path of the running UDS server. Older records omit it.
	Socket    string    `json:"socket,omitempty"`
	PID       int       `json:"pid"`
	HTTPHost  string    `json:"http_host,omitempty"`
	Port      int       `json:"port"`
	StartedAt time.Time `json:"started_at"`
	// ReadinessPhase is the lifecycle phase when this file was written; absent on older daemons.
	ReadinessPhase string `json:"readiness_phase,omitempty"`
	// ServiceRestart indicates that coordinated restart preserves service supervision.
	ServiceRestart bool `json:"service_restart,omitempty"`
}

// Validate ensures the persisted daemon info remains usable for discovery.
func (i Info) Validate() error {
	switch {
	case i.PID <= 0:
		return fmt.Errorf("daemon: daemon pid must be positive: %d", i.PID)
	case i.Port < 0 || i.Port > 65535:
		return fmt.Errorf("daemon: daemon port must be between 0 and 65535: %d", i.Port)
	case i.StartedAt.IsZero():
		return errors.New("daemon: daemon start time is required")
	}
	return nil
}

// ReadInfo loads daemon.json from disk.
func ReadInfo(path string) (_ Info, returnErr error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return Info{}, errors.New("daemon: daemon info path is required")
	}

	file, err := os.Open(cleanPath)
	if err != nil {
		return Info{}, fmt.Errorf("daemon: read daemon info %q: %w", cleanPath, err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("daemon: close daemon info %q: %w", cleanPath, err))
		}
	}()

	data, err := io.ReadAll(io.LimitReader(file, daemonInfoMaxBytes+1))
	if err != nil {
		return Info{}, fmt.Errorf("daemon: read daemon info %q: %w", cleanPath, err)
	}
	if len(data) > daemonInfoMaxBytes {
		return Info{}, fmt.Errorf("daemon: daemon info %q exceeds %d bytes", cleanPath, daemonInfoMaxBytes)
	}

	var info Info
	if err := json.Unmarshal(data, &info); err != nil {
		return Info{}, fmt.Errorf("daemon: decode daemon info %q: %w", cleanPath, err)
	}
	if err := info.Validate(); err != nil {
		return Info{}, err
	}

	return info, nil
}

// WriteInfo writes daemon.json atomically via temp file and rename.
func WriteInfo(path string, info Info) (returnErr error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return errors.New("daemon: daemon info path is required")
	}
	if err := info.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cleanPath), 0o755); err != nil {
		return fmt.Errorf("daemon: create daemon info directory for %q: %w", cleanPath, err)
	}

	payload, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return fmt.Errorf("daemon: encode daemon info %q: %w", cleanPath, err)
	}
	payload = append(payload, '\n')

	file, err := os.CreateTemp(filepath.Dir(cleanPath), filepath.Base(cleanPath)+".tmp-*")
	if err != nil {
		return fmt.Errorf("daemon: create temp daemon info for %q: %w", cleanPath, err)
	}
	tempPath := file.Name()
	removeTemp := true
	defer func() {
		if !removeTemp {
			return
		}
		if err := os.Remove(tempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			returnErr = errors.Join(returnErr, fmt.Errorf("daemon: remove temp daemon info %q: %w", tempPath, err))
		}
	}()

	if _, err := file.Write(payload); err != nil {
		returnErr = fmt.Errorf("daemon: write temp daemon info %q: %w", tempPath, err)
		if closeErr := file.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("daemon: close temp daemon info %q: %w", tempPath, closeErr))
		}
		return returnErr
	}
	if err := file.Sync(); err != nil {
		returnErr = fmt.Errorf("daemon: sync temp daemon info %q: %w", tempPath, err)
		if closeErr := file.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("daemon: close temp daemon info %q: %w", tempPath, closeErr))
		}
		return returnErr
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("daemon: close temp daemon info %q: %w", tempPath, err)
	}
	if err := os.Rename(tempPath, cleanPath); err != nil {
		return fmt.Errorf("daemon: replace daemon info %q: %w", cleanPath, err)
	}
	removeTemp = false

	return syncDir(filepath.Dir(cleanPath))
}

// RemoveInfo removes daemon.json if it exists.
func RemoveInfo(path string) error {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return nil
	}

	if err := os.Remove(cleanPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("daemon: remove daemon info %q: %w", cleanPath, err)
	}
	return nil
}
