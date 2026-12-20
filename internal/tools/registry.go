package tools

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

// RegistryOption configures a runtime registry.
type RegistryOption func(*RuntimeRegistry)

// RuntimeRegistry indexes providers and produces scoped projections.
type RuntimeRegistry struct {
	checkInRecorder       CheckInRecorder
	providers             []Provider
	nativeBase            nativeBaseIndex
	descriptorMetadata    descriptorMetadataIndex
	validatedListings     validatedProviderListings
	indexCache            registryIndexCache
	evaluatorCache        registryEvaluatorCache
	policyCache           registryPolicyCache
	hostedCache           registryHostedCache
	nextIndexVersion      atomic.Uint64
	evaluator             PolicyEvaluator
	policyInputs          PolicyInputs
	policyResolver        PolicyInputResolver
	toolsets              ToolsetCatalog
	hooks                 HookRunner
	approvalBridge        ApprovalBridge
	callInputBinder       CallInputBinder
	callInputAuthorizer   CallInputAuthorizer
	callAdmission         func(Scope, ToolID) error
	computerForwarder     ComputerForwarder
	workspaceAccess       workspaceaccess.Policy
	workspaceIDResolver   WorkspaceIDResolver
	processor             ResultProcessor
	events                ToolEventSink
	projectionInvalidator func()
	callTracer            CallTracer
	projectionGeneration  ProjectionGenerationResolver
	defaultMaxResultBytes int64
	sensitiveFields       []string
	usePolicyInput        bool
}

var _ Registry = (*RuntimeRegistry)(nil)

// NewRegistry validates providers and returns a deterministic registry.
func NewRegistry(opts ...RegistryOption) (*RuntimeRegistry, error) {
	registry := &RuntimeRegistry{
		policyInputs:      DefaultPolicyInputs(),
		validatedListings: validatedProviderListings{capacity: defaultProjectionValidationCacheCapacity},
	}
	for _, opt := range opts {
		opt(registry)
	}
	for i, provider := range registry.providers {
		if err := ValidateProvider(provider); err != nil {
			return nil, wrapField(err, fmt.Sprintf("providers[%d]", i))
		}
	}
	slices.SortFunc(registry.providers, func(a Provider, b Provider) int {
		return strings.Compare(sourceKey(a.ID()), sourceKey(b.ID()))
	})
	registry.nativeBase = buildNativeBaseIndex(registry.providers)
	registry.nextIndexVersion.Store(1)
	return registry, nil
}

// WithProviders registers provider sources for indexing.
func WithProviders(providers ...Provider) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.providers = append(registry.providers, providers...)
	}
}

// WithPolicyEvaluator injects a custom evaluator for tests or composition roots.
func WithPolicyEvaluator(evaluator PolicyEvaluator) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.evaluator = evaluator
		registry.policyResolver = nil
		registry.usePolicyInput = false
	}
}

// WithPolicyInputs configures the default effective policy evaluator.
func WithPolicyInputs(inputs PolicyInputs, toolsets ToolsetCatalog) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.policyInputs = clonePolicyInputs(inputs)
		registry.policyResolver = NewStaticPolicyInputResolver(inputs)
		registry.toolsets = toolsets
		registry.usePolicyInput = true
	}
}

// WithPolicyInputResolver configures a scope-aware effective policy evaluator.
func WithPolicyInputResolver(resolver PolicyInputResolver, toolsets ToolsetCatalog) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.policyResolver = resolver
		registry.toolsets = toolsets
		registry.usePolicyInput = true
	}
}

// WithHookRunner wires registry-owned call hooks into dispatch.
func WithHookRunner(hooks HookRunner) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.hooks = hooks
	}
}

// WithApprovalBridge wires approval-required calls into a session permission path.
func WithApprovalBridge(bridge ApprovalBridge) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.approvalBridge = bridge
	}
}

// WithCallInputBinder wires trusted scope binding into every dispatched call.
func WithCallInputBinder(binder CallInputBinder) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.callInputBinder = binder
	}
}

// WithCallInputAuthorizer wires authorization of the final bound call input.
func WithCallInputAuthorizer(authorizer CallInputAuthorizer) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.callInputAuthorizer = authorizer
	}
}

