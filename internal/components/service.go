package components

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcriptblock"
)

type Store interface {
	ClaimComponent(context.Context, string, store.ComponentRecord) (store.ComponentRecord, bool, error)
	FinalizeComponent(context.Context, string, store.ComponentRecord) error
}

type Renderer interface {
	RenderComponentSnapshot(
		context.Context, extensionpkg.InstanceKey, extensionpkg.ComponentRenderRequest,
	) (extensionpkg.ComponentRenderSnapshot, error)
}

type renderKey struct{ sessionID, dedupeKey string }

// Service owns detached renders and keeps one in flight per session and dedupe key.
type Service struct {
	ctx        context.Context
	cancel     context.CancelFunc
	lifetimeID string
	store      Store
	renderer   func() Renderer
	logger     *slog.Logger
	actions    func() ActionDependencies
	liveViews  func() LiveViews
	metrics    componentMetrics

	mu       sync.Mutex
	inFlight map[renderKey]*resolveFlight
	closing  bool
	drained  chan struct{}
}

var _ mcp.ComponentRenderer = (*Service)(nil)

type Option func(*Service)

func WithActions(dependencies func() ActionDependencies) Option {
	return func(s *Service) { s.actions = dependencies }
}

func NewService(
	ctx context.Context,
	lifetimeID string,
	storage Store,
	renderer func() Renderer,
	logger *slog.Logger,
	opts ...Option,
) *Service {
	lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
	service := &Service{
		ctx:        lifetime,
		cancel:     cancel,
		lifetimeID: lifetimeID,
		store:      storage,
		renderer:   renderer,
		logger: cmp.Or(
			logger,
			slog.Default(),
		),
		inFlight: make(map[renderKey]*resolveFlight),
		drained:  make(chan struct{}),
	}
	for _, opt := range opts {
		opt(service)
	}
	return service
}

func (s *Service) RenderForTool(_ context.Context, req mcp.ToolComponentRequest) {
	dedupeKey := "hosted:" + req.HostedCallID
	if req.ToolCallID != "" {
		dedupeKey = "tool:" + req.ToolCallID
	}
	key := renderKey{sessionID: req.SessionID, dedupeKey: dedupeKey}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, running := s.inFlight[key]; running || s.closing {
		return
	}
	s.inFlight[key] = nil
	go func() {
		defer s.finish(key)
		if err := s.renderForTool(req, dedupeKey); err != nil && !errors.Is(err, context.Canceled) &&
			!errors.Is(err, store.ErrComponentClaimLost) {
			s.logger.WarnContext(s.ctx, "component snapshot could not be saved",
				"session_id", req.SessionID, "workspace_id", req.WorkspaceID, "tool_id", req.ToolID, "error", err)
		}
	}()
}

func (s *Service) finish(key renderKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.inFlight, key)
	if s.closing && len(s.inFlight) == 0 {
		close(s.drained)
	}
}

func (s *Service) Shutdown(ctx context.Context) error {
	if views, err := s.liveViewService(); err == nil {
		return errors.Join(views.CloseTranscriptViews(ctx, ""), s.shutdownRenders(ctx))
	}
	return s.shutdownRenders(ctx)
}

func (s *Service) shutdownRenders(ctx context.Context) error {
	s.mu.Lock()
	if !s.closing {
		s.closing = true
		if len(s.inFlight) == 0 {
			close(s.drained)
		}
	}
	s.mu.Unlock()

	defer s.cancel()
	select {
	case <-s.drained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) renderForTool(req mcp.ToolComponentRequest, dedupeKey string) error {
	props := bytes.TrimSpace(req.Structured)
	if len(props) == 0 || bytes.Equal(props, []byte("null")) {
		props = json.RawMessage("{}")
	}
	invalidProps := len(props) > transcriptblock.MaxPropsSize || !json.Valid(props) || props[0] != '{'
	if invalidProps {
		props = json.RawMessage("{}")
	}
	binding := req.Binding
	record, inserted, err := s.store.ClaimComponent(s.ctx, req.SessionID, store.ComponentRecord{
		BlockID: "cb_" + ulid.Make().String(), DedupeKey: dedupeKey, Origin: transcriptblock.OriginTool,
		ComponentID: extensionpkg.QualifiedComponentID(binding.Extension, binding.Component),
		Title:       binding.Title, Extension: binding.Extension, ExtensionVersion: binding.ExtensionVersion,
		ToolCallID: req.ToolCallID, HostedCallID: req.HostedCallID, TurnID: req.TurnID,
		ClaimOwner: s.lifetimeID, Live: binding.Live, Props: props,
	})
	if err != nil || (!inserted && record.Status != store.ComponentPending) {
		return err
	}

	record.Status = store.ComponentError
	switch {
	case !inserted:
		// This worker owns the only in-flight slot, so a pre-existing pending row has no renderer.
		record.ErrorCode = store.ComponentRenderInterrupted
	case invalidProps:
		record.ErrorCode = extensionpkg.ErrComponentPropsInvalid.Error()
	default:
		record.ErrorCode = s.renderSnapshot(
			extensionpkg.ProfileInstanceKey(binding.Extension, req.ProfileID, req.WorkspaceID),
			extensionpkg.ComponentRenderRequest{
				Component: binding.Component, Props: props,
				Context: extensionpkg.ComponentContext{
					SessionID: req.SessionID, Workspace: req.WorkspaceID, Origin: transcriptblock.OriginTool,
					ToolCallID: req.ToolCallID,
				},
			},
			&record,
		)
		if record.ErrorCode == "" {
			record.Status = store.ComponentOK
		}
	}
	return s.store.FinalizeComponent(s.ctx, req.SessionID, record)
}

func (s *Service) renderSnapshot(
	key extensionpkg.InstanceKey, req extensionpkg.ComponentRenderRequest, record *store.ComponentRecord,
) (errorCode string) {
	start := time.Now()
	defer func() { s.recordRender(key, req.Context, record, errorCode, time.Since(start)) }()

	unavailable := extensionpkg.ErrComponentExtensionUnavailable.Error()
	renderer := s.renderer()
	if renderer == nil {
		return unavailable
	}
	snapshot, err := renderer.RenderComponentSnapshot(s.ctx, key, req)
	if snapshot.ExtensionVersion != "" {
		record.ExtensionVersion, record.Title, record.Live = snapshot.ExtensionVersion, snapshot.Title, snapshot.Live
	}
	if err != nil {
		if _, ok := errors.AsType[*transcriptblock.ValidationError](err); ok {
			return transcriptblock.InvalidCode
		}
		for _, code := range []error{
			extensionpkg.ErrComponentRenderTimeout,
			extensionpkg.ErrComponentUnknown,
			extensionpkg.ErrComponentPropsInvalid,
			extensionpkg.ErrComponentExtensionInactive,
		} {
			if errors.Is(err, code) {
				return code.Error()
			}
		}
		return unavailable
	}
	snapshot.Block.Footer = "From " + extensionDisplayName(key.Name)
	raw, err := jsonv2.Marshal(snapshot.Block, json.DefaultOptionsV1())
	if err != nil || len(raw) > transcriptblock.MaxBlockSize {
		return transcriptblock.InvalidCode
	}
	record.Block = raw
	return ""
}

func extensionDisplayName(name string) string {
	first, size := utf8.DecodeRuneInString(name)
	return strings.TrimSpace(string(unicode.ToUpper(first)) + name[size:])
}
