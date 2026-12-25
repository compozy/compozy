package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	celast "cel.dev/cel-go/common/ast"
	"github.com/compozy/compozy/internal/loop/dsl"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
	"github.com/compozy/compozy/internal/retired"
)

const (
	// QuarantineReasonUpgradeUnclassified marks cells quarantined by upgrade when no finer reason applies.
	QuarantineReasonUpgradeUnclassified = "upgrade_unclassified"
	// QuarantineReasonRetiredTaskGate marks cells parked on a retired Task gate/dependency.
	QuarantineReasonRetiredTaskGate = "retired_task_gate"
	// QuarantineReasonRetiredWatchEvent marks watch-events/wait nodes subscribed to a retired event family.
	QuarantineReasonRetiredWatchEvent = "retired_watch_event"
	// QuarantineReasonRetiredWatchField marks watch-events/wait filters referencing a retired event field.
	QuarantineReasonRetiredWatchField = "retired_watch_field"

	retiredWatchScanPageSize = 100
)

// RetiredWatchHit identifies one retired watch event family or filter field hit.
type RetiredWatchHit struct {
	Reason      string
	Reference   string
	Replacement string
	Field       string
}

func retiredWatchEventLintMessage(label string, kind string, replacement string) string {
	if strings.TrimSpace(replacement) != "" {
		return fmt.Sprintf("%s %q was retired in %s; use %q instead", label, kind, retired.RemovalVersion, replacement)
	}
	return fmt.Sprintf("%s %q was retired in %s and has no replacement", label, kind, retired.RemovalVersion)
}

// FindRetiredWatchFields parses one CEL watch filter and returns every retired event field path referenced.
func FindRetiredWatchFields(filter string) ([]RetiredWatchHit, error) {
	trimmed := strings.TrimSpace(filter)
	if trimmed == "" {
		return nil, nil
	}
	expr, err := watchEventsFilterExpr(trimmed)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]RetiredWatchHit)
	collectRetiredWatchFields(expr, seen)
	if len(seen) == 0 {
		return nil, nil
	}
	fields := make([]string, 0, len(seen))
	for field := range seen {
		fields = append(fields, field)
	}
	slices.Sort(fields)
	hits := make([]RetiredWatchHit, 0, len(fields))
	for _, field := range fields {
		hits = append(hits, seen[field])
	}
	return hits, nil
}

func collectRetiredWatchFields(expr celast.Expr, seen map[string]RetiredWatchHit) {
	if isWatchEventsEmptyExpr(expr) {
		return
	}
	if path, ok := watchEventsExprPath(expr); ok && len(path) >= 2 && path[0] == watchEventsNamespaceEvent {
		dotted := strings.Join(path, ".")
		replacement, found := retired.Lookup(retired.WatchField, dotted)
		if !found && dotted == "event.task_run_id" {
			replacement, found = "event.execution_id", true
		}
		if found {
			seen[dotted] = RetiredWatchHit{
				Reason:      QuarantineReasonRetiredWatchField,
				Reference:   dotted,
				Replacement: replacement,
				Field:       dotted,
			}
		}
	}
	switch expr.Kind() {
	case celast.SelectKind:
		collectRetiredWatchFields(expr.AsSelect().Operand(), seen)
	case celast.CallKind:
		call := expr.AsCall()
		if call.IsMemberFunction() {
			collectRetiredWatchFields(call.Target(), seen)
		}
		for _, arg := range call.Args() {
			collectRetiredWatchFields(arg, seen)
		}
	case celast.ListKind:
		for _, elem := range expr.AsList().Elements() {
			collectRetiredWatchFields(elem, seen)
		}
	case celast.StructKind:
		for _, field := range expr.AsStruct().Fields() {
			collectRetiredWatchFields(field.AsStructField().Value(), seen)
		}
	case celast.MapKind:
		for _, entry := range expr.AsMap().Entries() {
			mapEntry := entry.AsMapEntry()
			collectRetiredWatchFields(mapEntry.Key(), seen)
			collectRetiredWatchFields(mapEntry.Value(), seen)
		}
	case celast.ComprehensionKind:
		comp := expr.AsComprehension()
		collectRetiredWatchFields(comp.IterRange(), seen)
		collectRetiredWatchFields(comp.AccuInit(), seen)
		collectRetiredWatchFields(comp.LoopCondition(), seen)
		collectRetiredWatchFields(comp.LoopStep(), seen)
		collectRetiredWatchFields(comp.Result(), seen)
	}
}

