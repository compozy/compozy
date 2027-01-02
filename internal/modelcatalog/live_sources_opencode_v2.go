package modelcatalog

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/subprocess"
)

const (
	openCodeV2ServerUsername      = "opencode"
	openCodeV2ShutdownGrace       = 3 * time.Second
	openCodeV2KillWait            = 5 * time.Second
	openCodeV2StderrLimit         = 64 << 10
	openCodeV2PipeDrainTimeout    = time.Second
	openCodeV2RedactedPlaceholder = "[REDACTED]"
)

var (
	errOpenCodeV2InvalidURL = errors.New("model catalog: OpenCode v2 server reported an invalid URL")
	errOpenCodeV2MissingURL = errors.New("model catalog: OpenCode v2 server did not report a loopback URL")
)

// OpenCodeV2Probe reads the settled model payload advertised by a disposable OpenCode v2 server.
type OpenCodeV2Probe interface {
	FetchModels(context.Context, OpenCodeV2ProbeRequest) (string, error)
}

// OpenCodeV2ProbeRequest carries the resolved OpenCode v2 discovery invocation.
type OpenCodeV2ProbeRequest struct {
	ProviderID string
	Executable string
	Args       []string
	Cwd        string
	Env        []string
	Timeout    time.Duration
}

// StdioOpenCodeV2Probe owns the disposable `serve --stdio --port 0` server and loopback HTTP session.
// Zero-valued operational budgets fall back to package defaults.
type StdioOpenCodeV2Probe struct {
	ShutdownGrace      time.Duration
	KillWait           time.Duration
	StderrLimit        int
	PipeDrainTimeout   time.Duration
	PluginPollInterval time.Duration
}

type openCodeV2Options struct {
	shutdownGrace      time.Duration
	killWait           time.Duration
	stderrLimit        int
	pipeDrainTimeout   time.Duration
	pluginPollInterval time.Duration
}

func (p StdioOpenCodeV2Probe) options() openCodeV2Options {
	opts := openCodeV2Options{
		shutdownGrace:      p.ShutdownGrace,
		killWait:           p.KillWait,
		stderrLimit:        p.StderrLimit,
		pipeDrainTimeout:   p.PipeDrainTimeout,
		pluginPollInterval: p.PluginPollInterval,
	}
	if opts.shutdownGrace <= 0 {
		opts.shutdownGrace = openCodeV2ShutdownGrace
	}
	if opts.killWait <= 0 {
		opts.killWait = openCodeV2KillWait
	}
	if opts.stderrLimit <= 0 {
		opts.stderrLimit = openCodeV2StderrLimit
	}
	if opts.pipeDrainTimeout <= 0 {
		opts.pipeDrainTimeout = openCodeV2PipeDrainTimeout
	}
	if opts.pluginPollInterval <= 0 {
		opts.pluginPollInterval = openCodeV2PluginPollInterval
	}
	return opts
}

var _ OpenCodeV2Probe = StdioOpenCodeV2Probe{}

// FetchModels launches the resolved OpenCode server, waits for plugin settlement, and reads /api/model once.
func (p StdioOpenCodeV2Probe) FetchModels(ctx context.Context, req OpenCodeV2ProbeRequest) (string, error) {
	if ctx == nil {
		return "", errors.New("model catalog: OpenCode v2 probe context is required")
	}
	if strings.TrimSpace(req.Executable) == "" {
		return "", errors.New("model catalog: OpenCode v2 server executable is required")
	}
	opts := p.options()
	timeout := req.Timeout
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	} else if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
	}
	if timeout < 0 {
		timeout = 0
	}
	if err := openCodeV2ContextError(ctx, timeout); err != nil {
		return "", err
	}
	password, err := openCodeV2Password()
	if err != nil {
		return "", fmt.Errorf("model catalog: start OpenCode v2 server: %w", err)
	}
	server, err := startOpenCodeV2Server(ctx, req, password, opts)
	if err != nil {
		return "", err
	}
	payload, probeErr := fetchOpenCodeV2Models(ctx, server, req, timeout, password, opts)
	cleanupErr := server.cleanup(ctx, opts)
	if errors.Is(probeErr, errOpenCodeV2MissingURL) {
		message := errOpenCodeV2MissingURL.Error()
		if detail := openCodeV2RedactDetail(
			firstNonEmptyLine(server.stderrBuf.String()),
			password,
			req.Env,
		); detail != "" {
			message += ": " + detail
		}
		probeErr = errors.New(message)
	}
	if cleanupErr != nil {
		if probeErr == nil {
			probeErr = fmt.Errorf("model catalog: OpenCode v2 server cleanup failed: %w", cleanupErr)
		} else {
			probeErr = errors.Join(probeErr, cleanupErr)
		}
	}
	if probeErr != nil {
		return "", probeErr
	}
	return payload, nil
}

