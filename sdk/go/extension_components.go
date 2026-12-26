package compozysdk

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/transcript"
)

const (
	// CapabilityProvideTranscriptComponentProvider advertises transcript component rendering.
	CapabilityProvideTranscriptComponentProvider = "transcript.component_provider"
	// ExtensionServiceMethodComponentRender identifies the transcript render request.
	ExtensionServiceMethodComponentRender = "component/render"
	// TranscriptComponentsFloor is the minimum daemon version for transcript components.
	TranscriptComponentsFloor = contracts.TranscriptComponentsFloor
)

// TranscriptConfig declares transcript components in the extension manifest.
type TranscriptConfig = contracts.TranscriptConfig

// TranscriptComponent describes one component in a transcript.
type TranscriptComponent = contracts.TranscriptComponent

// ComponentRenderRequest supplies the props and context of a component instance.
type ComponentRenderRequest = contracts.ComponentRenderRequest

// ComponentContext identifies the session and tool that own a component.
type ComponentContext = contracts.ComponentContext

// ComponentHandler renders a request as a static transcript block.
type ComponentHandler func(context.Context, ComponentRenderRequest) (transcript.Block, error)

var componentIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Component registers a transcript renderer before initialization.
func (e *Extension) Component(id string, handler ComponentHandler) error {
	if e == nil {
		return NewInternalError("extension is required")
	}
	if !componentIDPattern.MatchString(id) || handler == nil {
		return NewInvalidParamsError("a lowercase component id and handler are required", nil)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.initialized {
		return NewInvalidParamsError("extension registration is closed after initialize", nil)
	}
	if _, found := e.componentHandlers[id]; found {
		return NewInvalidParamsError("component already registered: "+id, nil)
	}
	if len(e.componentHandlers) == 0 {
		if e.handlers[ExtensionServiceMethodComponentRender] != nil {
			return NewInvalidParamsError("component/render is already registered", nil)
		}
		e.componentHandlers = make(map[string]ComponentHandler)
		e.handlers[ExtensionServiceMethodComponentRender] = func(
			ctx context.Context, _ ExtensionContext, params json.RawMessage,
		) (any, error) {
			return e.renderComponent(ctx, params)
		}
		e.transport.Handle(ExtensionServiceMethodComponentRender, e.dispatch)
		e.definition.Capabilities.Provides = normalizeStrings(
			append(slices.Clone(e.definition.Capabilities.Provides), CapabilityProvideTranscriptComponentProvider),
		)
	}
	e.componentHandlers[id] = handler
	return nil
}

func (e *Extension) renderComponent(ctx context.Context, params json.RawMessage) (any, error) {
	var request ComponentRenderRequest
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, NewInvalidParamsError("component/render params must be an object", nil)
	}
	var props map[string]json.RawMessage
	if err := json.Unmarshal(request.Props, &props); err != nil || props == nil {
		return nil, NewInvalidParamsError("component/render props must be an object", nil)
	}
	switch request.Context.Origin {
	case contracts.TranscriptOriginTool, contracts.TranscriptOriginAgent, contracts.TranscriptOriginPreview:
	default:
		return nil, NewInvalidParamsError("component/render requires a valid origin", nil)
	}
	e.mu.RLock()
	handler := e.componentHandlers[request.Component]
	e.mu.RUnlock()
	if handler == nil {
		return nil, NewInvalidParamsError("unknown transcript component: "+request.Component, nil)
	}
	block, err := handler(ctx, request)
	if err != nil {
		return nil, err
	}
	return contracts.ComponentRenderResponse{Block: block}, nil
}

func cloneTranscriptConfig(src *TranscriptConfig) *TranscriptConfig {
	if src == nil {
		return nil
	}
	dst := &TranscriptConfig{Components: slices.Clone(src.Components)}
	for i := range dst.Components {
		component := &dst.Components[i]
		component.Args = slices.Clone(component.Args)
		component.PropsSchema = slices.Clone(component.PropsSchema)
	}
	return dst
}

func describeTranscriptFloor(floor string, config *TranscriptConfig) string {
	if config != nil && versionCoreLess(floor, TranscriptComponentsFloor) {
		return TranscriptComponentsFloor
	}
	return floor
}
