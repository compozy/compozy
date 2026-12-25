package doctor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	// defaultRunTimeout stays below the request limit of the CLI, so a slow probe still gives a report.
	defaultRunTimeout   = 10 * time.Second
	defaultProbeTimeout = 5 * time.Second

	evidenceWorkspaceID = "workspace_id"
)

// Probe executes one doctor diagnostic check.
// Implementations should return when the context is canceled so the runner can reclaim
// their goroutine; the per-probe deadline is enforced either way.
type Probe interface {
	ID() string
	Category() string
	Run(context.Context, *ProbeEnv) ([]contract.DiagnosticItem, error)
}

// ItemCategorizer declares the categories of a probe that reports more than its own category.
type ItemCategorizer interface {
	ItemCategories() []string
}

// UnknownSelectorError reports a filter that names no probe and no category.
type UnknownSelectorError struct {
	Selectors []string
	Valid     []string
}

func (e *UnknownSelectorError) Error() string {
	return fmt.Sprintf(
		"doctor: unknown filter %s; use one of: %s",
		strings.Join(e.Selectors, ", "),
		strings.Join(e.Valid, ", "),
	)
}

// ProbeEnv carries shared probe dependencies.
type ProbeEnv struct {
	Timeout time.Duration
	Now     func() time.Time
}

// RunOptions controls doctor execution.
type RunOptions struct {
	Only         []string
	Exclude      []string
	Quiet        bool
	Timeout      time.Duration
	ProbeTimeout time.Duration
	Env          ProbeEnv
}

// Runner executes registered probes at the same time and reports them in deterministic order.
type Runner struct {
	probes []Probe
}

type probeResult struct {
	items []contract.DiagnosticItem
	err   error
}

// NewRunner creates a deterministic doctor runner.
func NewRunner(registry *Registry) *Runner {
	if registry == nil {
		registry = NewRegistry()
	}
	probes := registry.Probes()
	return &Runner{probes: probes}
}

// Run executes every selected probe and sanitizes every returned DiagnosticItem.
func (r *Runner) Run(ctx context.Context, opts RunOptions) ([]contract.DiagnosticItem, error) {
	if ctx == nil {
		return nil, errors.New("doctor: context is required")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultRunTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	env := opts.Env
	if env.Now == nil {
		env.Now = time.Now
	}
	if env.Timeout <= 0 {
		env.Timeout = opts.ProbeTimeout
	}
	if env.Timeout <= 0 {
		env.Timeout = defaultProbeTimeout
	}

	filters := newRunFilters(opts.Only, opts.Exclude)
	if err := filters.validate(r.probes); err != nil {
		return nil, err
	}
	results := make([][]contract.DiagnosticItem, len(r.probes))
	var running sync.WaitGroup
	for index, probe := range r.probes {
		if !filters.allows(probe) {
			continue
		}
		running.Go(func() { results[index] = r.runProbe(ctx, probe, env, filters) })
	}
	running.Wait()

	var items []contract.DiagnosticItem
	for _, item := range slices.Concat(results...) {
		if opts.Quiet && item.Severity == contract.SeverityOK {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (r *Runner) runProbe(
	ctx context.Context,
	probe Probe,
	env ProbeEnv,
	filters runFilters,
) []contract.DiagnosticItem {
	probeCtx, cancel := context.WithTimeout(ctx, env.Timeout)
	defer cancel()

	// A probe that ignores cancellation must not outlive its deadline in the caller's goroutine.
	resultCh := make(chan probeResult, 1)
	go func() {
		resultCh <- executeProbe(probeCtx, probe, &env)
	}()

	var result probeResult
	select {
	case result = <-resultCh:
	case <-probeCtx.Done():
		return []contract.DiagnosticItem{probeErrorItem(probe, probeCtx.Err())}
	}
	if result.err != nil {
		return []contract.DiagnosticItem{probeErrorItem(probe, result.err)}
	}
	if probeCtx.Err() != nil && len(result.items) == 0 {
		return []contract.DiagnosticItem{probeErrorItem(probe, probeCtx.Err())}
	}

	sanitized := make([]contract.DiagnosticItem, 0, len(result.items))
	for _, item := range result.items {
		if !filters.allowsCategory(probe, item.Category) {
			continue
		}
		item = diagnostics.RedactItem(item)
		if validateErr := contract.ValidateDiagnosticItem(item); validateErr != nil {
			sanitized = append(sanitized, probeErrorItem(probe, validateErr))
			continue
		}
		sanitized = append(sanitized, item)
	}
	return sanitized
}

// Status gives the worst severity of a report as ok, warn, or error.
func Status(items []contract.DiagnosticItem) string {
	result := contract.SeverityOK
	for _, item := range items {
		switch item.Severity {
		case contract.SeverityCritical, contract.SeverityError:
			return contract.SeverityError
		case contract.SeverityWarn:
			result = contract.SeverityWarn
		}
	}
	return result
}

// Summary counts the items of a report by severity.
func Summary(items []contract.DiagnosticItem) contract.DoctorSummaryPayload {
	counts := make(map[string]int)
	for _, item := range items {
		counts[item.Severity]++
	}
	return contract.DoctorSummaryPayload{Total: len(items), CountsBySeverity: counts}
}

func executeProbe(ctx context.Context, probe Probe, env *ProbeEnv) (result probeResult) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = probeResult{err: fmt.Errorf("doctor: probe panic: %v", recovered)}
		}
	}()
	result.items, result.err = probe.Run(ctx, env)
	return result
}

func probeErrorItem(probe Probe, err error) contract.DiagnosticItem {
	code := contract.CodeProbeFailed
	title := "Doctor probe failed"
	if errors.Is(err, context.DeadlineExceeded) {
		code = contract.CodeProbeTimeout
		title = "Doctor probe timed out"
	}
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            probe.ID(),
		Code:          code,
		Category:      contract.CategoryDaemon,
		Title:         title,
		Message:       err.Error(),
		Severity:      contract.SeverityError,
		DataFreshness: contract.FreshnessLive,
	},
		diagnostics.WithEvidence(map[string]any{
			"probe_id":       probe.ID(),
			"probe_category": probe.Category(),
			"error":          err,
		}),
	)
}