func WithCallAdmission(check func(Scope, ToolID) error) RegistryOption {
	return func(r *RuntimeRegistry) { r.callAdmission = check }
}

// WithWorkspaceAccessPolicy wires workspace-envelope authorization into dispatch.
func WithWorkspaceAccessPolicy(policy workspaceaccess.Policy) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.workspaceAccess = policy
	}
}

// WithResultProcessor wires result redaction, offload, and budget enforcement.
func WithResultProcessor(processor ResultProcessor) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.processor = processor
	}
}

// WithDefaultMaxResultBytes sets the fallback result budget for silent descriptors.
func WithDefaultMaxResultBytes(maxBytes int64) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.defaultMaxResultBytes = maxBytes
	}
}

// WithSensitiveResultFields configures extra field names redacted from results.
func WithSensitiveResultFields(fields ...string) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.sensitiveFields = append(registry.sensitiveFields, fields...)
	}
}

// WithToolEventSink wires structured dispatch events into observability.
func WithToolEventSink(events ToolEventSink) RegistryOption {
	return func(registry *RuntimeRegistry) {
		registry.events = events
	}
}

// List returns an operator or session projection based on Scope.Operator.
func (r *RuntimeRegistry) List(ctx context.Context, scope Scope) ([]ToolView, error) {
	if scope.Operator {
		return r.OperatorProjection(ctx, scope)
	}
	return r.SessionProjection(ctx, scope)
}

// Search filters the scoped projection by descriptor text and provenance.
func (r *RuntimeRegistry) Search(ctx context.Context, scope Scope, q SearchQuery) ([]ToolView, error) {
	views, err := r.List(ctx, scope)
	if err != nil {
		return nil, err
	}
	return rankedToolViews(views, q), nil
}

// Get returns one tool from the scoped projection.
func (r *RuntimeRegistry) Get(ctx context.Context, scope Scope, id ToolID) (ToolView, error) {
	if err := id.Validate(); err != nil {
		return ToolView{}, err
	}
	views, err := r.List(ctx, scope)
	if err != nil {
		return ToolView{}, err
	}
	for i := range views {
		if views[i].Descriptor.ID == id {
			return views[i], nil
		}
	}
	return ToolView{}, NewToolError(
		ErrorCodeNotFound,
		id,
		fmt.Sprintf("tool %q not found", id),
		ErrToolNotFound,
		ReasonToolUnknown,
	)
}

// DiagnosticSearch filters the diagnostic projection without hiding denied tools.
func (r *RuntimeRegistry) DiagnosticSearch(ctx context.Context, scope Scope, q SearchQuery) ([]ToolView, error) {
	views, err := r.DiagnosticProjection(ctx, scope)
	if err != nil {
		return nil, err
	}
	return rankedToolViews(views, q), nil
}

// DiagnosticGet returns one diagnostic projection row even when the tool is not callable.
//
// It indexes every provider (so cross-provider conflicts and toolset-scoped policy still apply) but
// resolves availability and evaluates policy only for the requested descriptor.
func (r *RuntimeRegistry) DiagnosticGet(ctx context.Context, scope Scope, id ToolID) (ToolView, error) {
	if err := id.Validate(); err != nil {
		return ToolView{}, err
	}
	ctx = r.ReadContext(ctx)
	index, err := r.buildIndex(ctx, scope)
	if err != nil {
		return ToolView{}, err
	}
	entry, ok := index.byID[id]
	if !ok {
		return ToolView{}, NewToolError(
			ErrorCodeNotFound,
			id,
			fmt.Sprintf("tool %q not found", id),
			ErrToolNotFound,
			ReasonToolUnknown,
		)
	}
	evaluator, err := r.evaluatorForIndex(ctx, scope, index)
	if err != nil {
		return ToolView{}, err
	}
	return r.viewFor(ctx, scope, evaluator, entry)
}

