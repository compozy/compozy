package terminal

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/credential"
	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
)

// CredentialLeaser resolves field references against one source revision before it claims a grant.
type CredentialLeaser interface {
	ResolveUse(
		context.Context,
		credential.Caller,
		credential.Destination,
		[]credential.FieldBinding,
	) (credential.Use, []credential.Field, credential.Prompt, error)
	Lease(context.Context, credential.Use) (credential.Lease, error)
}

// WithCredentialLeaser enables delivery from the daemon's credential service.
func WithCredentialLeaser(leaser CredentialLeaser) Option {
	return func(service *Service) error {
		if leaser == nil {
			return errors.New("terminal: credential service is required")
		}
		service.mu.Lock()
		defer service.mu.Unlock()
		if service.closing {
			return ErrShuttingDown
		}
		if service.credentialCtx == nil {
			service.credentialCtx, service.cancelCredentials = context.WithCancel(context.Background())
		}
		service.credentials = leaser
		return nil
	}
}

// WaitCredentialDeliveries joins receipts after Shutdown has stopped admission.
// The next boot settles a receipt that is still open when ctx ends.
func (m *Service) WaitCredentialDeliveries(ctx context.Context) error {
	m.mu.RLock()
	idle := m.credentialsIdle
	m.mu.RUnlock()
	if idle == nil {
		return nil
	}
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("terminal: wait for credential deliveries: %w", ctx.Err())
	}
}

func (m *Service) retainCredentialUseLocked() {
	if m.credentialUses == 0 {
		m.credentialsIdle = make(chan struct{})
	}
	m.credentialUses++
}

func (m *Service) releaseCredentialUse() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.credentialUses--
	if m.credentialUses == 0 {
		close(m.credentialsIdle)
		m.credentialsIdle = nil
	}
}

type credentialDelivery struct {
	release   func()
	request   context.Context
	lifecycle context.Context
	lease     credential.Lease
	filter    *credentialFilter
	added     []string
	receipt   credential.Receipt
	input     credential.Secret
	values    []credential.BoundSecret
}

func (m *Service) beginDelivery(
	ctx context.Context,
	actor Actor,
	workspace string,
	id ID,
	destination credential.Destination,
	input InputRequestID,
	fields []credential.FieldBinding,
	filter *credentialFilter,
) (*credentialDelivery, error) {
	if !validRunActor(actor) && !(actor.relaunch && actor.Kind == ActorKindAgent && actor.SessionID != "") {
		return nil, credential.ErrSessionRequired
	}
	m.mu.Lock()
	leaser, lifecycle := m.credentials, m.credentialCtx
	if m.closing || leaser == nil {
		m.mu.Unlock()
		return nil, credential.ErrSourceUnavailable
	}
	m.retainCredentialUseLocked()
	m.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(lifecycle, cancel)
	release := func() {
		stop()
		cancel()
		m.releaseCredentialUse()
	}
	transferred := false
	defer func() {
		if !transferred {
			release()
		}
	}()
	caller := credential.Caller{SessionID: actor.SessionID, ProfileID: actor.ProfileID, WorkspaceID: workspace}
	use, _, _, err := leaser.ResolveUse(ctx, caller, destination, fields)
	if err != nil {
		return nil, err
	}
	if use.SessionID != caller.SessionID {
		return nil, credential.ErrSessionRequired
	}
	if use.Input != string(input) || use.Terminal != destination.TerminalID {
		return nil, credential.ErrPromptMissing
	}
	lease, err := leaser.Lease(ctx, use)
	if err != nil {
		return nil, err
	}
	d := &credentialDelivery{
		lease:   lease,
		filter:  filter,
		receipt: credential.Receipt{TerminalID: string(id), Outcome: credential.NotStarted},
	}
	if err := d.start(ctx, fields); err != nil {
		d.finish(ctx, m, credential.ErrorCode(err))
		return nil, err
	}
	d.release, d.request, d.lifecycle = release, ctx, lifecycle
	transferred = true
	return d, nil
}

func (d *credentialDelivery) start(ctx context.Context, fields []credential.FieldBinding) error {
	initial := slices.Clone(d.lease.Values())
	if len(initial) != len(fields) {
		return credential.ErrBindingInvalid
	}
	var err error
	d.added, err = d.filter.reserve(initial)
	if err != nil {
		return err
	}
	if err := d.lease.Start(ctx); err != nil {
		return err
	}
	// Start can refresh one-time codes. Only the refreshed set reaches the child.
	d.values = d.lease.Values()
	values := d.values
	if !slices.Equal(values, initial) {
		d.filter.rollback(d.added)
		d.added, err = d.filter.reserve(values)
		if err != nil {
			return err
		}
	}
	if len(values) != len(fields) {
		return credential.ErrBindingInvalid
	}
	remaining := slices.Clone(fields)
	for _, v := range values {
		b := v.Binding
		i := slices.IndexFunc(remaining, func(f credential.FieldBinding) bool {
			return credentialName(f.Env) == credentialName(b.Env) && f.Stdin == b.Stdin && f.Prompt == b.Prompt
		})
		if i < 0 {
			return credential.ErrBindingInvalid
		}
		remaining = slices.Delete(remaining, i, i+1)
		if b.Stdin || b.Prompt {
			d.input = v.Value
		}
	}
	return nil
}

