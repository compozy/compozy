package a2ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Applied is one accepted message and the surface state it produced.
type Applied struct {
	Envelope Envelope
	Message  *Message
	Surface  *Surface
}

// EventID is the deterministic durable event id for one accepted message.
//
// The epoch scopes the id to one transcript generation. A conversation rewind
// archives the suffix that owned `surface:<id>:<revision>` and restarts the
// surface at revision 1, so the same id would address an archived row whose
// archived flag and timestamp differ. The archived ledger stays intact and a
// recreated surface after a rewind gets its own namespace, so the agent can
// reuse a surface id without colliding with the removed history.
func EventID(epoch int64, surfaceID string, revision int) string {
	return fmt.Sprintf("surface:e%d:%s:%d", epoch, surfaceID, revision)
}

// SurfaceRefEventID is the deterministic parent-side event id for one accepted
// child surface message. A retried publish appends nothing new.
//
// The epoch scopes the id to one child transcript generation, so a child
// conversation that is cleared and recreates the same surface at the same
// revision is a new reference instead of a duplicate of the removed one.
func SurfaceRefEventID(epoch int64, childSessionID, surfaceID string, revision int) string {
	return fmt.Sprintf("surface-ref:e%d:%s:%s:%d", epoch, childSessionID, surfaceID, revision)
}

// SurfaceRefEventEpoch reads the child transcript generation a reference event
// id belongs to. An id without the epoch prefix predates the scoped identity
// and belongs to generation zero.
func SurfaceRefEventEpoch(eventID string) int64 {
	rest, ok := strings.CutPrefix(strings.TrimSpace(eventID), "surface-ref:e")
	if !ok {
		return 0
	}
	digits, _, ok := strings.Cut(rest, ":")
	if !ok {
		return 0
	}
	epoch, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || epoch < 0 {
		return 0
	}
	return epoch
}

// ApplyBatch validates every message, folds it into surface state, and returns
// the accepted envelopes. Nothing is returned unless the whole batch is valid.
func (v *Validator) ApplyBatch(
	current map[string]*Surface,
	messages []json.RawMessage,
) ([]Applied, map[string]*Surface, error) {
	if len(messages) == 0 {
		return nil, nil, Errorf(ReasonInvalidMessage, "/messages", "messages must not be empty")
	}
	if len(messages) > MaxMessages {
		return nil, nil, Errorf(
			ReasonBudgetExceeded,
			"/messages",
			"%d messages exceed the %d limit",
			len(messages),
			MaxMessages,
		)
	}
	working := make(map[string]*Surface, len(current))
	for id, surface := range current {
		working[id] = surface.Clone()
	}
	type decodedMessage struct {
		message *Message
		raw     json.RawMessage
	}
	decoded := make([]decodedMessage, 0, len(messages))
	for index, raw := range messages {
		message, _, err := v.Validate(raw)
		if err != nil {
			return nil, nil, prefixPath(err, fmt.Sprintf("/messages/%d", index))
		}
		decoded = append(decoded, decodedMessage{message: message, raw: raw})
	}
	applied := make([]Applied, 0, len(messages))
	touched := make(map[string]*Surface, len(messages))
	for index, entry := range decoded {
		message := entry.message
		surfaceID := message.SurfaceID()
		previous := working[surfaceID]
		next, err := v.applyMessage(previous, message)
		if err != nil {
			return nil, nil, prefixPath(err, fmt.Sprintf("/messages/%d", index))
		}
		working[surfaceID] = next
		touched[surfaceID] = next
		applied = append(applied, Applied{
			Envelope: Envelope{
				SurfaceID: surfaceID,
				Revision:  next.Revision,
				CatalogID: next.CatalogID,
				Message:   append(json.RawMessage(nil), entry.raw...),
			},
			Message: message,
			Surface: next,
		})
	}
	live := 0
	for _, surface := range working {
		if surface != nil && !surface.Deleted {
			live++
		}
	}
	for _, surface := range touched {
		if err := v.validateSurfaceState(surface, live); err != nil {
			return nil, nil, err
		}
	}
	return applied, working, nil
}

// ApplyStored folds one durable message without the admission-only final-state
// check. A batch may create a surface before its components arrive, so replay
// has to accept the same intermediate states admission accepted; the committed
// result is validated once after the fold with ValidateSurfaceState.
func (v *Validator) ApplyStored(
	current map[string]*Surface,
	raw json.RawMessage,
) (*Applied, map[string]*Surface, error) {
	message, _, err := v.Validate(raw)
	if err != nil {
		return nil, nil, err
	}
	working := make(map[string]*Surface, len(current))
	for id, surface := range current {
		working[id] = surface.Clone()
	}
	surfaceID := message.SurfaceID()
	next, err := v.applyMessage(working[surfaceID], message)
	if err != nil {
		return nil, nil, err
	}
	working[surfaceID] = next
	return &Applied{
		Envelope: Envelope{
			SurfaceID: surfaceID,
			Revision:  next.Revision,
			CatalogID: next.CatalogID,
			Message:   append(json.RawMessage(nil), raw...),
		},
		Message: message,
		Surface: next,
	}, working, nil
}