type openCodeV2Handshake struct {
	baseURL string
	invalid bool
}

type openCodeV2Server struct {
	cmd        *exec.Cmd
	stdin      *os.File
	stdout     *os.File
	stderr     *os.File
	stderrBuf  *boundedBuffer
	waitDone   <-chan struct{}
	waitErr    error
	stdoutDone <-chan error
	stderrDone <-chan error
	handshake  <-chan openCodeV2Handshake
}

type boundedBuffer struct {
	limit int
	buf   bytes.Buffer
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	total := len(p)
	if remaining := b.limit - b.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		if _, err := b.buf.Write(p); err != nil {
			return 0, err
		}
	}
	return total, nil
}

func (b *boundedBuffer) String() string {
	return b.buf.String()
}

type openCodeV2Pipes struct {
	stdinR, stdinW   *os.File
	stdoutR, stdoutW *os.File
	stderrR, stderrW *os.File
}

func (p openCodeV2Pipes) all() []*os.File {
	return []*os.File{p.stdinR, p.stdinW, p.stdoutR, p.stdoutW, p.stderrR, p.stderrW}
}

func openOpenCodeV2Pipes() (openCodeV2Pipes, error) {
	var pipes openCodeV2Pipes
	var err error
	if pipes.stdinR, pipes.stdinW, err = os.Pipe(); err != nil {
		return openCodeV2Pipes{}, fmt.Errorf("model catalog: start OpenCode v2 server: %w", err)
	}
	if pipes.stdoutR, pipes.stdoutW, err = os.Pipe(); err != nil {
		return openCodeV2Pipes{}, openCodeV2StartFailure(err, pipes.all())
	}
	if pipes.stderrR, pipes.stderrW, err = os.Pipe(); err != nil {
		return openCodeV2Pipes{}, openCodeV2StartFailure(err, pipes.all())
	}
	return pipes, nil
}

func startOpenCodeV2Readers(
	stdoutR *os.File,
	stderrR *os.File,
	stderrBuf *boundedBuffer,
) (<-chan openCodeV2Handshake, <-chan error, <-chan error) {
	handshakeCh := make(chan openCodeV2Handshake, 1)
	stdoutDoneCh := make(chan error, 1)
	stderrDoneCh := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdoutR)
		scanner.Buffer(make([]byte, 64*1024), maxLiveDiscoveryPayloadSize)
		found := false
		for scanner.Scan() {
			if found {
				continue
			}
			baseURL, valid, present := openCodeV2ParseHandshakeLine(scanner.Bytes())
			if !present {
				continue
			}
			found = true
			handshakeCh <- openCodeV2Handshake{baseURL: baseURL, invalid: !valid}
		}
		if !found {
			handshakeCh <- openCodeV2Handshake{}
		}
		stdoutDoneCh <- scanner.Err()
	}()
	go func() {
		_, copyErr := io.Copy(stderrBuf, stderrR)
		stderrDoneCh <- copyErr
	}()
	return handshakeCh, stdoutDoneCh, stderrDoneCh
}