func (d *credentialDelivery) finish(ctx context.Context, m *Service, code string) {
	if d.release != nil {
		defer d.release()
	}
	if d.receipt.Outcome == credential.NotStarted {
		d.filter.rollback(d.added)
	}
	d.receipt.ErrorCode = code
	cleanup, cancel := boundedCleanupContext(ctx, defaultJournalShutdownTimeout)
	defer cancel()
	if err := d.lease.Finish(cleanup, d.receipt); err != nil {
		// The service retains the receipt for retry. Never suggest that a delivered operation can run again.
		m.logger.Warn(
			"terminal: cannot save credential receipt",
			"terminal_id",
			d.receipt.TerminalID,
			"code",
			credential.ErrorCode(err),
		)
	}
}

func credentialName(name string) string {
	if caseInsensitiveEnvironment {
		return strings.ToUpper(name)
	}
	return name
}

var credentialEnvironmentName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")

func validateCredentialBindings(request ExecRequest) error {
	if len(request.Credentials) == 0 || len(request.Credentials) > 8 {
		return credential.ErrBindingInvalid
	}
	used := make(map[string]bool)
	for k := range request.Env {
		used[credentialName(k)] = true
	}
	for _, b := range request.Credentials {
		if strings.TrimSpace(string(b.Ref)) == "" {
			return credential.ErrRefInvalid
		}
		name := credentialName(b.Env)
		if b.Prompt || b.Stdin != (name == "") || (b.Stdin && request.Visible) || used[name] ||
			(!b.Stdin && !credentialEnvironmentName.MatchString(name)) {
			return credential.ErrBindingInvalid
		}
		switch name {
		case "PATH", homeEnv, "SHELL", "BROWSER":
			return credential.ErrBindingInvalid
		}
		if strings.HasPrefix(name, "LD_") || strings.HasPrefix(name, "DYLD_") || strings.HasPrefix(name, "COMPOZY_") {
			return credential.ErrBindingInvalid
		}
		used[name] = true
	}
	return nil
}

func (m *Service) prepareCredentials(
	ctx context.Context,
	request ExecRequest,
	id ID,
	spec *ProcSpec,
) (*credentialDelivery, error) {
	if request.Credentials == nil {
		return nil, nil
	}
	if err := validateCredentialBindings(request); err != nil {
		return nil, err
	}
	cwd, err := filepath.EvalSymlinks(spec.Cwd)
	if err != nil {
		return nil, err
	}
	spec.Cwd = cwd
	destination := credential.Destination{
		Command: &credential.Command{
			Command: spec.Argv[0],
			Args:    request.Args,
			Cwd:     cwd,
			Env:     request.Env,
			Visible: request.Visible,
		},
	}
	d, err := m.beginDelivery(
		ctx,
		request.Actor,
		request.WS,
		id,
		destination,
		"",
		request.Credentials,
		&credentialFilter{},
	)
	if err != nil {
		return nil, err
	}
	for _, value := range d.values {
		if value.Binding.Stdin {
			spec.CredentialStdin = true
			continue
		}
		name := value.Binding.Env
		for key := range spec.Env {
			if credentialName(name) == credentialName(key) {
				delete(spec.Env, key)
			}
		}
		spec.Env[name] = value.Value.Reveal()
		spec.CredentialKeys = append(spec.CredentialKeys, name)
	}
	return d, nil
}

func (d *credentialDelivery) startFailure(ctx context.Context, m *Service, err error) {
	d.receipt.Outcome = credential.Unknown
	if fact, ok := errors.AsType[*terminalpty.StartError](err); ok {
		if fact.Started {
			d.receipt.Outcome = credential.Delivered
		} else {
			d.receipt.Outcome = credential.NotStarted
		}
	}
	d.finish(ctx, m, "terminal_start_failed")
	d.filter.close()
}

type credentialInputCloser interface{ CloseInput() error }

const credentialInputTimeout = 30 * time.Second

// The session owns this writer. waitProcess closes stdin and joins it before finalization.
func (s *session) startCredentialInput() <-chan struct{} {
	if s.stdin == nil {
		return nil
	}
	delivery := s.stdin
	s.stdin = nil
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer s.manager.releaseCredentialUse()
		if pipe, ok := s.proc.(credentialInputCloser); ok {
			expired := make(chan struct{})
			inputCtx, cancel := context.WithTimeout(delivery.lifecycle, credentialInputTimeout)
			defer cancel()
			stop := context.AfterFunc(inputCtx, func() {
				defer close(expired)
				s.closeCredentialInput(pipe)
			})
			data := []byte(delivery.input.Reveal() + "\n")
			err := writeAllInput(data, s.proc.Write)
			if !stop() {
				<-expired
			}
			if closeErr := pipe.CloseInput(); err == nil && closeErr == nil {
				return
			}
		}
		cleanup, cancel := boundedCleanupContext(s.ctx, defaultJournalShutdownTimeout)
		defer cancel()
		marker, ok := delivery.lease.(interface {
			MarkStdinIncomplete(context.Context, string) error
		})
		if !ok || marker.MarkStdinIncomplete(cleanup, delivery.receipt.TerminalID) != nil {
			s.manager.logger.Warn(
				"terminal: cannot record incomplete credential input",
				"terminal_id",
				delivery.receipt.TerminalID,
			)
		}
	}()
	return done
}

func (s *session) closeCredentialInput(pipe credentialInputCloser) {
	if err := pipe.CloseInput(); err != nil {
		s.manager.logger.Debug("terminal: cannot close credential input", "terminal_id", s.info.ID)
	}
}
