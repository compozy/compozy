package hooks

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/retired"
)

// ErrCodeHookEventRetired is the structured error code returned when a caller
// attempts to create or validate a new hook targeting a retired event.
const ErrCodeHookEventRetired = "hook_event_retired"

// ErrHookEventRetired is the sentinel wrapped by RetiredHookEventError.
var ErrHookEventRetired = errors.New(ErrCodeHookEventRetired)

// RetiredHookEventError reports that a hook event was permanently retired.
type RetiredHookEventError struct {
	Event       HookEvent
	Replacement string
}

// Error returns a clear operator-facing message naming the removal release and replacement.
func (e *RetiredHookEventError) Error() string {
	if e == nil {
		return ErrCodeHookEventRetired
	}
	if strings.TrimSpace(e.Replacement) != "" {
		return fmt.Sprintf(
			"hooks: hook event %q was retired in %s; use %q",
			e.Event,
			retired.RemovalVersion,
			e.Replacement,
		)
	}
	return fmt.Sprintf("hooks: hook event %q was retired in %s", e.Event, retired.RemovalVersion)
}

// Unwrap allows errors.Is(err, ErrHookEventRetired).
func (e *RetiredHookEventError) Unwrap() error {
	return ErrHookEventRetired
}

// Code returns the public error code for HTTP/UDS/CLI/tool surfaces.
func (e *RetiredHookEventError) Code() string {
	return ErrCodeHookEventRetired
}

// IsRetiredHookEvent reports whether event is in the permanent hook retirement catalog.
func IsRetiredHookEvent(event HookEvent) (replacement string, ok bool) {
	return retired.Lookup(retired.HookEvent, string(event))
}

// RetiredMatcherFields returns any retired matcher field names set on matcher.
func RetiredMatcherFields(matcher HookMatcher) []string {
	if matcher.Autonomy == nil {
		return nil
	}
	var fields []string
	check := func(name, value string) {
		if strings.TrimSpace(value) != "" && retired.IsRetired(retired.HookMatcher, name) {
			fields = append(fields, name)
		}
	}
	check(matcherTaskIDKey, matcher.Autonomy.TaskID)
	check(matcherRunIDKey, matcher.Autonomy.RunID)
	check(matcherWorkflowIDKey, matcher.Autonomy.WorkflowID)
	check(matcherCoordinatorSessionIDKey, matcher.Autonomy.CoordinatorSessionID)
	return fields
}

// IsRetiredHookDecl reports whether decl should be preserved inert as retired rather than
// bound for active dispatch. While an event or matcher field remains active in the live
// catalog (Phase 1-3), this returns false and automatically activates once removed.
func IsRetiredHookDecl(decl HookDecl) (isRetired bool, replacement string) {
	if _, active := hookEventSpecs[decl.Event]; !active {
		if repl, found := retired.Lookup(retired.HookEvent, string(decl.Event)); found {
			return true, repl
		}
		return false, ""
	}
	allowed := allowedMatcherFieldsForEvent(decl.Event)
	for _, field := range RetiredMatcherFields(decl.Matcher) {
		if _, ok := allowed[field]; !ok {
			return true, ""
		}
	}
	return false, ""
}

// ValidateLoadedHookDecl validates a persisted hook declaration without failing load when it
// references a retired hook event or retired matcher field.
func ValidateLoadedHookDecl(decl HookDecl) error {
	isRetired, _ := IsRetiredHookDecl(decl)
	if !isRetired {
		return ValidateHookDecl(decl)
	}
	normalized := cloneNormalizedHookDecl(decl)
	if normalized.Name == "" {
		return fmt.Errorf("hooks: hook name is required")
	}
	if err := normalized.Source.Validate(); err != nil {
		return err
	}
	if err := normalized.SkillSource.Validate(); err != nil {
		return err
	}
	if normalized.Mode != "" {
		if err := normalized.Mode.Validate(); err != nil {
			return err
		}
	}
	if normalized.Timeout < 0 {
		return fmt.Errorf("hooks: hook %q timeout must be non-negative", normalized.Name)
	}
	if err := validateHookEnv(normalized); err != nil {
		return err
	}
	return nil
}

