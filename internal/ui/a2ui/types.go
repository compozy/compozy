package a2ui

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Catalog and budget limits enforced by the host.
const (
	// MaxMessageBytes bounds one wire message.
	MaxMessageBytes = 32 * 1024
	// MaxComponents bounds the components carried by one surface.
	MaxComponents = 64
	// MaxDepth bounds the component tree depth.
	MaxDepth = 8
	// MaxExpandedNodes bounds the occurrences the renderer instantiates after
	// list templates and repeated child ids expand the component graph.
	MaxExpandedNodes = 512
	// MaxLiveSurfaces bounds concurrently live surfaces per session.
	MaxLiveSurfaces = 8
	// MaxSurfaceBytes bounds one folded surface payload.
	MaxSurfaceBytes = 128 * 1024
	// MaxActionContextBytes bounds one action context object.
	MaxActionContextBytes = 4 * 1024
	// MaxActions bounds the action registry a surface may declare.
	MaxActions = 32
	// MaxMessages bounds one tool call batch.
	MaxMessages = 16
)

// CreateSurface is the createSurface payload.
type CreateSurface struct {
	SurfaceID     string            `json:"surfaceId"`
	CatalogID     string            `json:"catalogId,omitempty"`
	SendDataModel bool              `json:"sendDataModel,omitempty"`
	Components    []json.RawMessage `json:"components,omitempty"`
	DataModel     json.RawMessage   `json:"dataModel,omitempty"`
	Metadata      *SurfaceMetadata  `json:"metadata,omitempty"`
}

// SurfaceMetadata is the createSurface metadata envelope.
type SurfaceMetadata struct {
	Extensions map[string]json.RawMessage `json:"extensions,omitempty"`
}

// UpdateComponents is the updateComponents payload.
type UpdateComponents struct {
	SurfaceID  string            `json:"surfaceId"`
	Components []json.RawMessage `json:"components"`
}

// UpdateDataModel is the updateDataModel payload.
type UpdateDataModel struct {
	SurfaceID string          `json:"surfaceId"`
	Path      string          `json:"path,omitempty"`
	Value     json.RawMessage `json:"value"`
}

// DeleteSurface is the deleteSurface payload.
type DeleteSurface struct {
	SurfaceID string `json:"surfaceId"`
}

// Message is one A2UI 1.0 agent-to-renderer envelope.
type Message struct {
	Version          string            `json:"version"`
	CreateSurface    *CreateSurface    `json:"createSurface,omitempty"`
	UpdateComponents *UpdateComponents `json:"updateComponents,omitempty"`
	UpdateDataModel  *UpdateDataModel  `json:"updateDataModel,omitempty"`
	DeleteSurface    *DeleteSurface    `json:"deleteSurface,omitempty"`
}

const (
	jsonKeyComponent = "component"
	jsonTypeArray    = "array"
)

const (
	messageKindCreateSurface    = "createSurface"
	messageKindUpdateComponents = "updateComponents"
	messageKindUpdateDataModel  = "updateDataModel"
	messageKindDeleteSurface    = "deleteSurface"
)

// Kind reports the envelope kind carried by the message.
func (m *Message) Kind() string {
	switch {
	case m == nil:
		return ""
	case m.CreateSurface != nil:
		return messageKindCreateSurface
	case m.UpdateComponents != nil:
		return messageKindUpdateComponents
	case m.UpdateDataModel != nil:
		return messageKindUpdateDataModel
	case m.DeleteSurface != nil:
		return messageKindDeleteSurface
	default:
		return ""
	}
}

// SurfaceID reports the surface the message targets.
func (m *Message) SurfaceID() string {
	switch {
	case m == nil:
		return ""
	case m.CreateSurface != nil:
		return strings.TrimSpace(m.CreateSurface.SurfaceID)
	case m.UpdateComponents != nil:
		return strings.TrimSpace(m.UpdateComponents.SurfaceID)
	case m.UpdateDataModel != nil:
		return strings.TrimSpace(m.UpdateDataModel.SurfaceID)
	case m.DeleteSurface != nil:
		return strings.TrimSpace(m.DeleteSurface.SurfaceID)
	default:
		return ""
	}
}

// Component is one entry of a surface component list.
type Component struct {
	ID   string
	Kind string
	Raw  json.RawMessage
}

// ActionSpec declares one action a surface accepts.
type ActionSpec struct {
	Params json.RawMessage `json:"params,omitempty"`
}

// ActionRegistry maps action names to their parameter schema.
type ActionRegistry map[string]ActionSpec

// Surface is the folded, deterministic state of one surface.
type Surface struct {
	ID         string
	CatalogID  string
	Revision   int
	Components []Component
	DataModel  any
	Actions    ActionRegistry
	Deleted    bool
	// Instance names one creation of the surface id. A deleted surface recreated
	// under the same id starts a new instance, so a renderer that kept the old
	// form values can tell the two apart.
	Instance string
}

// Component returns the component with id, when present.
func (s *Surface) Component(id string) (Component, bool) {
	if s == nil {
		return Component{}, false
	}
	for _, component := range s.Components {
		if component.ID == id {
			return component, true
		}
	}
	return Component{}, false
}

// Clone returns a deep-enough copy for an atomic apply.
func (s *Surface) Clone() *Surface {
	if s == nil {
		return nil
	}
	clone := &Surface{
		ID:        s.ID,
		CatalogID: s.CatalogID,
		Revision:  s.Revision,
		Deleted:   s.Deleted,
		Instance:  s.Instance,
	}
	clone.Components = make([]Component, len(s.Components))
	for i, component := range s.Components {
		clone.Components[i] = Component{
			ID:   component.ID,
			Kind: component.Kind,
			Raw:  append(json.RawMessage(nil), component.Raw...),
		}
	}
	if s.DataModel != nil {
		clone.DataModel = cloneJSON(s.DataModel)
	}
	if len(s.Actions) > 0 {
		clone.Actions = make(ActionRegistry, len(s.Actions))
		for name, spec := range s.Actions {
			clone.Actions[name] = ActionSpec{Params: append(json.RawMessage(nil), spec.Params...)}
		}
	}
	return clone
}

