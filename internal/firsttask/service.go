package firsttask

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const runRunning = "running"

var (
	ErrInvalid     = errors.New("invalid_first_task")
	ErrPreview     = errors.New("first_task_preview_changed")
	ErrActive      = errors.New("first_task_running")
	ErrNotFound    = errors.New("first_task_not_found")
	ErrUnsupported = errors.New("read_only_unsupported")
	ErrUnavailable = errors.New("first_task_unavailable")
)

type Scope struct {
	Profile, ProfileName, Workspace, Root string
	Agent                                 config.ResolvedAgent
}

type StartRequest struct {
	Workspace string `json:"workspace"`
	TaskID    string `json:"task_id"`
	PreviewID string `json:"preview_id"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	Input     string `json:"input,omitempty"`
	Locale    string `json:"locale,omitempty"`
	Key       string `json:"idempotency_key"`
}

type Run struct {
	Reads       []string `json:"reads"`
	ID          string   `json:"id"`
	Profile     string   `json:"profile_id"`
	Workspace   string   `json:"workspace_id"`
	TaskID      string   `json:"task_id"`
	Provider    string   `json:"provider"`
	Model       string   `json:"model"`
	State       string   `json:"state"`
	Result      string   `json:"result,omitempty"`
	FailureCode string   `json:"failure_code,omitempty"`
}

type Store interface {
	Find(context.Context, string, string, string) (Run, error)
	Insert(context.Context, *Run, string) error
	Get(context.Context, string, string, string) (Run, error)
	Finish(context.Context, *Run) error
	Interrupt(context.Context) error
}

type Runner interface {
	RunFirstTask(
		context.Context, string, string, *config.ResolvedAgent, *acp.FirstTaskScope, string, func() error,
	) (string, error)
}

type Service struct {
	Store       Store
	runner      Runner
	suggestions Suggestions
	mu          sync.Mutex
	active      map[string]*execution
	closed      bool
}

type execution struct {
	cancel   context.CancelCauseFunc
	admitted chan struct{}
	done     chan struct{}
}

func New(db Store, runner Runner, suggestions Suggestions) *Service {
	return &Service{Store: db, runner: runner, suggestions: suggestions, active: make(map[string]*execution)}
}

func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	pending := make([]<-chan struct{}, 0, len(s.active))
	for _, job := range s.active {
		job.cancel(ErrUnavailable)
		pending = append(pending, job.done)
	}
	s.mu.Unlock()
	for _, done := range pending {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
		}
	}
	return nil
}

func (s *Service) Start(ctx context.Context, scope *Scope, req *StartRequest) (Run, error) {
	if strings.TrimSpace(req.Key) == "" || len(req.Key) > 256 || scope.Profile == "" {
		return Run{}, ErrInvalid
	}
	task, ok := lookup(req.TaskID)
	user := strings.TrimSpace(req.Workspace) == workspaceaccess.UserSelector
	if !ok || user != (scope.Workspace == "") || user && task.goal == goalProject {
		return Run{}, ErrInvalid
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return Run{}, ErrUnavailable
	}
	if current := s.active[scope.Profile]; current != nil {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return Run{}, ctx.Err()
		case <-current.admitted:
		}
		run, err := s.Store.Find(ctx, scope.Profile, scope.Workspace, req.Key)
		if errors.Is(err, ErrNotFound) {
			return Run{}, ErrActive
		}
		return run, err
	}
	lifetime, stop := context.WithCancelCause(context.WithoutCancel(ctx))
	job := &execution{cancel: stop, admitted: make(chan struct{}), done: make(chan struct{})}
	s.active[scope.Profile] = job
	result := make(chan admission, 1)
	go func() {
		defer func() {
			stop(nil)
			s.mu.Lock()
			delete(s.active, scope.Profile)
			close(job.done)
			s.mu.Unlock()
		}()
		runCtx, cancel := context.WithTimeout(lifetime, 3*time.Minute)
		defer cancel()
		s.execute(runCtx, scope, req, task, func(a admission) {
			result <- a
			close(job.admitted)
		})
	}()
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		return Run{}, ctx.Err()
	case a := <-result:
		if a.err != nil || a.run.State != runRunning {
			<-job.done
		}
		return a.run, a.err
	}
}

type admission struct {
	run Run
	err error
}

func lookup(id string) (entry, bool) {
	for _, e := range entries {
		if e.id == id {
			return e, true
		}
	}
	return entry{}, false
}

func (s *Service) execute(
	ctx context.Context, scope *Scope, req *StartRequest, task entry, reply func(admission),
) {
	existing, err := s.Store.Find(ctx, scope.Profile, scope.Workspace, req.Key)
	if !errors.Is(err, ErrNotFound) {
		reply(admission{existing, err})
		return
	}
	reads := &acp.FirstTaskScope{Paths: []string{}}
	var notice string
	prompt, err := task.input(ctx, scope, req, reads, &notice)
	if err != nil {
		reply(admission{err: err})
		return
	}
	id, err := store.NewID("first")
	if err != nil {
		reply(admission{err: err})
		return
	}
	run := Run{Reads: reads.Paths, ID: id, Profile: scope.Profile, Workspace: scope.Workspace, TaskID: req.TaskID,
		Provider: scope.Agent.Provider, Model: scope.Agent.Model, State: runRunning}
	admitted := false
	text, err := s.runner.RunFirstTask(ctx, scope.Profile, scope.Workspace, &scope.Agent, reads, prompt, func() error {
		if err := s.Store.Insert(ctx, &run, req.Key); err != nil {
			return err
		}
		admitted = true
		reply(admission{run: run})
		return nil
	})
	if !admitted {
		if errors.Is(err, acp.ErrTriageUnsupported) {
			err = ErrUnsupported
		}
		if err == nil {
			err = ErrUnavailable
		}
		reply(admission{err: err})
		return
	}
	text = strings.TrimSpace(text)
	if text != "" && notice != "" {
		text = notice + "\n\n" + text
	}
	switch {
	case errors.Is(context.Cause(ctx), ErrUnavailable):
		run.State, run.FailureCode = "interrupted", "interrupted"
	case errors.Is(ctx.Err(), context.Canceled):
		run.State = "canceled"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		run.State, run.FailureCode = "failed", "timeout"
	case err != nil || text == "" || len(text) > 64<<10:
		run.State, run.FailureCode = "failed", "invalid_result"
	default:
		run.State, run.Result = "done", text
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.Store.Finish(finish, &run); err != nil {
		slog.ErrorContext(finish, "Cannot save the first task result", "run_id", id, "error", err)
	}
}

func (s *Service) Cancel(ctx context.Context, profile, workspace, id string) (Run, error) {
	s.mu.Lock()
	job := s.active[profile]
	s.mu.Unlock()
	run, err := s.Store.Get(ctx, profile, workspace, id)
	if err != nil || run.State != runRunning {
		return run, err
	}
	if job == nil {
		return Run{}, ErrUnavailable
	}
	job.cancel(context.Canceled)
	select {
	case <-ctx.Done():
		return Run{}, ctx.Err()
	case <-job.done:
		return s.Store.Get(ctx, profile, workspace, id)
	}
}