func startOpenCodeV2Server(
	ctx context.Context,
	req OpenCodeV2ProbeRequest,
	password string,
	opts openCodeV2Options,
) (*openCodeV2Server, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("model catalog: start OpenCode v2 server: %w", err)
	}
	pipes, err := openOpenCodeV2Pipes()
	if err != nil {
		return nil, err
	}
	args := append(slices.Clone(req.Args), "serve", "--stdio", "--port", "0")
	// Construct the command directly so the resolved executable is never re-searched on PATH.
	// #nosec G204 -- discovery launches the exact resolved OpenCode executable selected by provider config.
	cmd := &exec.Cmd{
		Path:   req.Executable,
		Args:   append([]string{req.Executable}, args...),
		Dir:    req.Cwd,
		Env:    openCodeV2ProbeEnv(req.Env, password),
		Stdin:  pipes.stdinR,
		Stdout: pipes.stdoutW,
		Stderr: pipes.stderrW,
	}
	procutil.ConfigureCommandProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, openCodeV2StartFailure(err, pipes.all())
	}
	rollback := func(cause error) (*openCodeV2Server, error) {
		killErr := procutil.KillCommandProcessGroupAndWait(cmd, opts.killWait)
		waitErr := cmd.Wait()
		return nil, openCodeV2StartFailure(cause, pipes.all(), killErr, waitErr)
	}
	if err := closeOpenCodeV2Files(pipes.stdinR, pipes.stdoutW, pipes.stderrW); err != nil {
		return rollback(err)
	}
	if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
		return rollback(err)
	}
	waitDoneCh := make(chan struct{})
	stderrBuf := &boundedBuffer{limit: opts.stderrLimit}
	handshakeCh, stdoutDoneCh, stderrDoneCh := startOpenCodeV2Readers(pipes.stdoutR, pipes.stderrR, stderrBuf)
	server := &openCodeV2Server{
		cmd:        cmd,
		stdin:      pipes.stdinW,
		stdout:     pipes.stdoutR,
		stderr:     pipes.stderrR,
		stderrBuf:  stderrBuf,
		waitDone:   waitDoneCh,
		stdoutDone: stdoutDoneCh,
		stderrDone: stderrDoneCh,
		handshake:  handshakeCh,
	}
	go func() {
		server.waitErr = cmd.Wait()
		close(waitDoneCh)
	}()
	return server, nil
}

func openCodeV2StartFailure(cause error, files []*os.File, extra ...error) error {
	errs := append([]error{cause}, extra...)
	errs = append(errs, closeOpenCodeV2Files(files...))
	return fmt.Errorf("model catalog: start OpenCode v2 server: %w", errors.Join(errs...))
}

func fetchOpenCodeV2Models(
	ctx context.Context,
	server *openCodeV2Server,
	req OpenCodeV2ProbeRequest,
	timeout time.Duration,
	password string,
	opts openCodeV2Options,
) (string, error) {
	var handshake openCodeV2Handshake
	select {
	case <-ctx.Done():
		return "", openCodeV2ContextError(ctx, timeout)
	case handshake = <-server.handshake:
	case <-server.waitDone:
		select {
		case handshake = <-server.handshake:
		default:
			if err := openCodeV2ContextError(ctx, timeout); err != nil {
				return "", err
			}
			return "", errOpenCodeV2MissingURL
		}
	}
	if err := openCodeV2ContextError(ctx, timeout); err != nil {
		return "", err
	}
	if handshake.invalid {
		return "", errOpenCodeV2InvalidURL
	}
	if handshake.baseURL == "" {
		return "", errOpenCodeV2MissingURL
	}
	baseURL := handshake.baseURL
	client, transport := openCodeV2HTTPClient(timeout)
	defer transport.CloseIdleConnections()
	if err := openCodeV2WaitForPlugins(
		ctx, client, baseURL, req.Cwd, password, req.Env, timeout, opts.pluginPollInterval,
	); err != nil {
		return "", err
	}
	return openCodeV2FetchModel(ctx, client, baseURL, req.Cwd, password, req.Env, timeout)
}

func openCodeV2ContextError(ctx context.Context, timeout time.Duration) error {
	err := ctx.Err()
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("model catalog: OpenCode v2 discovery canceled: %w", err)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("model catalog: OpenCode v2 discovery timed out after %s: %w", timeout, err)
	default:
		return fmt.Errorf("model catalog: OpenCode v2 discovery failed: %w", err)
	}
}

func openCodeV2Password() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func openCodeV2ProbeEnv(env []string, password string) []string {
	effective := subprocess.SetEnvValue(slices.Clone(env), "OPENCODE_SERVER_USERNAME", openCodeV2ServerUsername)
	return subprocess.SetEnvValue(effective, "OPENCODE_SERVER_PASSWORD", password)
}

func openCodeV2RedactDetail(detail string, password string, env []string) string {
	redacted := detail
	if password != "" {
		redacted = strings.ReplaceAll(redacted, password, openCodeV2RedactedPlaceholder)
	}
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || len(value) < 4 || !procutil.SensitiveEnvName(key) {
			continue
		}
		redacted = strings.ReplaceAll(redacted, value, openCodeV2RedactedPlaceholder)
	}
	return RedactString(redacted)
}