// Payload is the transcript data-part a projected surface renders from.
type Payload struct {
	SurfaceID  string            `json:"surface_id"`
	Revision   int               `json:"revision"`
	CatalogID  string            `json:"catalog_id,omitempty"`
	Instance   string            `json:"instance,omitempty"`
	Components []json.RawMessage `json:"components,omitempty"`
	DataModel  any               `json:"data_model,omitempty"`
	Deleted    bool              `json:"deleted,omitempty"`
}

// Payload renders the surface as the transcript part body.
func (s *Surface) Payload() Payload {
	payload := Payload{
		SurfaceID: s.ID,
		Revision:  s.Revision,
		CatalogID: s.CatalogID,
		Instance:  s.Instance,
		Deleted:   s.Deleted,
		DataModel: s.DataModel,
	}
	payload.Components = make([]json.RawMessage, 0, len(s.Components))
	for _, component := range s.Components {
		payload.Components = append(payload.Components, append(json.RawMessage(nil), component.Raw...))
	}
	return payload
}

// SurfaceRef is the durable parent-side reference to a hosted child session's
// surface. It carries identity and revision only; the child owns the content.
type SurfaceRef struct {
	ChildSessionID string `json:"child_session_id"`
	SurfaceID      string `json:"surface_id"`
	Revision       int    `json:"revision"`
	CatalogID      string `json:"catalog_id,omitempty"`
	Deleted        bool   `json:"deleted,omitempty"`
}

// Envelope is the durable event body for one accepted surface message.
type Envelope struct {
	SurfaceID string          `json:"surface_id"`
	Revision  int             `json:"revision"`
	CatalogID string          `json:"catalog_id,omitempty"`
	Message   json.RawMessage `json:"message"`
}

// Action is the renderer-to-agent action envelope.
type Action struct {
	Version string      `json:"version"`
	Action  ActionEvent `json:"action"`
}

// ActionEvent is the A2UI action body.
type ActionEvent struct {
	Name              string          `json:"name"`
	UserMessage       string          `json:"userMessage,omitempty"`
	SurfaceID         string          `json:"surfaceId"`
	SourceComponentID string          `json:"sourceComponentId"`
	Timestamp         string          `json:"timestamp"`
	Context           json.RawMessage `json:"context"`
}

// cloneJSON deep-copies a decoded JSON value.
func cloneJSON(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		clone := make(map[string]any, len(typed))
		for key, item := range typed {
			clone[key] = cloneJSON(item)
		}
		return clone
	case []any:
		clone := make([]any, len(typed))
		for i, item := range typed {
			clone[i] = cloneJSON(item)
		}
		return clone
	default:
		return value
	}
}

// jsonPointerParts splits a JSON Pointer into unescaped reference tokens.
func jsonPointerParts(pointer string) ([]string, bool) {
	pointer = strings.TrimSpace(pointer)
	if pointer == "" || pointer == "/" {
		return nil, true
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, false
	}
	raw := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	parts := make([]string, 0, len(raw))
	for _, token := range raw {
		unescaped := strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		parts = append(parts, unescaped)
	}
	return parts, true
}

// setPointer writes value at pointer and returns the new document root.
// A null value deletes the addressed key, matching A2UI updateDataModel.
func setPointer(root any, pointer string, value any) (any, error) {
	parts, ok := jsonPointerParts(pointer)
	if !ok {
		return nil, Errorf(ReasonInvalidValue, "path", "path must be a JSON Pointer")
	}
	if len(parts) == 0 {
		if value == nil {
			return map[string]any{}, nil
		}
		return value, nil
	}
	if root == nil {
		root = map[string]any{}
	}
	updated, err := setPointerAt(root, parts, value, pointer)
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func setPointerAt(node any, parts []string, value any, pointer string) (any, error) {
	key := parts[0]
	last := len(parts) == 1
	switch typed := node.(type) {
	case map[string]any:
		if last {
			if value == nil {
				delete(typed, key)
			} else {
				typed[key] = value
			}
			return typed, nil
		}
		child, exists := typed[key]
		if !exists || child == nil {
			child = map[string]any{}
		}
		updated, err := setPointerAt(child, parts[1:], value, pointer)
		if err != nil {
			return nil, err
		}
		typed[key] = updated
		return typed, nil
	case []any:
		index, err := strconv.Atoi(key)
		if err != nil || index < 0 {
			return nil, Errorf(ReasonInvalidValue, pointer, "array index %q is invalid", key)
		}
		if last {
			if value == nil {
				if index < len(typed) {
					typed = append(typed[:index], typed[index+1:]...)
				}
				return typed, nil
			}
			if index > len(typed) {
				return nil, Errorf(ReasonInvalidValue, pointer, "array index %q is out of range", key)
			}
			if index == len(typed) {
				return append(typed, value), nil
			}
			typed[index] = value
			return typed, nil
		}
		if index >= len(typed) {
			return nil, Errorf(ReasonInvalidValue, pointer, "array index %q is out of range", key)
		}
		updated, err := setPointerAt(typed[index], parts[1:], value, pointer)
		if err != nil {
			return nil, err
		}
		typed[index] = updated
		return typed, nil
	default:
		replacement := map[string]any{}
		updated, err := setPointerAt(replacement, parts, value, pointer)
		if err != nil {
			return nil, err
		}
		return updated, nil
	}
}
