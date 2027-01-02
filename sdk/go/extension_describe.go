package compozysdk

import (
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const describeArgument = "__describe"

// AutomationTemplateDeclaration supplies a sample and filters for a registered reader.
type AutomationTemplateDeclaration = contracts.AutomationTemplateDeclaration

// Describe returns the deterministic build-time contract assembled from SDK registrations.
func (e *Extension) Describe() (contracts.DescribePayload, error) {
	if e == nil {
		return contracts.DescribePayload{}, NewInternalError("extension is required")
	}

	e.mu.RLock()
	defer e.mu.RUnlock()
	if err := e.definition.validate(); err != nil {
		return contracts.DescribePayload{}, err
	}
	if strings.TrimSpace(e.definition.Subprocess.Command) == "" {
		return contracts.DescribePayload{}, NewInvalidParamsError("subprocess command is required", nil)
	}

	tools := e.describeToolsLocked()

	permissions := make([]string, 0, len(e.definition.Permissions.Requires))
	for _, method := range e.definition.Permissions.Requires {
		permissions = append(permissions, string(method))
	}

	inputs := normalizeDescribeInputs(e.definition.Inputs)
	return contracts.DescribePayload{
		Name:        strings.TrimSpace(e.definition.Name),
		Version:     strings.TrimSpace(e.definition.Version),
		Description: strings.TrimSpace(e.definition.Description),
		Provides:    requiredStringList(e.definition.Capabilities.Provides),
		Permissions: requiredStringList(permissions),
		RequiresEnv: normalizeStrings(e.definition.RequiresEnv),
		Inputs:      inputs,
		Profiles:    normalizeDescribeProfiles(e.definition.Profiles),
		Resources: contracts.DescribeResources{
			PrecheckKinds:    slices.Clone(e.definition.Resources.PrecheckKinds),
			TriggerTemplates: cloneAutomationTemplates(e.definition.Resources.TriggerTemplates),
			Skills:           normalizeDescribeResourcePaths(e.definition.Resources.Skills),
			Loops:            normalizeDescribeResourcePaths(e.definition.Resources.Loops),
			Agents:           normalizeDescribeResourcePaths(e.definition.Resources.Agents),
			Automation:       normalizeDescribeResourcePaths(e.definition.Resources.Automation),
			Layouts:          normalizeDescribeResourcePaths(e.definition.Resources.Layouts),
			CmdPalette:       cloneCmdPaletteConfig(e.definition.Resources.CmdPalette),
			SessionPanels:    cloneDescribeSessionPanels(e.definition.Resources.SessionPanels),
			Transcript:       cloneTranscriptConfig(e.definition.Resources.Transcript),
		},
		Subprocess: contracts.DescribeSubprocess{
			Command: strings.TrimSpace(e.definition.Subprocess.Command),
			Args:    slices.Clone(e.definition.Subprocess.Args),
			Env:     cloneStringMap(e.definition.Subprocess.Env),
		},
		Tools:                tools,
		CommandGroups:        e.commandGroupsLocked(),
		HookEvents:           normalizeDescribeHookEvents(e.definition.SupportedHookEvents),
		HeartbeatSourceKinds: e.heartbeatSourceKindsLocked(),
		WatchSourceKinds:     e.watchSourceKindsLocked(),
		CmdPaletteViews:      cmdPaletteViewIDs(e.definition.Resources.CmdPalette),
		SDK: contracts.DescribeSDKInfo{
			Name:            SDKName,
			Version:         e.sdkVersion,
			ProtocolVersion: ProtocolVersion,
			MinCompozyVersion: describeTranscriptFloor(
				describeInputsFloor(e.describeMinCompozyVersion(), inputs), e.definition.Resources.Transcript,
			),
		},
	}, nil
}

// describeToolsLocked returns the registered tool descriptors sorted by handler. The caller holds e.mu.
func (e *Extension) describeToolsLocked() []contracts.ExtensionToolRuntimeDescriptor {
	tools := make([]contracts.ExtensionToolRuntimeDescriptor, 0, len(e.toolHandlers))
	for _, registered := range e.toolHandlers {
		descriptor := registered.descriptor
		tools = append(tools, contracts.ExtensionToolRuntimeDescriptor{
			Approval:            cloneSDKApproval(descriptor.Approval),
			Profile:             descriptor.Profile,
			ID:                  contracts.ToolID(descriptor.ID),
			Handler:             descriptor.Handler,
			Description:         descriptor.Description,
			FriendlyVerb:        descriptor.FriendlyVerb,
			Preview:             descriptor.Preview,
			InputSchema:         cloneRawMessage(descriptor.InputSchema),
			OutputSchema:        cloneRawMessage(descriptor.OutputSchema),
			ResultComponent:     descriptor.ResultComponent,
			InputSchemaDigest:   descriptor.InputSchemaDigest,
			OutputSchemaDigest:  descriptor.OutputSchemaDigest,
			ReadOnly:            descriptor.ReadOnly,
			Risk:                contracts.RiskClass(descriptor.Risk),
			RequiresInteraction: descriptor.RequiresInteraction,
			Capabilities:        slices.Clone(descriptor.Capabilities),
			Command:             cloneSDKCommandSpec(descriptor.Command),
		})
	}
	slices.SortFunc(tools, func(left, right contracts.ExtensionToolRuntimeDescriptor) int {
		return strings.Compare(left.Handler, right.Handler)
	})
	return tools
}

// describeInputsFloor raises floor to InputsMinCompozyVersion when inputs are emitted, since released
// daemons reject them; a higher declared floor wins.
func describeInputsFloor(floor string, inputs []Input) string {
	if len(inputs) > 0 && versionCoreLess(floor, InputsMinCompozyVersion) {
		return InputsMinCompozyVersion
	}
	return floor
}

// versionCoreLess orders two versions by their numeric major.minor.patch cores; under SemVer a
// prerelease of the same core precedes the release, and build metadata never affects the order.
func versionCoreLess(left, right string) bool {
	l, leftValid := versionCore(left)
	r, rightValid := versionCore(right)
	if !leftValid || !rightValid {
		return false
	}
	for i := range l {
		if l[i] != r[i] {
			return l[i] < r[i]
		}
	}
	return versionPrerelease(left) && !versionPrerelease(right)
}

// versionBase strips the v prefix and build metadata, keeping the core and any prerelease tag.
func versionBase(version string) string {
	version = strings.TrimSpace(version)
	if strings.HasPrefix(version, "v") || strings.HasPrefix(version, "V") {
		version = version[1:]
	}
	base, _, _ := strings.Cut(version, "+")
	return base
}

func versionPrerelease(version string) bool {
	return strings.Contains(versionBase(version), "-")
}

func versionCore(version string) ([3]int, bool) {
	var core [3]int
	base, _, _ := strings.Cut(versionBase(version), "-")
	parts := strings.Split(base, ".")
	if len(parts) != len(core) {
		return core, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || strconv.Itoa(n) != part {
			return core, false
		}
		core[i] = n
	}
	return core, true
}

func normalizeDescribeInputs(inputs []Input) []Input {
	if len(inputs) == 0 {
		return nil
	}
	normalized := make([]Input, 0, len(inputs))
	for _, input := range inputs {
		normalized = append(normalized, Input{
			ID: strings.TrimSpace(input.ID), Prompt: strings.TrimSpace(input.Prompt), Type: input.Type,
			Required: input.Required, Default: cloneRawMessage(input.Default),
			Binding: InputBinding{Type: input.Binding.Type, Name: strings.TrimSpace(input.Binding.Name)},
		})
	}
	return normalized
}

func cmdPaletteViewIDs(config contracts.CmdPaletteConfig) []string {
	ids := make([]string, 0, len(config.Views))
	for _, view := range config.Views {
		id := strings.TrimSpace(view.ID)
		if id == "" {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

func cloneDescribeSessionPanels(value []contracts.SessionPanelManifest) []contracts.SessionPanelManifest {
	cloned := slices.Clone(value)
	for i := range cloned {
		if cloned[i].Activation != nil {
			activation := *cloned[i].Activation
			activation.Annotation.Kinds = slices.Clone(activation.Annotation.Kinds)
			cloned[i].Activation = &activation
		}
	}
	return cloned
}

func cloneCmdPaletteConfig(value contracts.CmdPaletteConfig) contracts.CmdPaletteConfig {
	cloned := contracts.CmdPaletteConfig{
		Commands: slices.Clone(value.Commands),
		Views:    slices.Clone(value.Views),
	}
	for index := range cloned.Commands {
		command := &cloned.Commands[index]
		command.Keywords = slices.Clone(value.Commands[index].Keywords)
		command.Arguments = slices.Clone(value.Commands[index].Arguments)
		for argumentIndex := range command.Arguments {
			command.Arguments[argumentIndex].Options = slices.Clone(
				value.Commands[index].Arguments[argumentIndex].Options,
			)
		}
		command.Action.Args = cloneJSONMap(value.Commands[index].Action.Args)
		if value.Commands[index].Confirmation != nil {
			confirmation := *value.Commands[index].Confirmation
			command.Confirmation = &confirmation
		}
		if value.Commands[index].Execution != nil {
			execution := *value.Commands[index].Execution
			execution.SingleFlight = cloneOptionalBool(value.Commands[index].Execution.SingleFlight)
			execution.RetrySafe = cloneOptionalBool(value.Commands[index].Execution.RetrySafe)
			command.Execution = &execution
		}
	}
	for index := range cloned.Views {
		if value.Views[index].Source != nil {
			source := *value.Views[index].Source
			cloned.Views[index].Source = &source
		}
	}
	return cloned
}

func cloneAutomationTemplates(values []AutomationTemplateDeclaration) []AutomationTemplateDeclaration {
	cloned := slices.Clone(values)
	for i, value := range values {
		cloned[i].Fields = slices.Clone(value.Fields)
		cloned[i].Operators = slices.Clone(value.Operators)
		cloned[i].Sample = cloneJSONMap(value.Sample)
	}
	return cloned
}

func cloneJSONMap(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	cloned := make(map[string]any, len(values))
	for key, item := range values {
		cloned[key] = cloneJSONValue(item)
	}
	return cloned
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case nil:
		return nil
	case json.RawMessage:
		return slices.Clone(typed)
	case map[string]any:
		return cloneJSONMap(typed)
	case map[string]string:
		return maps.Clone(typed)
	case []any:
		cloned := make([]any, len(typed))
		for index, item := range typed {
			cloned[index] = cloneJSONValue(item)
		}
		return cloned
	case []string:
		return slices.Clone(typed)
	case []map[string]any:
		cloned := make([]map[string]any, len(typed))
		for index, item := range typed {
			cloned[index] = cloneJSONMap(item)
		}
		return cloned
	case []map[string]string:
		cloned := make([]map[string]string, len(typed))
		for index, item := range typed {
			cloned[index] = maps.Clone(item)
		}
		return cloned
	default:
		return typed
	}
}

func cloneOptionalBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	return new(*value)
}

func (e *Extension) writeDescribe(output io.Writer) error {
	payload, err := e.Describe()
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		return NewInternalError("encode describe payload: " + err.Error())
	}
	return nil
}

func describeModeRequested(args []string) bool {
	return len(args) > 1 && strings.TrimSpace(args[len(args)-1]) == describeArgument
}

func requiredStringList(values []string) []string {
	result := normalizeStrings(values)
	if result == nil {
		return []string{}
	}
	return result
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	return maps.Clone(values)
}

// describeMinCompozyVersion reports the declared floor, falling back to the SDK floor.
func (e *Extension) describeMinCompozyVersion() string {
	declared := strings.TrimSpace(e.definition.MinCompozyVersion)
	if declared == "" {
		return MinCompozyVersion
	}
	return declared
}