// ValidateLoadedHookDecls validates persisted hook declarations, allowing retired ones.
func ValidateLoadedHookDecls(decls []HookDecl) error {
	for idx, decl := range decls {
		if err := ValidateLoadedHookDecl(decl); err != nil {
			return fmt.Errorf("hooks: validate declaration %d (%q): %w", idx, strings.TrimSpace(decl.Name), err)
		}
	}
	return nil
}

// retiredHookRecord preserves a retired hook declaration for Catalog introspection without
// binding an executor or participating in dispatch.
type retiredHookRecord struct {
	Decl        HookDecl
	ProfileID   string
	Replacement string
}

var warnedRetiredHooks sync.Map

func warnRetiredHookOnce(logger *slog.Logger, record retiredHookRecord) {
	key := strings.TrimSpace(record.Decl.Name) + "\x00" + string(record.Decl.Event)
	if _, loaded := warnedRetiredHooks.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	attrs := []any{
		"owner", "hook:" + strings.TrimSpace(record.Decl.Name),
		"surface", string(retired.HookEvent),
		"event", string(record.Decl.Event),
	}
	if record.Replacement != "" {
		attrs = append(attrs, "replacement", record.Replacement)
	}
	if record.Decl.Event == "task.run.pre_claim" {
		attrs = append(
			attrs,
			"safety_notice",
			"saved task.run.pre_claim hook is retired and no longer vetoes claims; "+
				"recreate it on loop.execution.pre_claim",
		)
	}
	logger.Warn("retired.reference_ignored", attrs...)
}

func buildRetiredHookRecord(decl HookDecl, replacement string) retiredHookRecord {
	normalized := cloneNormalizedHookDecl(decl)
	if normalized.Mode == "" {
		normalized.Mode = defaultHookMode(normalized.Source)
	}
	return retiredHookRecord{
		Decl:        normalized,
		ProfileID:   normalized.PlacementProfileID(),
		Replacement: replacement,
	}
}

func appendRetiredCatalogEntries(
	entries []CatalogEntry,
	retiredHooks []retiredHookRecord,
	filter CatalogFilter,
) []CatalogEntry {
	for _, record := range retiredHooks {
		candidate := &ResolvedHook{
			RegisteredHook: RegisteredHook{
				Name:      record.Decl.Name,
				ProfileID: record.ProfileID,
				Event:     record.Decl.Event,
				Source:    record.Decl.Source,
				Mode:      record.Decl.Mode,
				Required:  record.Decl.Required,
				Priority:  record.Decl.Priority,
				Timeout:   record.Decl.Timeout,
				Matcher:   record.Decl.Matcher,
				Metadata:  record.Decl.Metadata,
			},
			Decl: record.Decl,
		}
		if !catalogHookMatchesFilter(candidate, filter) {
			continue
		}
		entries = append(entries, CatalogEntry{
			Order:                 0,
			Name:                  record.Decl.Name,
			Event:                 record.Decl.Event,
			Source:                record.Decl.Source,
			SkillSource:           record.Decl.SkillSource,
			Mode:                  record.Decl.Mode,
			Required:              record.Decl.Required,
			Priority:              record.Decl.Priority,
			Timeout:               record.Decl.Timeout,
			ExecutorKind:          record.Decl.ExecutorKind,
			Matcher:               cloneHookMatcher(record.Decl.Matcher),
			Metadata:              cloneStringMap(record.Decl.Metadata),
			Retired:               true,
			RetirementReplacement: record.Replacement,
		})
	}
	return entries
}

func partitionRetiredHookDecls(decls []HookDecl) (active []HookDecl, retiredRecords []retiredHookRecord) {
	active = make([]HookDecl, 0, len(decls))
	for _, decl := range decls {
		if !decl.EnabledValue() {
			continue
		}
		if isRetired, replacement := IsRetiredHookDecl(decl); isRetired {
			retiredRecords = append(retiredRecords, buildRetiredHookRecord(decl, replacement))
			continue
		}
		active = append(active, decl)
	}
	slices.SortFunc(retiredRecords, func(left, right retiredHookRecord) int {
		if cmp := strings.Compare(string(left.Decl.Event), string(right.Decl.Event)); cmp != 0 {
			return cmp
		}
		return strings.Compare(left.Decl.Name, right.Decl.Name)
	})
	return active, retiredRecords
}