func (v *Validator) applyMessage(previous *Surface, message *Message) (*Surface, error) {
	switch message.Kind() {
	case messageKindCreateSurface:
		return v.applyCreate(previous, message)
	case messageKindUpdateComponents:
		next, err := requireLiveSurface(previous, message.SurfaceID())
		if err != nil {
			return nil, err
		}
		for index, rawComponent := range message.UpdateComponents.Components {
			component, err := decodeComponent(rawComponent)
			if err != nil {
				return nil, prefixPath(err, fmt.Sprintf("/updateComponents/components/%d", index))
			}
			next.Components = upsertComponent(next.Components, component)
		}
		next.Revision++
		return next, nil
	case messageKindUpdateDataModel:
		next, err := requireLiveSurface(previous, message.SurfaceID())
		if err != nil {
			return nil, err
		}
		var value any
		if len(message.UpdateDataModel.Value) > 0 {
			if err := json.Unmarshal(message.UpdateDataModel.Value, &value); err != nil {
				return nil, Errorf(ReasonInvalidValue, "/updateDataModel/value", "value must be JSON")
			}
		}
		updated, err := setPointer(next.DataModel, message.UpdateDataModel.Path, value)
		if err != nil {
			return nil, err
		}
		next.DataModel = updated
		next.Revision++
		return next, nil
	case messageKindDeleteSurface:
		next, err := requireLiveSurface(previous, message.SurfaceID())
		if err != nil {
			return nil, err
		}
		next.Deleted = true
		next.Revision++
		// A tombstone keeps identity and revision only: the payload is no longer
		// renderable and retaining it would grow the cache with deleted content.
		next.Components = nil
		next.DataModel = nil
		next.Actions = nil
		return next, nil
	default:
		return nil, Errorf(ReasonInvalidMessage, "", "unsupported message kind")
	}
}

func (v *Validator) applyCreate(previous *Surface, message *Message) (*Surface, error) {
	if previous != nil && !previous.Deleted {
		return nil, Errorf(
			ReasonIntegrityError,
			"/createSurface/surfaceId",
			"surface %q already exists; delete it before recreating",
			previous.ID,
		)
	}
	create := message.CreateSurface
	registry, err := actionRegistryFromMetadata(create.Metadata)
	if err != nil {
		return nil, err
	}
	catalogID := strings.TrimSpace(create.CatalogID)
	if catalogID == "" {
		catalogID = CatalogID
	}
	revision := 1
	instance := ""
	if previous != nil {
		revision = previous.Revision + 1
		// A recreated surface under the same id starts a new instance: the old
		// renderer kept its form values, so the two must not share an identity.
		instance = previous.Instance
	}
	if instance == "" {
		instance = fmt.Sprintf("%s:%d", create.SurfaceID, revision)
	}
	surface := &Surface{
		ID:        create.SurfaceID,
		CatalogID: catalogID,
		Revision:  revision,
		Actions:   registry,
		Instance:  instance,
	}
	if len(create.DataModel) > 0 {
		var dataModel any
		if err := json.Unmarshal(create.DataModel, &dataModel); err != nil {
			return nil, Errorf(ReasonInvalidValue, "/createSurface/dataModel", "dataModel must be a JSON object")
		}
		surface.DataModel = dataModel
	}
	for index, rawComponent := range create.Components {
		component, err := decodeComponent(rawComponent)
		if err != nil {
			return nil, prefixPath(err, fmt.Sprintf("/createSurface/components/%d", index))
		}
		surface.Components = upsertComponent(surface.Components, component)
	}
	return surface, nil
}

// upsertKeyed keeps the pending component list on the surface under an internal key.
// Components are stored as an ordered slice; upsert replaces in place or appends.
func upsertComponent(components []Component, component Component) []Component {
	for index, existing := range components {
		if existing.ID == component.ID {
			components[index] = component
			return components
		}
	}
	return append(components, component)
}

func decodeComponent(raw json.RawMessage) (Component, error) {
	var object struct {
		ID        string `json:"id"`
		Component string `json:"component"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		return Component{}, Errorf(ReasonInvalidMessage, "", "component must be a JSON object")
	}
	if strings.TrimSpace(object.ID) == "" || strings.TrimSpace(object.Component) == "" {
		return Component{}, Errorf(ReasonInvalidMessage, "", "component id and type are required")
	}
	return Component{
		ID:   object.ID,
		Kind: object.Component,
		Raw:  append(json.RawMessage(nil), raw...),
	}, nil
}

func requireLiveSurface(surface *Surface, surfaceID string) (*Surface, error) {
	if surface == nil {
		return nil, Errorf(
			ReasonInvalidMessage,
			"",
			"surface %q does not exist; send createSurface first",
			surfaceID,
		)
	}
	if surface.Deleted {
		return nil, Errorf(
			ReasonInvalidMessage,
			"",
			"surface %q was deleted; send createSurface first",
			surfaceID,
		)
	}
	return surface.Clone(), nil
}

func prefixPath(err error, prefix string) error {
	var named *Error
	named, ok := errors.AsType[*Error](err)
	if !ok {
		return err
	}
	if named.Path == "" {
		named.Path = prefix
	} else {
		named.Path = prefix + named.Path
	}
	return err
}
