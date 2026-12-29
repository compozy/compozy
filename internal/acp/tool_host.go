package acp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
)

type permissionOperation = PermissionOperation

const (
	permissionReadTextFile     = PermissionOperationReadTextFile
	permissionWriteTextFile    = PermissionOperationWriteTextFile
	permissionCreateTerminal   = PermissionOperationCreateTerminal
	permissionCloseTerminal    = PermissionOperationCloseTerminal
	permissionRequestToolGrant = PermissionOperationRequestToolGrant
)

type permissionDecision = PermissionDecision

const (
	decisionPending      = PermissionDecisionPending
	decisionCanceled     = PermissionDecisionCanceled
	decisionAllowOnce    = PermissionDecisionAllowOnce
	decisionAllowAlways  = PermissionDecisionAllowAlways
	decisionRejectOnce   = PermissionDecisionRejectOnce
	decisionRejectAlways = PermissionDecisionRejectAlways
)

var _ ToolHost = (*localToolHost)(nil)

type localToolHost struct {
	cwd         string
	permissions permissionPolicy
	terminals   *terminalManager
}

type localRuntimeConfig struct {
	terminalManager TerminalHost
	terminalScope   LocalTerminalScope
	additionalRoots []string
}

type LocalTerminalScope struct {
	WorkspaceID  string
	ProfileID    string
	SessionID    string
	Generation   int64
	ActorID      string
	AllowedRoots []string
}

// LocalRuntimeOption customizes local ACP runtime helpers.
type LocalRuntimeOption func(*localRuntimeConfig)

func WithLocalTerminalManager(manager TerminalHost, scope LocalTerminalScope) LocalRuntimeOption {
	return func(cfg *localRuntimeConfig) {
		cfg.terminalManager = manager
		cfg.terminalScope = scope
	}
}

// WithLocalAdditionalRoots authorizes local tool-host paths outside the primary root.
func WithLocalAdditionalRoots(roots ...string) LocalRuntimeOption {
	snapshot := append([]string(nil), roots...)
	return func(cfg *localRuntimeConfig) {
		cfg.additionalRoots = append(cfg.additionalRoots, snapshot...)
	}
}

// NewLocalToolHost returns the local daemon-host file, permission, and terminal host.
func NewLocalToolHost(
	ctx context.Context,
	root string,
	mode compozyconfig.PermissionMode,
	logger *slog.Logger,
	opts ...LocalRuntimeOption,
) (ToolHost, error) {
	return newLocalToolHost(ctx, root, mode, logger, opts...)
}

func newLocalToolHost(
	ctx context.Context,
	root string,
	mode compozyconfig.PermissionMode,
	logger *slog.Logger,
	opts ...LocalRuntimeOption,
) (*localToolHost, error) {
	if ctx == nil {
		return nil, errors.New("acp: local tool host context is required")
	}
	cfg := localRuntimeConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	policy, err := newPermissionPolicy(mode, root, cfg.additionalRoots...)
	if err != nil {
		return nil, err
	}
	return newLocalToolHostFromPolicy(ctx, root, policy, logger, opts...), nil
}

func newLocalToolHostFromPolicy(
	ctx context.Context,
	root string,
	policy permissionPolicy,
	logger *slog.Logger,
	opts ...LocalRuntimeOption,
) *localToolHost {
	if logger == nil {
		logger = slog.Default()
	}
	cfg := localRuntimeConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return &localToolHost{
		cwd:         root,
		permissions: policy,
		terminals:   newTerminalManager(ctx, logger, cfg.terminalManager, cfg.terminalScope),
	}
}

// A file response must fit in a single ACP message with room for the envelope.
const maxTextFileBytes = 8 << 20

