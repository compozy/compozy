package tools

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
)

var ErrApprovalNoLongerValid = errors.New("approval_no_longer_valid")

var ErrApprovalUnauthorized = errors.New("the caller cannot decide this approval")

type EditableField = toolcatalog.EditableField

type ApprovalResolution struct {
	AllowAlways bool `json:"allow_always,omitempty"`
	edit        *approvedEdit
	Outcome     ApprovalOutcome            `json:"outcome"`
	Edits       map[string]json.RawMessage `json:"edits,omitempty"`
	Note        string                     `json:"note,omitempty"`
	DecidedBy   string                     `json:"decided_by,omitempty"`
}

type ApprovalFilter struct {
	InstanceID string
	SessionID  string
	State      string
}

type RecoverableApprovalCoordinator interface {
	HeldApprovalCoordinator
	PrepareRecovery(context.Context) (func(), error)
}

type HeldApprovalCoordinator interface {
	ApprovalCoordinator
	ResolveWith(context.Context, string, ApprovalResolution) error
	List(context.Context, ApprovalFilter) ([]ApprovalStatus, error)
}

type HeldApprovalStore interface {
	ApprovalPendingStore
	ResolveHeldApproval(context.Context, string, ApprovalResolution, time.Time) (ApprovalStatus, error)
	ListHeldApprovals(context.Context, ApprovalFilter) ([]ApprovalStatus, error)
	ClaimHostedApproval(context.Context, string, time.Time) error
}

type ApprovalCoordinatorOption func(*asyncApprovalCoordinator)

func WithApprovalWakeChanged(notify func()) ApprovalCoordinatorOption {
	return func(c *asyncApprovalCoordinator) { c.wakeChanged = notify }
}

// WithHeldApprovalResolved signals a committed decision before any hosted execution.
func WithHeldApprovalResolved(notify func()) ApprovalCoordinatorOption {
	return func(c *asyncApprovalCoordinator) { c.heldResolved = notify }
}

func (c *asyncApprovalCoordinator) notifyHeldResolution(origin ApprovalOrigin) {
	if origin.Held() && c.heldResolved != nil {
		c.heldResolved()
	}
}

func WithApprovalObserver(observer func(context.Context, ApprovalStatus)) ApprovalCoordinatorOption {
	return func(c *asyncApprovalCoordinator) { c.observer = observer }
}

func (c *asyncApprovalCoordinator) SetHeldAuthorizer(
	authorize func(context.Context, *ApprovalStatus, ApprovalResolution) error,
) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.authorize = authorize
}

func (c *asyncApprovalCoordinator) notifyWake() {
	if c.wakeChanged != nil {
		c.wakeChanged()
	}
}

func (c *asyncApprovalCoordinator) startWorker(run func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() == nil {
		c.wg.Go(run)
	}
}

// Provider handoff can hold the session lock. Deliver hooks outside the handoff.
func (c *asyncApprovalCoordinator) observe(status *ApprovalStatus) {
	if c.observer != nil && status.Origin.Held() {
		snapshot := cloneApprovalStatus(status)
		c.startWorker(func() {
			ctx, cancel := context.WithTimeout(WithApprovalProfile(c.ctx, snapshot.ProfileID), time.Minute)
			defer cancel()
			c.observer(ctx, snapshot)
		})
	}
}

func (o ApprovalOrigin) Held() bool {
	return o == ApprovalOriginHostedTool || o == ApprovalOriginProviderRequest
}

// HeldInputDigest preserves provider numbers and normalizes JSON object key order.
func HeldInputDigest(input json.RawMessage) (string, error) {
	ordered, err := jsontext.AppendFormat(nil, input, jsontext.ReorderRawObjects(true))
	if err != nil {
		return "", fmt.Errorf("%w: invalid held input", ErrApprovalInvalid)
	}
	return ApprovalInputDigest(ordered, "")
}

// CannotDeferApproval checks decoded strings, including nested and escaped credentials.
func CannotDeferApproval(input json.RawMessage) bool {
	decoder := json.NewDecoder(strings.NewReader(string(input)))
	decoder.UseNumber()
	var value any
	if !json.Valid(input) || decoder.Decode(&value) != nil {
		return true
	}
	return containsApprovalSecret(value)
}