// DetectRetiredWatchSubscription reports whether one watch subscription references a retired kind or field.
func DetectRetiredWatchSubscription(kind string, filter string) (*RetiredWatchHit, bool) {
	trimmedKind := strings.TrimSpace(kind)
	if replacement, ok := retired.Lookup(retired.WatchEvent, trimmedKind); ok {
		return &RetiredWatchHit{
			Reason:      QuarantineReasonRetiredWatchEvent,
			Reference:   trimmedKind,
			Replacement: replacement,
		}, true
	}
	if hits, err := FindRetiredWatchFields(filter); err == nil && len(hits) > 0 {
		hit := hits[0]
		return &hit, true
	}
	return nil, false
}

// DetectRetiredWatchSubscriptions reports the first retired subscription or field hit across a node's
// subscriptions. One retired subscription quarantines the whole node.
func DetectRetiredWatchSubscriptions(subs []watchpkg.EventSubscriptionRef) (*RetiredWatchHit, bool) {
	for _, sub := range subs {
		if hit, ok := DetectRetiredWatchSubscription(sub.Kind, sub.Filter); ok {
			return hit, true
		}
	}
	return nil, false
}

// ParkedWatchQuarantineRequest asks the store to atomically quarantine one parked watch/wait node.
type ParkedWatchQuarantineRequest struct {
	WorkspaceID     WorkspaceID
	LoopRunID       RunID
	Generation      int
	NodeID          NodeID
	ItemIndex       int
	Reason          string
	QuarantineEntry json.RawMessage
	At              time.Time
}

// ParkedWatchRetirementStore is the boot-time persistence seam for RetireParkedWatches.
type ParkedWatchRetirementStore interface {
	ListParkedWatchEventSubscriptions(
		ctx context.Context,
		after ParkedWatchEventScanCursor,
		limit int,
	) ([]ParkedWatchEventSubscription, error)
	QuarantineParkedWatchNode(ctx context.Context, req ParkedWatchQuarantineRequest) (bool, error)
}

// ParkedWatchRetirementError records one isolated per-subscription error during boot retirement.
type ParkedWatchRetirementError struct {
	WorkspaceID string
	LoopRunID   string
	NodeID      string
	Err         error
}

// ParkedWatchRetirementReport summarizes one RetireParkedWatches boot pass.
type ParkedWatchRetirementReport struct {
	Scanned     int
	Quarantined int
	Errors      []ParkedWatchRetirementError
}

// RetireParkedWatches scans parked watch-events and event-backed wait subscriptions at daemon boot
// (before coordinator reconciliation), quarantining any node referencing a retired watch kind or
// filter field while isolating per-subscription failures.
func RetireParkedWatches(
	ctx context.Context,
	store ParkedWatchRetirementStore,
	at time.Time,
) (ParkedWatchRetirementReport, error) {
	if store == nil {
		return ParkedWatchRetirementReport{}, fmt.Errorf("%w: parked watch retirement store is required", ErrValidation)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}
	var (
		report ParkedWatchRetirementReport
		cursor ParkedWatchEventScanCursor
	)
	for {
		batch, err := store.ListParkedWatchEventSubscriptions(ctx, cursor, retiredWatchScanPageSize)
		if err != nil {
			return report, fmt.Errorf("loop: list parked watch subscriptions for retirement: %w", err)
		}
		if len(batch) == 0 {
			return report, nil
		}
		for _, sub := range batch {
			report.Scanned++
			cursor = ParkedWatchEventScanCursor{
				WorkspaceID: sub.WorkspaceID,
				LoopRunID:   sub.LoopRunID,
				NodeID:      sub.NodeID,
			}
			if sub.Broken != nil {
				report.Errors = append(report.Errors, ParkedWatchRetirementError{
					WorkspaceID: sub.WorkspaceID, LoopRunID: sub.LoopRunID, NodeID: sub.NodeID, Err: sub.Broken,
				})
				continue
			}
			hit, retiredFound := DetectRetiredWatchSubscriptions(sub.Subscriptions)
			if !retiredFound {
				continue
			}
			itemIndex := 0
			if sub.Wait != nil {
				itemIndex = sub.Wait.ItemIndex
			}
			entry, buildErr := buildRetiredWatchQuarantineEntry(
				RunID(sub.LoopRunID),
				max(1, sub.Generation),
				NodeID(sub.NodeID),
				itemIndex,
				*hit,
				nil,
				at,
			)
			if buildErr != nil {
				report.Errors = append(report.Errors, ParkedWatchRetirementError{
					WorkspaceID: sub.WorkspaceID, LoopRunID: sub.LoopRunID, NodeID: sub.NodeID, Err: buildErr,
				})
				continue
			}
			applied, qErr := store.QuarantineParkedWatchNode(ctx, ParkedWatchQuarantineRequest{
				WorkspaceID:     WorkspaceID(sub.WorkspaceID),
				LoopRunID:       RunID(sub.LoopRunID),
				Generation:      max(1, sub.Generation),
				NodeID:          NodeID(sub.NodeID),
				ItemIndex:       itemIndex,
				Reason:          hit.Reason,
				QuarantineEntry: entry,
				At:              at,
			})
			if qErr != nil {
				report.Errors = append(report.Errors, ParkedWatchRetirementError{
					WorkspaceID: sub.WorkspaceID, LoopRunID: sub.LoopRunID, NodeID: sub.NodeID, Err: qErr,
				})
				continue
			}
			if applied {
				report.Quarantined++
			}
		}
		if len(batch) < retiredWatchScanPageSize {
			return report, nil
		}
	}
}

