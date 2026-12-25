package compozysdk

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// ErrPanelResetRequired means that the next update must use Reset with a full panel.
var ErrPanelResetRequired = errors.New("The panel revision is unknown. Call Reset with a complete panel.")

// PanelSession publishes an update to one open view session. Declare view/patch
// in the extension's permissions before publishing updates.
type PanelSession interface {
	Patch(ops ...contracts.PatchOp) error
	Append(blockID string, items ...contracts.PanelItem) error
	Prepend(blockID string, items ...contracts.PanelItem) error
	ReplaceRange(blockID string, window contracts.PanelWindow, items []contracts.PanelItem) error
	Collection(update contracts.ViewCollection) error
	Reset(tree Panel) error
}

type panelSessionState struct {
	host     *HostAPI
	request  contracts.ViewOpenRequest
	handlers PanelHandlers
	cancel   context.CancelFunc

	mu            sync.Mutex
	revision      uint64
	resetRequired bool
	generation    uint64
}

type panelUpdates struct {
	state      *panelSessionState
	ctx        context.Context
	requestCtx context.Context
	generation uint64
	seq        int64
}

// WithPanelUpdateContext bounds requests from SDK-managed panel sessions by ctx.
// Closing the view still cancels its requests. Other implementations receive
// the unchanged PanelSession so existing adapters stay compatible.
func WithPanelUpdateContext(ctx context.Context, updates PanelSession) PanelSession {
	if session, ok := updates.(panelUpdates); ok {
		session.requestCtx = ctx
		return session
	}
	return updates
}

func (s panelUpdates) Patch(ops ...contracts.PatchOp) error {
	if len(ops) == 0 {
		return nil
	}
	return s.publish(contracts.ViewFrame{Patch: &contracts.ViewPatch{Ops: ops}})
}

func (s panelUpdates) Append(blockID string, items ...contracts.PanelItem) error {
	return s.feedUpdate(contracts.ViewCollection{Block: blockID, Op: "append"}, items)
}

func (s panelUpdates) Prepend(blockID string, items ...contracts.PanelItem) error {
	return s.feedUpdate(contracts.ViewCollection{Block: blockID, Op: "prepend"}, items)
}

func (s panelUpdates) ReplaceRange(blockID string, window contracts.PanelWindow, items []contracts.PanelItem) error {
	return s.feedUpdate(contracts.ViewCollection{
		Block: blockID, Op: "replace_range", FirstSeq: &window.First, LastSeq: &window.Last,
	}, items)
}

func (s panelUpdates) feedUpdate(update contracts.ViewCollection, items []contracts.PanelItem) error {
	update.Items = make([]json.RawMessage, len(items))
	for i, item := range items {
		raw, err := json.Marshal(item)
		if err != nil {
			return err
		}
		update.Items[i] = raw
	}
	return s.Collection(update)
}

func (s panelUpdates) Collection(update contracts.ViewCollection) error {
	if update.Items == nil {
		update.Items = []json.RawMessage{}
	}
	return s.publish(contracts.ViewFrame{Collection: &update})
}

func (s panelUpdates) Reset(tree Panel) error {
	return s.publish(contracts.ViewFrame{Payload: panelPayload(tree)})
}

func (s panelUpdates) publish(body contracts.ViewFrame) error {
	state := s.state
	state.mu.Lock()
	defer state.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}
	ctx := s.ctx
	if s.requestCtx != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(s.requestCtx)
		defer cancel()
		stop := context.AfterFunc(s.ctx, cancel)
		defer stop()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if state.resetRequired && body.Payload == nil {
		return ErrPanelResetRequired
	}
	if state.revision == 0 {
		return NewInvalidParamsError("panel updates require an initial frame", nil)
	}
	generation := s.generation
	if s.seq == 0 {
		generation = state.generation
	}
	frame := state.frame(state.revision+1, generation, s.seq)
	frame.Payload, frame.Patch, frame.Collection = body.Payload, body.Patch, body.Collection
	from := strconv.FormatUint(state.revision, 10)
	if frame.Patch != nil {
		frame.Patch.ViewID, frame.Patch.From, frame.Patch.To = state.request.View, from, frame.Revision
	}
	if frame.Collection != nil {
		frame.Collection.From = from
	}
	var result contracts.EmptyResult
	if err := state.host.Request(ctx, HostAPIMethod(contracts.HostAPIMethodViewPatch), frame, &result); err != nil {
		if panelRevisionUnknown(err) {
			// The host might have accepted the frame. Never reuse its revision.
			state.revision++
			state.resetRequired = true
			return errors.Join(ErrPanelResetRequired, err)
		}
		return err
	}
	state.resetRequired = false
	state.revision++
	return nil
}

func panelRevisionUnknown(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	rpc, ok := errors.AsType[*RPCError](err)
	if !ok {
		return false
	}
	var data struct {
		Code string `json:"code"`
	}
	return json.Unmarshal(rpc.Data, &data) == nil && data.Code == "view_revision_mismatch"
}

func (s *panelSessionState) frame(revision, generation uint64, seq int64) contracts.ViewFrame {
	handlers := []string{}
	if s.handlers.Event != nil {
		handlers = panelEvents
	}
	if s.handlers.Parts != nil {
		handlers = append(slices.Clone(handlers), panelPartEvent)
	}
	return contracts.ViewFrame{
		ViewSession: s.request.ViewSession, Revision: strconv.FormatUint(revision, 10),
		Generation: generation, InReplyTo: seq, Handlers: handlers,
	}
}

func panelPayload(tree Panel) *contracts.ViewPayload {
	return &contracts.ViewPayload{View: "v1", Panel: &tree}
}