func containsApprovalSecret(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if redact.IsSensitiveKey(key) || redact.String(key) != key || containsApprovalSecret(item) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, containsApprovalSecret)
	case string:
		return redact.String(v) != v
	}
	return false
}

func (r *ApprovalRequest) prepareHeld() error {
	if !r.Origin.Held() {
		if r.SessionID != "" || r.InstanceID != "" || r.Target.Kind == ApprovalTargetProviderAction {
			return ErrApprovalInvalid
		}
		return nil
	}
	if strings.TrimSpace(r.SessionID) == "" || strings.TrimSpace(r.InstanceID) == "" {
		return ErrApprovalInvalid
	}
	if err := r.prepareHeldTarget(); err != nil {
		return err
	}
	if strings.TrimSpace(r.ExecutorKey) == "" || len(r.OriginalArgs) > 0 {
		return ErrApprovalInvalid
	}
	return r.prepareHeldInput()
}

func (r *ApprovalRequest) prepareHeldTarget() error {
	if r.Origin == ApprovalOriginHostedTool {
		if r.Target.Kind != ApprovalTargetTool || r.Target.ToolID == ToolIDTerminalRequestInput {
			return ErrApprovalInvalid
		}
		if r.ExecutorKey == "" {
			r.ExecutorKey = string(r.Target.ToolID)
		}
		if r.ExecutorKey != string(r.Target.ToolID) {
			return ErrApprovalInvalid
		}
	} else if r.Target.Kind != ApprovalTargetProviderAction || len(r.EditableInput) != 0 ||
		strings.TrimSpace(string(r.Args)) == "null" {
		return ErrApprovalInvalid
	}
	return nil
}

func (r *ApprovalRequest) prepareHeldInput() error {
	digest, err := HeldInputDigest(r.Args)
	if err != nil {
		return err
	}
	if CannotDeferApproval(r.Args) {
		return ErrCannotDeferSecrets
	}
	if r.InputDigest != "" && r.InputDigest != digest ||
		r.Origin == ApprovalOriginHostedTool && r.RequestDigest != "" && r.RequestDigest != digest {
		return ErrApprovalInvalid
	}
	if r.RequestDigest == "" {
		r.RequestDigest = digest
	}
	if r.InputDigest == "" {
		r.InputDigest = digest
	}
	return nil
}

func (c *asyncApprovalCoordinator) List(ctx context.Context, f ApprovalFilter) ([]ApprovalStatus, error) {
	profile, err := ApprovalProfile(ctx)
	if err != nil {
		return nil, err
	}
	if f.State == "" {
		f.State = string(ApprovalPending)
	}
	if f.State != "all" && f.State != string(ApprovalPending) &&
		validateApprovalOutcome(ApprovalOutcome(f.State)) != nil {
		return nil, ErrApprovalInvalid
	}
	store, ok := c.store.(HeldApprovalStore)
	if !ok {
		return nil, ErrApprovalInvalid
	}
	rows, err := store.ListHeldApprovals(ctx, f)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		row := &rows[i]
		if row.ProfileID != profile || !row.Origin.Held() {
			return nil, ErrApprovalNotFound
		}
		rows[i] = cloneApprovalStatus(row)
	}
	return rows, nil
}

func (c *asyncApprovalCoordinator) authorizeResolution(
	ctx context.Context,
	current *ApprovalStatus,
	resolution ApprovalResolution,
) error {
	if resolution.DecidedBy == approvalActorHuman {
		return nil
	}
	actor, ok := strings.CutPrefix(resolution.DecidedBy, "session:")
	if !ok || strings.TrimSpace(actor) == "" || !current.Origin.Held() || resolution.Outcome == ApprovalTimedOut ||
		(actor == current.SessionID && resolution.Outcome != ApprovalCanceled) {
		return ErrApprovalUnauthorized
	}
	c.mu.Lock()
	authorize := c.authorize
	c.mu.Unlock()
	if authorize == nil {
		return ErrApprovalUnauthorized
	}
	snapshot := cloneApprovalStatus(current)
	return authorize(ctx, &snapshot, resolution)
}