// Call runs the central provider-agnostic registry dispatch pipeline.
func (r *RuntimeRegistry) Call(ctx context.Context, scope Scope, req CallRequest) (result ToolResult, err error) {
	if r.callAdmission != nil {
		if err := r.callAdmission(scope, req.ToolID); err != nil {
			return ToolResult{}, err
		}
	}
	if req.ToolID == ToolIDSessionMCPList {
		ctx = WithCachedMCPProjection(ctx)
	}
	ctx, span := r.startCallSpan(ctx, req.ToolID)
	if span != nil {
		defer func() { span.End(err) }()
	}
	return r.dispatch(ctx, scope, req)
}

// ListToolsets returns named toolsets with expansion diagnostics for the supplied scope.
func (r *RuntimeRegistry) ListToolsets(ctx context.Context, scope Scope) ([]ToolsetView, error) {
	toolsets := r.toolsets.List()
	views := make([]ToolsetView, 0, len(toolsets))
	if len(toolsets) == 0 {
		return views, nil
	}
	ctx = r.ReadContext(ctx)
	index, err := r.buildIndex(ctx, scope)
	if err != nil {
		return nil, err
	}
	universe := index.ids()
	for _, toolset := range toolsets {
		views = append(views, r.toolsetView(toolset, universe))
	}
	return views, nil
}

// GetToolset returns one named toolset with expansion diagnostics for the supplied scope.
func (r *RuntimeRegistry) GetToolset(ctx context.Context, scope Scope, id ToolsetID) (ToolsetView, error) {
	if err := id.Validate(); err != nil {
		return ToolsetView{}, err
	}
	toolset, ok := r.toolsets.Get(id)
	if !ok {
		return ToolsetView{}, NewToolError(
			ErrorCodeNotFound,
			ToolID(id),
			fmt.Sprintf("toolset %q not found", id),
			ErrToolNotFound,
			ReasonToolsetUnknown,
		)
	}
	ctx = r.ReadContext(ctx)
	index, err := r.buildIndex(ctx, scope)
	if err != nil {
		return ToolsetView{}, err
	}
	return r.toolsetView(toolset, index.ids()), nil
}

// OperatorProjection returns all registered tools with diagnostics.
func (r *RuntimeRegistry) OperatorProjection(ctx context.Context, scope Scope) ([]ToolView, error) {
	views, err := r.DiagnosticProjection(ctx, scope)
	if err != nil {
		return nil, err
	}
	for i := range views {
		views[i].Decision.VisibleToOperator = true
	}
	return views, nil
}

// SessionProjection returns only callable tools for the effective session.
func (r *RuntimeRegistry) SessionProjection(ctx context.Context, scope Scope) ([]ToolView, error) {
	return r.sessionProjection(ctx, scope, nil, nil)
}

func validateProjectionAvailability(availability Availability) Availability {
	availability.Registered = true
	if err := availability.Validate(); err != nil {
		reason, found := ReasonOf(err)
		if !found {
			reason = ReasonBackendUnhealthy
		}
		return Availability{
			Registered:  true,
			Enabled:     availability.Enabled,
			Available:   availability.Available,
			Authorized:  availability.Authorized,
			Executable:  false,
			Conflicted:  availability.Conflicted,
			ReasonCodes: appendReason(availability.ReasonCodes, reason),
		}
	}
	return availability
}

func appendReason(reasons []ReasonCode, reason ReasonCode) []ReasonCode {
	if reason == "" || slices.Contains(reasons, reason) {
		return reasons
	}
	return append(reasons, reason)
}

func denialErrorForView(view *ToolView) error {
	id := view.Descriptor.ID
	reasons := view.Decision.ReasonCodes
	if view.Availability.Conflicted {
		return NewToolError(
			ErrorCodeConflict,
			id,
			fmt.Sprintf("tool %q is conflicted", id),
			ErrToolConflict,
			reasons...)
	}
	if view.Descriptor.Source.Kind == SourceMCP && slices.Contains(reasons, ReasonMCPAuthRequired) &&
		!slices.Contains(reasons, ReasonSessionDenied) {
		return MCPAuthRequiredError(
			id,
			firstNonEmpty(view.Descriptor.Source.RawServerName, view.Descriptor.Source.Owner),
		)
	}
	if slices.Contains(reasons, ReasonSessionRequired) {
		return NewOperatorToolError(
			ErrorCodeDenied,
			id,
			fmt.Sprintf("tool %q requires a session", id),
			ErrToolDenied,
			SessionRequiredCause,
			SessionRequiredRecovery,
			reasons...,
		)
	}
	if slices.Contains(reasons, ReasonWorkspaceAccessDenied) {
		return workspaceAccessDeniedError(id)
	}
	if !view.Availability.Executable {
		return NewToolError(
			ErrorCodeUnavailable,
			id,
			fmt.Sprintf("tool %q is unavailable", id),
			ErrToolUnavailable,
			reasons...,
		)
	}
	if slices.Contains(reasons, ReasonApprovalRequired) {
		return NewToolError(
			ErrorCodeApprovalRequired,
			id,
			fmt.Sprintf("tool %q requires approval", id),
			ErrToolApprovalRequired,
			reasons...,
		)
	}
	return NewToolError(ErrorCodeDenied, id, fmt.Sprintf("tool %q is denied", id), ErrToolDenied, reasons...)
}

