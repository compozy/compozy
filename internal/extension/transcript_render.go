package extensionpkg

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcriptblock"
)

const componentRenderTimeout = 3 * time.Second

var (
	ErrComponentExtensionInactive    = errors.New("component_extension_inactive")
	ErrComponentExtensionUnavailable = errors.New("component_extension_unavailable")
	ErrComponentUnknown              = errors.New("component_unknown")
	ErrComponentPropsInvalid         = errors.New("component_props_invalid")
	ErrComponentRenderTimeout        = errors.New("component_render_timeout")
)

type ComponentRenderRequest = extensioncontract.ComponentRenderRequest
type ComponentContext = extensioncontract.ComponentContext

// ComponentRenderSnapshot identifies the running extension that produced a block.
type ComponentRenderSnapshot struct {
	Block            transcriptblock.Block
	ExtensionVersion string
	Title            string
	Live             bool
}

func (m *Manager) RenderComponent(
	ctx context.Context,
	key InstanceKey,
	request ComponentRenderRequest,
) (transcriptblock.Block, error) {
	snapshot, err := m.RenderComponentSnapshot(ctx, key, request)
	return snapshot.Block, err
}

func (m *Manager) RenderComponentSnapshot(
	ctx context.Context,
	key InstanceKey,
	request ComponentRenderRequest,
) (ComponentRenderSnapshot, error) {
	var snapshot ComponentRenderSnapshot
	if ctx == nil {
		return snapshot, ErrContextRequired
	}
	if m == nil {
		return snapshot, ErrManagerRequired
	}
	props, err := decodeComponentProps(request.Props)
	if err != nil {
		return snapshot, err
	}

	callCtx, cancel := context.WithTimeout(ctx, componentRenderTimeout)
	defer cancel()
	snapshot, err = m.callComponentRenderer(callCtx, key, request, props)
	if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
		return snapshot, fmt.Errorf("%w: %w", ErrComponentRenderTimeout, callCtx.Err())
	}
	return snapshot, err
}

func (m *Manager) callComponentRenderer(
	ctx context.Context,
	key InstanceKey,
	request ComponentRenderRequest,
	props map[string]any,
) (ComponentRenderSnapshot, error) {
	var snapshot ComponentRenderSnapshot
	if m.registry != nil {
		enabled, err := m.registry.IsEnabledForProfileContext(
			ctx,
			key.Name,
			cmp.Or(key.ProfileID, store.DefaultProfileID),
		)
		if err != nil {
			return snapshot, err
		}
		if !enabled {
			return snapshot, ErrComponentExtensionInactive
		}
	}
	runtimeKey, err := m.ensureProfileRuntime(ctx, key)
	if err != nil {
		return snapshot, err
	}
	release, err := m.viewCallGates.acquire(ctx, runtimeKey)
	if err != nil {
		return snapshot, err
	}
	defer release()

	const method = extensionprotocol.ExtensionServiceMethodComponentRender
	process, resolved, err := m.extensionServiceProcessForRuntime(runtimeKey, method)
	if err != nil {
		return snapshot, err
	}
	component, version, err := m.transcriptComponentForProcess(runtimeKey, process, request.Component)
	if err != nil {
		return snapshot, err
	}
	snapshot.ExtensionVersion, snapshot.Title, snapshot.Live = version, component.Title, component.Live
	if request.Context.Origin == transcriptblock.OriginAgent {
		if err := validateAgentComponentArgs(component, props); err != nil {
			return snapshot, err
		}
	}
	if err := validateComponentPropsSchema(component.PropsSchema, props); err != nil {
		return snapshot, err
	}

	var response struct {
		Block json.RawMessage `json:"block"`
	}
	if err := process.Call(ctx, string(method), request, &response); err != nil {
		return snapshot, fmt.Errorf("extension: render component via %q: %w", resolved.Name, err)
	}
	snapshot.Block, err = transcriptblock.Decode(response.Block, transcriptblock.Options{})
	snapshot.Block.Footer = ""
	return snapshot, err
}

func (m *Manager) transcriptComponentForProcess(
	key InstanceKey,
	process processHandle,
	id string,
) (extensioncontract.TranscriptComponent, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	extension := m.instanceLocked(key)
	if extension == nil && !key.IsGlobal() {
		extension = m.extensions[key.Name]
	}
	if extension == nil || extension.process != process || !extension.active || extension.initialize == nil ||
		!slices.Contains(
			extension.initialize.AcceptedCapabilities.Provides,
			extensionprotocol.CapabilityProvideTranscriptComponentProvider,
		) {
		return extensioncontract.TranscriptComponent{}, "", toolspkg.ErrToolUnavailable
	}
	if extension.manifest != nil && extension.manifest.Resources.Transcript != nil {
		for _, component := range extension.manifest.Resources.Transcript.Components {
			if component.ID == id {
				return component, extension.manifest.Version, nil
			}
		}
	}
	return extensioncontract.TranscriptComponent{}, "", fmt.Errorf("%w: %q", ErrComponentUnknown, id)
}

func decodeComponentProps(raw json.RawMessage) (map[string]any, error) {
	if len(raw) > transcriptblock.MaxPropsSize {
		return nil, fmt.Errorf("%w: /: exceeds 64 KiB", ErrComponentPropsInvalid)
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	props, ok := value.(map[string]any)
	if err != nil || !ok {
		return nil, fmt.Errorf("%w: /: expected object", ErrComponentPropsInvalid)
	}
	return props, nil
}

func validateComponentPropsSchema(schema json.RawMessage, props map[string]any) error {
	compiled, err := compileTranscriptPropsSchema(schema)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrComponentPropsInvalid, err)
	}
	if err := compiled.Validate(props); err != nil {
		return formatComponentPropsError(err)
	}
	return nil
}

func compileTranscriptPropsSchema(schema json.RawMessage) (*jsonschema.Schema, error) {
	const schemaURL = "https://compozy.invalid/transcript-component-props.json"
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	if err := compiler.AddResource(schemaURL, document); err != nil {
		return nil, err
	}
	return compiler.Compile(schemaURL)
}

func formatComponentPropsError(err error) error {
	validation, ok := errors.AsType[*jsonschema.ValidationError](err)
	if !ok {
		return fmt.Errorf("%w: %w", ErrComponentPropsInvalid, err)
	}
	issue := validation.DetailedOutput()
	for len(issue.Errors) > 0 {
		issue = &issue.Errors[0]
	}
	pointer := issue.InstanceLocation
	if pointer == "" {
		pointer = "/"
	}
	if issue.Error == nil {
		return fmt.Errorf("%w: %s: props do not match the component schema", ErrComponentPropsInvalid, pointer)
	}
	if mismatch, ok := issue.Error.Kind.(*kind.Type); ok {
		return fmt.Errorf(
			"%w: %s: expected %s, got %s",
			ErrComponentPropsInvalid,
			pointer,
			strings.Join(mismatch.Want, " or "),
			mismatch.Got,
		)
	}
	return fmt.Errorf("%w: %s: %s", ErrComponentPropsInvalid, pointer, issue.Error)
}
