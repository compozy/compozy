package loop

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/watch"
	"github.com/compozy/compozy/internal/store"
)

// waitEventSearch reads the event ledger for one event wait, from a position to the end of the
// ledger. The start of the run is the lower limit, so an event from before the run never resumes the
// wait.
type waitEventSearch struct {
	eval          *controlEvalContext
	node          dsl.Node
	output        GenerationOutput
	outputs       []GenerationOutput
	expect        json.RawMessage
	amended       bool
	contracts     map[hooks.HookEvent]WatchEventsContract
	subscriptions []watch.EventSubscriptionRef
	kinds         []string
	// cursors is the last position that the wait does not need to read again.
	cursors map[string]int64
	// hydrate loads the node, its outputs and its definition before the first row. A nil function
	// means that the caller already set them.
	hydrate func() error
	// skipBrokenFilter receives an event that the filter cannot evaluate, and the search continues
	// with the next event. A nil function ends the search with that failure.
	skipBrokenFilter func(event WatchEvent, cause error)

	namespace map[string]any
	prepared  bool
}

// waitEventMatch is the event that resumes the wait, with its resume payload.
type waitEventMatch struct {
	event   WatchEvent
	payload json.RawMessage
}

func newWaitEventSearch(
	eval *controlEvalContext,
	event dsl.EventSubscription,
	pinned map[hooks.HookEvent]WatchEventsContract,
	amended bool,
) (*waitEventSearch, error) {
	contracts := effectiveWatchEventsContracts(pinned, amended)
	subscriptions := []watch.EventSubscriptionRef{{
		Kind: strings.TrimSpace(event.Kind), Filter: strings.TrimSpace(event.Filter),
	}}
	streams, kinds, err := watchEventsInitialStreamsAndKinds(subscriptions, eval.run.Inputs, contracts)
	if err != nil {
		return nil, err
	}
	return &waitEventSearch{
		eval: eval, amended: amended, contracts: contracts, subscriptions: subscriptions,
		kinds: kinds, cursors: streams,
	}, nil
}

// find returns the first event that satisfies the filter and the expect schema. An event that does
// not satisfy the schema is no match, and the search continues with the next event.
func (s *waitEventSearch) find() (waitEventMatch, bool, error) {
	for {
		rows, err := s.eval.watchEventsRuntime.ledger.ReadMatches(s.eval.ctx, WatchEventsQuery{
			WorkspaceID: string(s.eval.run.WorkspaceID),
			ReadScope:   store.ReadScope{ProfileID: strings.TrimSpace(s.eval.run.ProfileID)},
			Streams:     maps.Clone(s.cursors),
			Kinds:       s.kinds,
			Limit:       LoopWatchEventPageLimit,
			Since:       s.eval.run.CreatedAt,
		})
		if err != nil {
			return waitEventMatch{}, false, fmt.Errorf("loop: read the events of a wait: %w", err)
		}
		if len(rows) == 0 {
			return waitEventMatch{}, false, nil
		}
		if err := s.prepare(); err != nil {
			return waitEventMatch{}, false, err
		}
		readCounts := map[string]int{}
		for idx := range rows {
			match, found, err := s.evaluate(rows[idx])
			if err != nil || found {
				return match, found, err
			}
			stream := strings.TrimSpace(rows[idx].Stream)
			readCounts[stream]++
			s.cursors[stream] = max(s.cursors[stream], rows[idx].Seq)
		}
		if !watchEventsReadMayBeTruncated(readCounts, LoopWatchEventPageLimit) {
			return waitEventMatch{}, false, nil
		}
	}
}

// prepare builds the filter namespace one time. A ledger without new events needs no definition and
// no output.
func (s *waitEventSearch) prepare() error {
	if s.prepared {
		return nil
	}
	if s.hydrate != nil {
		if err := s.hydrate(); err != nil {
			return err
		}
	}
	if watchEventsSubscriptionsHaveFilters(s.subscriptions) {
		namespace, err := waitRuntimeNamespace(s.eval, s.node, s.output, s.outputs)
		if err != nil {
			return err
		}
		s.namespace = namespace
	}
	s.prepared = true
	return nil
}

func (s *waitEventSearch) evaluate(row WatchEvent) (waitEventMatch, bool, error) {
	matched, event, terminal, err := rowMatchesWatchEventsSubscriptions(
		s.eval.resolved, s.contracts, s.amended, s.node, s.namespace, s.subscriptions, row,
		s.eval.gateEvaluations,
	)
	_, brokenFilter := errors.AsType[*predicateFailureError](err)
	if err == nil && terminal != nil {
		brokenFilter = true
		err = fmt.Errorf("%w: wait event filter cannot exit the loop", ErrValidation)
	}
	if brokenFilter && s.skipBrokenFilter != nil {
		s.skipBrokenFilter(row, err)
		return waitEventMatch{}, false, nil
	}
	if err != nil || !matched {
		return waitEventMatch{}, false, err
	}
	payload, err := json.Marshal(event.EventMap())
	if err != nil {
		return waitEventMatch{}, false, fmt.Errorf("loop: marshal wait event: %w", err)
	}
	if err := ValidateWaitPayload(s.expect, payload); err != nil {
		if _, mismatch := errors.AsType[*jsonschema.ValidationError](err); mismatch {
			return waitEventMatch{}, false, nil
		}
		return waitEventMatch{}, false, err
	}
	return waitEventMatch{event: event, payload: payload}, true, nil
}

func marshalWaitExpect(params dsl.WaitParams) (json.RawMessage, error) {
	if len(params.Expect) == 0 {
		return nil, nil
	}
	expect, err := json.Marshal(params.Expect)
	if err != nil {
		return nil, fmt.Errorf("loop: marshal wait expect: %w", err)
	}
	return expect, nil
}
