package extensionpkg

import (
	"bytes"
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
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcriptblock"
)

const componentRenderTimeout = 3 * time.Second

var (
	ErrComponentUnknown       = errors.New("component_unknown")
	ErrComponentPropsInvalid  = errors.New("component_props_invalid")
	ErrComponentRenderTimeout = errors.New("component_render_timeout")
)

type ComponentRenderRequest = extensioncontract.ComponentRenderRequest
type ComponentContext = extensioncontract.ComponentContext

func (m *Manager) RenderComponent(
	ctx context.Context,
	key InstanceKey,
	request ComponentRenderRequest,
) (transcriptblock.Block, error) {
	var block transcriptblock.Block
	if ctx == nil {
		return block, ErrContextRequired
	}
	if m == nil {
		return block, ErrManagerRequired
	}
	if len(request.Props) > transcriptblock.MaxPropsSize {
		return block, fmt.Errorf("%w: /: exceeds 64 KiB", ErrComponentPropsInvalid)
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(request.Props))
	props, isObject := value.(map[string]any)
	if err != nil || !isObject {
		return block, fmt.Errorf("%w: /: expected object", ErrComponentPropsInvalid)
	}

	callCtx, cancel := context.WithTimeout(ctx, componentRenderTimeout)
	defer cancel()
	block, err = m.callComponentRenderer(callCtx, key, request, props)
	if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
		return transcriptblock.Block{}, fmt.Errorf("%w: %w", ErrComponentRenderTimeout, callCtx.Err())
	}
	return block, err
}

func (m *Manager) callComponentRenderer(
	ctx context.Context,
	key InstanceKey,
	request ComponentRenderRequest,
	props map[string]any,
) (transcriptblock.Block, error) {
	var block transcriptblock.Block
	runtimeKey, err := m.ensureProfileRuntime(ctx, key)
	if err != nil {
		return block, err
	}
	release, err := m.viewCallGates.acquire(ctx, runtimeKey)
	if err != nil {
		return block, err
	}
	defer release()

	const method = extensionprotocol.ExtensionServiceMethodComponentRender
	process, name, err := m.extensionServiceProcessForRuntime(runtimeKey, method)
	if err != nil {
		return block, err
	}
	schema, err := m.transcriptComponentSchema(runtimeKey, process, request.Component)
	if err != nil {
		return block, err
	}
	compiled, err := compileTranscriptPropsSchema(schema)
	if err != nil {
		return block, fmt.Errorf("%w: %w", ErrComponentPropsInvalid, err)
	}
	if err := compiled.Validate(props); err != nil {
		return block, formatComponentPropsError(err)
	}

	var response struct {
		Block json.RawMessage `json:"block"`
	}
	if err := process.Call(ctx, string(method), request, &response); err != nil {
		return block, fmt.Errorf("extension: render component via %q: %w", name, err)
	}
	block, err = transcriptblock.Decode(response.Block, transcriptblock.Options{})
	block.Footer = ""
	return block, err
}

func (m *Manager) transcriptComponentSchema(
	key InstanceKey,
	process processHandle,
	id string,
) (json.RawMessage, error) {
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
		return nil, toolspkg.ErrToolUnavailable
	}
	if extension.manifest != nil && extension.manifest.Resources.Transcript != nil {
		for _, component := range extension.manifest.Resources.Transcript.Components {
			if component.ID == id {
				return component.PropsSchema, nil
			}
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrComponentUnknown, id)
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
