package execution

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/admission"
)

// Service owns Loop execution lifecycle transitions, lease fencing, recovery, terminal intents,
// coordinator lease heartbeating, and scoped execution reads.
type Service struct {
	deferredLeases         map[string]string
	store                  MutationStore
	reader                 Reader
	terminalCommands       TerminalCommandStore
	liveness               LoopRunLivenessReader
	sessionStopper         SessionStopper
	now                    func() time.Time
	hooks                  HookDispatcher
	logger                 *slog.Logger
	maxResultBytes         int64
	workspaceActiveRunCap  int
	coordinatorConcurrency int
	workAdmission          admission.Checker
	coordinatorPollMax     time.Duration
	coordinatorMu          sync.Mutex
	coordinatorSeq         uint64
	inFlightCoordinators   map[coordinatorEvaluationKey]inFlightCoordinator
}

type Option func(*Service)

func WithWorkspaceActiveRunCap(limit int) Option {
	return func(service *Service) { service.workspaceActiveRunCap = limit }
}

// WithCoordinatorConcurrency bounds active coordinators across independent Loop runs.
func WithCoordinatorConcurrency(limit int) Option {
	return func(service *Service) { service.coordinatorConcurrency = limit }
}

func WithWorkAdmissionChecker(checker admission.Checker) Option {
	return func(service *Service) { service.workAdmission = checker }
}

func WithStore(store MutationStore) Option {
	return func(service *Service) {
		service.store = store
		if reader, ok := store.(Reader); ok && service.reader == nil {
			service.reader = reader
		}
		if commands, ok := store.(TerminalCommandStore); ok && service.terminalCommands == nil {
			service.terminalCommands = commands
		}
		if liveness, ok := store.(LoopRunLivenessReader); ok && service.liveness == nil {
			service.liveness = liveness
		}
	}
}

func WithReader(reader Reader) Option {
	return func(service *Service) { service.reader = reader }
}

func WithSessionStopper(stopper SessionStopper) Option {
	return func(service *Service) { service.sessionStopper = stopper }
}

func WithClock(now func() time.Time) Option {
	return func(service *Service) { service.now = now }
}

func WithActionResultMaxBytes(limit int64) Option {
	return func(service *Service) { service.maxResultBytes = limit }
}

func WithHookDispatcher(hooks HookDispatcher) Option {
	return func(service *Service) { service.hooks = hooks }
}

func WithCoordinatorPollMax(interval time.Duration) Option {
	return func(service *Service) { service.coordinatorPollMax = interval }
}

func WithLogger(logger *slog.Logger) Option {
	return func(service *Service) {
		if logger != nil {
			service.logger = logger
		}
	}
}

func NewService(options ...Option) (*Service, error) {
	service := &Service{now: time.Now, logger: slog.Default(), coordinatorConcurrency: 1}
	for _, option := range options {
		if option != nil {
			option(service)
		}
	}
	if service.store == nil || service.now == nil {
		return nil, fmt.Errorf("%w: mutation store and clock are required", ErrValidation)
	}
	if service.coordinatorConcurrency < 1 {
		return nil, fmt.Errorf("%w: coordinator concurrency must be positive", ErrValidation)
	}
	if service.workspaceActiveRunCap < 0 {
		return nil, fmt.Errorf("%w: workspace active run cap must be nonnegative", ErrValidation)
	}
	if service.maxResultBytes < 0 || service.maxResultBytes > MaxActionResultBytes {
		return nil, fmt.Errorf(
			"%w: action result limit must be between zero and %d",
			ErrValidation,
			MaxActionResultBytes,
		)
	}
	if service.maxResultBytes == 0 {
		service.maxResultBytes = MaxActionResultBytes
	}
	return service, nil
}

// GetExecution loads one internal execution record by ID for coordinator and runtime callers.
func (s *Service) GetExecution(ctx context.Context, id string) (Execution, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Execution{}, fmt.Errorf("%w: execution id is required", ErrValidation)
	}
	return s.store.GetExecution(ctx, id)
}

// List returns one scoped, keyset-paginated page of Loop executions.
func (s *Service) List(ctx context.Context, query Query) (List, error) {
	if s.reader == nil {
		return List{}, fmt.Errorf("%w: execution reader is unavailable", ErrValidation)
	}
	normalized, _, err := query.Normalize()
	if err != nil {
		return List{}, err
	}
	return s.reader.ListLoopExecutions(ctx, normalized)
}

// Get returns one scoped Loop execution detail without raw claim tokens.
func (s *Service) Get(ctx context.Context, key Key) (Detail, error) {
	if s.reader == nil {
		return Detail{}, fmt.Errorf("%w: execution reader is unavailable", ErrValidation)
	}
	normalized, err := key.Normalize()
	if err != nil {
		return Detail{}, err
	}
	return s.reader.GetLoopExecution(ctx, normalized)
}

// ReadResult returns one bounded exact-byte base64 page from an execution result.
func (s *Service) ReadResult(ctx context.Context, key Key, offset, limit int64) (ResultPage, error) {
	if s.reader == nil {
		return ResultPage{}, fmt.Errorf("%w: execution reader is unavailable", ErrValidation)
	}
	normalized, err := key.Normalize()
	if err != nil {
		return ResultPage{}, err
	}
	if offset < 0 || limit < 0 || limit > MaxResultPageBytes {
		return ResultPage{}, ErrInvalidRange
	}
	return s.reader.ReadLoopExecutionResult(ctx, normalized, offset, limit)
}

// Summary returns daily counts of terminal worker and Goal-segment outcomes (coordinators excluded).
func (s *Service) Summary(ctx context.Context, query SummaryQuery) (Summary, error) {
	if s.reader == nil {
		return Summary{}, fmt.Errorf("%w: execution reader is unavailable", ErrValidation)
	}
	normalized, err := query.Normalize()
	if err != nil {
		return Summary{}, err
	}
	return s.reader.SummarizeLoopExecutions(ctx, normalized)
}

// BindSession attaches a session ID to a currently fenced execution lease.
func (s *Service) BindSession(ctx context.Context, fence Fence, sessionID string) error {
	fence, err := fence.Normalize()
	if err != nil {
		return err
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return fmt.Errorf("%w: session id is required", ErrValidation)
	}
	return s.store.WithExecutionMutation(ctx, "bind execution session", func(store mutationStore) error {
		current, err := store.ReadExecutionLease(ctx, fence.Key)
		if err != nil {
			return err
		}
		if err := current.requireFence(fence, s.now().UTC()); err != nil {
			return err
		}
		return store.BindExecutionSession(ctx, SessionBindingMutation{previous: current, sessionID: sessionID})
	})
}