// cloneDescriptor isolates all mutable descriptor fields, including schemas and backend capability requirements.
func cloneDescriptor(src Descriptor) Descriptor {
	cloned := src
	cloned.Backend.RequiresCapabilities = slices.Clone(src.Backend.RequiresCapabilities)
	cloned.ToolPresentation = CloneToolPresentation(src.ToolPresentation)
	cloned.ToolExecutionMetadata = CloneToolExecutionMetadata(src.ToolExecutionMetadata)
	cloned.InputSchema = cloneRawMessage(src.InputSchema)
	cloned.OutputSchema = cloneRawMessage(src.OutputSchema)
	cloned.Toolsets = append([]ToolsetID(nil), src.Toolsets...)
	cloned.Tags = append([]string(nil), src.Tags...)
	cloned.SearchHints = append([]string(nil), src.SearchHints...)
	return cloned
}

func cloneToolView(src *ToolView) ToolView {
	if src == nil {
		return ToolView{}
	}
	cloned := *src
	cloned.Descriptor = cloneDescriptor(src.Descriptor)
	cloned.Availability.ReasonCodes = append([]ReasonCode(nil), src.Availability.ReasonCodes...)
	cloned.Decision.ReasonCodes = append([]ReasonCode(nil), src.Decision.ReasonCodes...)
	return cloned
}

func limitViews(views []ToolView, limit int) []ToolView {
	if limit <= 0 || limit >= len(views) {
		return views
	}
	return views[:limit]
}

func rankedToolViews(views []ToolView, q SearchQuery) []ToolView {
	needle := strings.TrimSpace(strings.ToLower(q.Query))
	if needle == "" {
		return limitViews(views, q.Limit)
	}
	terms := strings.Fields(needle)
	type match struct {
		index int
		score int
	}
	matches := make([]match, 0, len(views))
	for i := range views {
		if score := toolViewSearchScore(&views[i], needle, terms); score > 0 {
			matches = append(matches, match{index: i, score: score})
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int { return cmp.Compare(b.score, a.score) })
	filtered := make([]ToolView, 0, len(matches))
	for _, m := range matches {
		filtered = append(filtered, views[m.index])
	}
	return limitViews(filtered, q.Limit)
}

func toolViewSearchScore(view *ToolView, needle string, terms []string) int {
	d := &view.Descriptor
	if strings.EqualFold(d.ID.String(), needle) {
		return len(terms)*3 + 1
	}
	names := []string{d.ID.String(), d.Source.Owner, d.Source.RawServerName, d.Source.RawToolName}
	hints := []string{d.Presentation().DisplayTitle}
	hints = append(hints, d.Tags...)
	hints = append(hints, d.SearchHints...)
	for _, toolset := range d.Toolsets {
		hints = append(hints, toolset.String())
	}
	for i := range names {
		names[i] = strings.ToLower(names[i])
	}
	for i := range hints {
		hints[i] = strings.ToLower(hints[i])
	}
	descr := strings.ToLower(d.Description)
	score := 0
	for _, term := range terms {
		contains := func(value string) bool { return strings.Contains(value, term) }
		switch {
		case slices.ContainsFunc(names, contains):
			score += 3
		case slices.ContainsFunc(hints, contains):
			score += 2
		case contains(descr):
			score++
		default:
			return 0
		}
	}
	return score
}