type runFilters struct {
	only    map[string]struct{}
	exclude map[string]struct{}
}

func newRunFilters(only []string, exclude []string) runFilters {
	return runFilters{
		only:    normalizeFilterSet(only),
		exclude: normalizeFilterSet(exclude),
	}
}

func normalizeFilterSet(values []string) map[string]struct{} {
	out := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out[value] = struct{}{}
		}
	}
	return out
}

// validate refuses a selector that selects nothing, because an empty report looks healthy.
func (f runFilters) validate(probes []Probe) error {
	valid := make(map[string]struct{}, 2*len(probes))
	for _, probe := range probes {
		valid[probe.ID()] = struct{}{}
		for _, category := range probeCategories(probe) {
			valid[category] = struct{}{}
		}
	}
	var unknown []string
	for selector := range f.only {
		if _, ok := valid[selector]; !ok {
			unknown = append(unknown, selector)
		}
	}
	for selector := range f.exclude {
		// A known category without a probe on this computer has nothing to exclude.
		if _, ok := valid[selector]; !ok && !contract.IsDiagnosticCategory(selector) {
			unknown = append(unknown, selector)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	return &UnknownSelectorError{Selectors: slices.Compact(unknown), Valid: slices.Sorted(maps.Keys(valid))}
}

// allows selects a probe when it can report at least one selected item.
func (f runFilters) allows(probe Probe) bool {
	id := probe.ID()
	if _, ok := f.exclude[id]; ok {
		return false
	}
	_, idSelected := f.only[id]
	return slices.ContainsFunc(probeCategories(probe), func(category string) bool {
		if _, excluded := f.exclude[category]; excluded {
			return false
		}
		_, categorySelected := f.only[category]
		return len(f.only) == 0 || idSelected || categorySelected
	})
}

// allowsCategory filters the items of a probe that reports more than one category.
func (f runFilters) allowsCategory(probe Probe, category string) bool {
	if _, ok := f.exclude[category]; ok {
		return false
	}
	if len(f.only) == 0 {
		return true
	}
	if _, ok := f.only[probe.ID()]; ok {
		return true
	}
	_, ok := f.only[category]
	return ok
}

func probeCategories(probe Probe) []string {
	categories := []string{probe.Category()}
	if source, ok := probe.(ItemCategorizer); ok {
		categories = append(categories, source.ItemCategories()...)
	}
	return categories
}

// Registry stores doctor probes and returns them sorted by ID.
type Registry struct {
	probes map[string]Probe
}

// NewRegistry creates an empty probe registry.
func NewRegistry() *Registry {
	return &Registry{probes: make(map[string]Probe)}
}

// Register adds one probe after validating its deterministic identity.
func (r *Registry) Register(probe Probe) error {
	if r == nil {
		return errors.New("doctor: registry is nil")
	}
	if probe == nil {
		return errors.New("doctor: probe is nil")
	}
	id := strings.TrimSpace(probe.ID())
	if id == "" {
		return errors.New("doctor: probe id is required")
	}
	category := strings.TrimSpace(probe.Category())
	if !contract.IsDiagnosticCategory(category) {
		return fmt.Errorf("doctor: probe %q has unknown category %q", id, category)
	}
	if _, exists := r.probes[id]; exists {
		return fmt.Errorf("doctor: duplicate probe id %q", id)
	}
	for _, item := range probeCategories(probe) {
		if !contract.IsDiagnosticCategory(item) {
			return fmt.Errorf("doctor: probe %q reports unknown category %q", id, item)
		}
	}
	r.probes[id] = probe
	return nil
}

// Probes returns registered probes sorted by ID.
func (r *Registry) Probes() []Probe {
	if r == nil || len(r.probes) == 0 {
		return nil
	}
	ids := slices.Sorted(maps.Keys(r.probes))
	probes := make([]Probe, 0, len(ids))
	for _, id := range ids {
		probes = append(probes, r.probes[id])
	}
	return probes
}

// ProbeFunc adapts a function into a Probe for extensions and tests.
type ProbeFunc struct {
	ProbeID       string
	ProbeCategory string
	// ProbeItemCategories lists the categories that the probe reports in addition to ProbeCategory.
	ProbeItemCategories []string
	RunFunc             func(context.Context, *ProbeEnv) ([]contract.DiagnosticItem, error)
}

var (
	_ Probe           = (*ProbeFunc)(nil)
	_ ItemCategorizer = (*ProbeFunc)(nil)
)

// ItemCategories implements ItemCategorizer.
func (p *ProbeFunc) ItemCategories() []string {
	if p == nil {
		return nil
	}
	return p.ProbeItemCategories
}

func (p *ProbeFunc) ID() string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(p.ProbeID)
}

func (p *ProbeFunc) Category() string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(p.ProbeCategory)
}

func (p *ProbeFunc) Run(ctx context.Context, env *ProbeEnv) ([]contract.DiagnosticItem, error) {
	if p == nil || p.RunFunc == nil {
		return nil, errors.New("doctor: probe function is not configured")
	}
	return p.RunFunc(ctx, env)
}
