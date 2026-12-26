package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	compozylogger "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/procutil"
)

type restartRequestRuntime struct {
	now           func() time.Time
	startedAt     time.Time
	socketPath    string
	activeSession int
	pid           int
	executable    func() (string, error)
	startDetached detachedStartFunc
	signalProcess func(int, syscall.Signal) error
	preflight     restartPreflightFunc
}

func defaultDetachedStart(ctx context.Context, req detachedStartRequest) (restartProcess, error) {
	return procutil.SpawnDetachedLoggedProcess(ctx, procutil.DetachedLaunchRequest{
		DaemonHandoff: true,
		Binary:        req.binary,
		Args:          append([]string(nil), req.args...),
		Sandbox:       compozylogger.WithMirrorToStderrEnv(append([]string(nil), req.sandbox...), false),
		LogPath:       req.logPath,
	})
}

func newRestartStore(homePaths compozyconfig.HomePaths, now func() time.Time) *restartStore {
	if now == nil {
		now = func() time.Time {
			return time.Now().UTC()
		}
	}
	return &restartStore{
		homePaths: homePaths,
		now:       now,
	}
}

// ReadRestartOperation reads restart progress without requiring a ready daemon.
func ReadRestartOperation(homePaths compozyconfig.HomePaths, operationID string) (RestartOperation, error) {
	return newRestartStore(homePaths, nil).Get(operationID)
}

func (s *restartStore) Create(operation RestartOperation) (RestartOperation, error) {
	now := s.now().UTC()
	if operation.Status == "" {
		operation.Status = RestartStatusPending
	}
	operation.StartedAt = now
	operation.UpdatedAt = now
	operation.CompletedAt = nil
	operation.NewPID = 0
	operation.FailureReason = ""
	if err := operation.Validate(); err != nil {
		return RestartOperation{}, err
	}

	path, err := s.operationPath(operation.OperationID)
	if err != nil {
		return RestartOperation{}, err
	}
	if _, err := os.Stat(path); err == nil {
		return RestartOperation{}, fmt.Errorf("daemon: restart operation %q already exists", operation.OperationID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return RestartOperation{}, fmt.Errorf("daemon: stat restart operation %q: %w", operation.OperationID, err)
	}

	if err := s.write(path, operation); err != nil {
		return RestartOperation{}, err
	}
	return operation, nil
}

func (s *restartStore) Get(operationID string) (RestartOperation, error) {
	path, err := s.operationPath(operationID)
	if err != nil {
		return RestartOperation{}, err
	}

	// Use fileutil.ReadRegularFile so Windows opens with FILE_SHARE_DELETE and never
	// collides with concurrent fileutil.AtomicWriteFile publication handles.
	data, _, err := fileutil.ReadRegularFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RestartOperation{}, fmt.Errorf("%w: %s", ErrRestartOperationNotFound, operationID)
		}
		return RestartOperation{}, fmt.Errorf("daemon: read restart operation %q: %w", operationID, err)
	}

	var operation RestartOperation
	if err := json.Unmarshal(data, &operation); err != nil {
		return RestartOperation{}, fmt.Errorf("daemon: decode restart operation %q: %w", operationID, err)
	}
	if err := operation.Validate(); err != nil {
		return RestartOperation{}, err
	}
	return operation, nil
}

func (s *restartStore) Transition(operationID string, transition restartTransition) (RestartOperation, error) {
	current, err := s.Get(operationID)
	if err != nil {
		return RestartOperation{}, err
	}

	next, err := advanceRestartOperation(current, transition, s.now().UTC())
	if err != nil {
		return RestartOperation{}, err
	}

	path, err := s.operationPath(operationID)
	if err != nil {
		return RestartOperation{}, err
	}
	if err := s.write(path, next); err != nil {
		return RestartOperation{}, err
	}
	return next, nil
}

// RecordProgress publishes migration progress for a replacement that is still starting;
// nil progress clears it once the migration finished. It reports false without writing
// when the operation is no longer awaiting this replacement.
func (s *restartStore) RecordProgress(operationID string, progress *RestartProgress) (bool, error) {
	current, err := s.Get(operationID)
	if err != nil {
		return false, err
	}
	if current.Status != RestartStatusStarting {
		return false, nil
	}
	now := s.now().UTC()
	if progress != nil {
		next := *progress
		next.Phase = RestartPhaseMigrating
		next.UpdatedAt = now
		progress = &next
	}
	current.Progress = progress
	current.UpdatedAt = now
	if err := current.Validate(); err != nil {
		return false, err
	}
	path, err := s.operationPath(operationID)
	if err != nil {
		return false, err
	}
	if err := s.write(path, current); err != nil {
		return false, err
	}
	return true, nil
}

func (s *restartStore) operationPath(operationID string) (string, error) {
	cleanID := strings.TrimSpace(operationID)
	if cleanID == "" {
		return "", errors.New("daemon: restart operation id is required")
	}
	if strings.ContainsAny(cleanID, `/\`) {
		return "", fmt.Errorf("daemon: restart operation id %q contains path separators", cleanID)
	}
	restartsDir := strings.TrimSpace(s.homePaths.RestartsDir)
	if restartsDir == "" {
		return "", errors.New("daemon: restart operations directory is required")
	}
	return filepath.Join(restartsDir, cleanID+".json"), nil
}

func (s *restartStore) write(path string, operation RestartOperation) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("daemon: create restart operation directory for %q: %w", path, err)
	}
	payload, err := json.MarshalIndent(operation, "", "  ")
	if err != nil {
		return fmt.Errorf("daemon: encode restart operation %q: %w", operation.OperationID, err)
	}
	payload = append(payload, '\n')
	if err := fileutil.AtomicWriteFile(path, payload, 0o600); err != nil {
		return fmt.Errorf("daemon: persist restart operation %q: %w", operation.OperationID, err)
	}
	return nil
}