func (h *localToolHost) ReadTextFile(ctx context.Context, req acpsdk.ReadTextFileRequest) (string, error) {
	if err := h.Authorize(permissionReadTextFile); err != nil {
		return "", err
	}
	resolvedPath, err := h.ResolvePath(req.Path)
	if err != nil {
		return "", err
	}
	if req.Line == nil && req.Limit == nil {
		content, _, err := fileutil.ReadRegularFile(resolvedPath, maxTextFileBytes)
		if err != nil {
			return "", fmt.Errorf("acp: read %q: %w", resolvedPath, err)
		}
		return string(content), nil
	}
	file, err := fileutil.OpenRegularFile(resolvedPath)
	if err != nil {
		return "", fmt.Errorf("acp: open %q: %w", resolvedPath, err)
	}
	content, err := readTextLines(ctx, file, req.Line, req.Limit)
	if err := errors.Join(err, file.Close()); err != nil {
		return "", fmt.Errorf("acp: read range %q: %w", resolvedPath, err)
	}
	return content, nil
}

// Count one-based lines without retaining skipped bytes. Keep the original
// separators except for the newline that ends the last requested line.
func readTextLines(ctx context.Context, source io.Reader, line, limit *uint32) (string, error) {
	skip, remaining := uint32(0), int64(-1)
	if line != nil && *line > 1 {
		skip = *line - 1
	}
	if limit != nil {
		remaining = int64(*limit)
	}
	reader := bufio.NewReader(source)
	var result strings.Builder
	for remaining != 0 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		part, err := reader.ReadSlice('\n')
		switch {
		case err != nil && !errors.Is(err, bufio.ErrBufferFull) && !errors.Is(err, io.EOF):
			return "", err
		case skip > 0:
			if err == nil {
				skip--
			}
		default:
			if err == nil && remaining > 0 {
				remaining--
				if remaining == 0 {
					part = part[:len(part)-1]
				}
			}
			if len(part) > maxTextFileBytes-result.Len() {
				return "", errors.New("acp: requested lines exceed the read limit")
			}
			result.Write(part)
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	return result.String(), nil
}

func (h *localToolHost) WriteTextFile(_ context.Context, path string, content string) error {
	if err := h.Authorize(permissionWriteTextFile); err != nil {
		return err
	}
	resolvedPath, err := h.ResolvePath(path)
	if err != nil {
		return err
	}
	return h.permissions.writeFile(path, resolvedPath, []byte(content))
}

// writeFile writes a resolved path through its open root, so a link that appears after the
// containment check cannot move the write out of the root.
func (p permissionPolicy) writeFile(requestPath, resolvedPath string, content []byte) (err error) {
	if p.sensitiveHomeEdit(requestPath, resolvedPath) {
		return fmt.Errorf(
			"%w: sensitive home location %q resolves to %q",
			ErrPermissionDenied,
			requestPath,
			resolvedPath,
		)
	}
	rootPath, allowed := p.allowedRoot(resolvedPath)
	if !allowed {
		return fmt.Errorf("%w: %s", ErrPathOutsideWorkspace, resolvedPath)
	}
	relative, err := filepath.Rel(rootPath, resolvedPath)
	if err != nil {
		return fmt.Errorf("acp: relate %q to root %q: %w", resolvedPath, rootPath, err)
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return fmt.Errorf("acp: open root %q: %w", rootPath, err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("acp: close root %q: %w", rootPath, closeErr))
		}
	}()
	if parent := filepath.Dir(relative); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return fmt.Errorf("acp: create parent directories for %q: %w", resolvedPath, err)
		}
	}
	// WriteFile applies the mode only when it creates the file. Either name can identify a credential file.
	mode := os.FileMode(0o644)
	if fileutil.Sensitive(filepath.Clean(strings.TrimSpace(requestPath))) || fileutil.Sensitive(resolvedPath) {
		mode = 0o600
	}
	if err := root.WriteFile(relative, content, mode); err != nil {
		return fmt.Errorf("acp: write %q: %w", resolvedPath, err)
	}
	return nil
}

func (h *localToolHost) ResolvePath(path string) (string, error) {
	return h.permissions.resolvePath(path)
}

func (h *localToolHost) Authorize(op PermissionOperation) error {
	return h.permissions.authorize(op)
}