func buildRetiredWatchQuarantineEntry(
	runID RunID,
	generation int,
	nodeID NodeID,
	itemIndex int,
	hit RetiredWatchHit,
	existingRaw json.RawMessage,
	at time.Time,
) (json.RawMessage, error) {
	entry, err := DecodeQuarantineEntry(existingRaw)
	if err != nil {
		entry = QuarantineEntry{}
	}
	cause := fmt.Sprintf("watch reference %q was retired in %s", hit.Reference, retired.RemovalVersion)
	hint := "Amend this node's watch event subscription or filter, then requeue or cancel the node."
	if strings.TrimSpace(hit.Replacement) != "" {
		hint = fmt.Sprintf(
			"Amend this node's watch subscription to use %q, then requeue the node.",
			hit.Replacement,
		)
	}
	failureClass := FailureAuthoring
	attempt := NodeAttempt{
		LoopRunID:    runID,
		Generation:   max(1, generation),
		NodeID:       nodeID,
		ItemIndex:    max(0, itemIndex),
		Attempt:      1,
		FailureClass: &failureClass,
		FailureCode:  hit.Reason,
		Cause:        cause,
		Hint:         hint,
		Target:       hit.Reference,
		Disposition:  AttemptQuarantined,
		StartedAt:    at.UTC(),
		EndedAt:      new(at.UTC()),
	}
	entry.NodeID = nodeID
	entry.Reason = hit.Reason
	entry.InputRef = fmt.Sprintf("loop-run:%s:node:%s:input", runID, nodeID)
	entry.Target = hit.Reference
	entry.Episodes = append(entry.Episodes, QuarantineEpisode{
		Generation:    max(1, generation),
		QuarantinedAt: at.UTC(),
		Attempts:      []NodeAttempt{attempt},
	})
	return EncodeQuarantineEntry(entry)
}

// quarantineRetiredWatchNode quarantines a watch-events or wait node inside the coordinator plan
// before on_eval_error runs, preserving all existing snapshot intents.
func quarantineRetiredWatchNode(
	control *controlEvalContext,
	plan *CoordinatorCompletionPlan,
	output GenerationOutput,
	node dsl.Node,
	hit RetiredWatchHit,
	at time.Time,
) (GenerationOutput, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}
	var existingControl NodeControl
	if control.nodeControls != nil {
		controls, err := control.nodeControls.ListNodeControls(control.ctx, control.run.WorkspaceID, control.run.ID)
		if err != nil {
			return GenerationOutput{}, fmt.Errorf("loop: list node controls for watch retirement: %w", err)
		}
		existingControl = nodeControlsByID(controls)[node.ID]
	}
	encoded, err := buildRetiredWatchQuarantineEntry(
		control.run.ID,
		control.generation,
		node.ID,
		output.ItemIndex,
		hit,
		existingControl.QuarantineEntry,
		at,
	)
	if err != nil {
		return GenerationOutput{}, err
	}
	output.Status = generationOutputQuarantined
	output.ExecutionID = ""
	output.NextAttemptAt = nil
	output.Epoch++
	payload, err := GenerationSnapshotPayloadFrom(plan.Snapshot.Payload)
	if err != nil {
		return GenerationOutput{}, err
	}
	failure := ClassifiedFailure{
		Class:  FailureAuthoring,
		Code:   hit.Reason,
		Cause:  fmt.Sprintf("watch reference %q was retired in %s", hit.Reference, retired.RemovalVersion),
		Target: hit.Reference,
	}
	payload.Controls = append(payload.Controls, NodeControlMutation{
		Kind:             NodeControlMutationQuarantine,
		NodeID:           node.ID,
		ExpectedRevision: existingControl.Revision,
		ExpectExisting:   existingControl.NodeID != "",
		QuarantineEntry:  encoded,
		At:               at,
	})
	payload.Events = append(payload.Events, GenerationLifecycleEventIntent{
		Kind:            GenerationLifecycleEventNodeQuarantined,
		NodeID:          string(node.ID),
		ItemIndex:       output.ItemIndex,
		Attempt:         max(1, output.Attempt),
		Failure:         &failure,
		Disposition:     AttemptQuarantined,
		QuarantineEntry: encoded,
	})
	plan.Snapshot.Payload = payload
	plan.Yield = true
	plan.GenerationInFlight = true
	return output, nil
}