func (h *localToolHost) PermissionDecisionSource(
	req acpsdk.RequestPermissionRequest,
) (PermissionDecision, bool, string) {
	return h.permissions.permissionDecisionSource(req)
}

func (h *localToolHost) DaemonPermissionDecisionSource(
	req acpsdk.RequestPermissionRequest,
) (PermissionDecision, bool, string) {
	return h.permissions.daemonPermissionDecisionSource(req)
}

func (h *localToolHost) PermissionDecision(
	req acpsdk.RequestPermissionRequest,
) (PermissionDecision, bool) {
	return h.permissions.permissionDecision(req)
}

func (h *localToolHost) CreateTerminal(
	ctx context.Context,
	req acpsdk.CreateTerminalRequest,
) (acpsdk.CreateTerminalResponse, error) {
	return h.createTerminal(ctx, req, terminalOwnership{systemOwned: true})
}

func (h *localToolHost) createTerminal(
	ctx context.Context,
	req acpsdk.CreateTerminalRequest,
	ownership terminalOwnership,
) (acpsdk.CreateTerminalResponse, error) {
	if ctx == nil {
		return acpsdk.CreateTerminalResponse{}, errors.New("acp: create terminal context is required")
	}
	if err := h.Authorize(permissionCreateTerminal); err != nil {
		return acpsdk.CreateTerminalResponse{}, err
	}
	cwd := h.cwd
	if req.Cwd != nil {
		cwd = *req.Cwd
	}
	resolvedCwd, err := h.ResolvePath(cwd)
	if err != nil {
		return acpsdk.CreateTerminalResponse{}, err
	}
	return h.terminals.create(ctx, resolvedCwd, req, ownership)
}

func (h *localToolHost) KillTerminal(id string) error {
	return h.killTerminalWithContext(h.terminals.lifecycle, id)
}

func (h *localToolHost) killTerminalWithContext(ctx context.Context, id string) error {
	if err := h.Authorize(permissionCloseTerminal); err != nil {
		return err
	}
	return h.terminals.kill(ctx, id)
}

func (h *localToolHost) TerminalOutput(id string) (string, error) {
	output, _, _, err := h.terminalOutputStatusWithContext(h.terminals.lifecycle, id)
	return output, err
}

func (h *localToolHost) terminalOutputStatusWithContext(
	ctx context.Context,
	id string,
) (string, bool, *acpsdk.TerminalExitStatus, error) {
	return h.terminals.output(ctx, id)
}

func (h *localToolHost) WaitForTerminalExit(ctx context.Context, id string) (int, error) {
	exitStatus, err := h.waitForTerminalExitStatus(ctx, id)
	if err != nil {
		return 0, err
	}
	if exitStatus == nil {
		return 1, fmt.Errorf("acp: terminal %q exited without an exit code", id)
	}
	if exitStatus.ExitCode == nil {
		if exitStatus.Signal != nil && strings.TrimSpace(*exitStatus.Signal) != "" {
			return 1, fmt.Errorf("acp: terminal %q exited due to signal: %s", id, strings.TrimSpace(*exitStatus.Signal))
		}
		return 1, fmt.Errorf("acp: terminal %q exited without an exit code", id)
	}
	if uint64(*exitStatus.ExitCode) > uint64(math.MaxInt) {
		return 1, fmt.Errorf("acp: terminal exit code %d exceeds the host integer range", *exitStatus.ExitCode)
	}
	return int(*exitStatus.ExitCode), nil
}

func (h *localToolHost) waitForTerminalExitStatus(
	ctx context.Context,
	id string,
) (*acpsdk.TerminalExitStatus, error) {
	return h.terminals.wait(ctx, id)
}

func (h *localToolHost) ReleaseTerminal(id string) error {
	return h.releaseTerminalWithContext(h.terminals.lifecycle, id)
}

func (h *localToolHost) releaseTerminalWithContext(ctx context.Context, id string) error {
	return h.terminals.releaseWithContext(ctx, id)
}

func (h *localToolHost) Close() {
	if h == nil || h.terminals == nil {
		return
	}
	h.terminals.closeAll()
}
