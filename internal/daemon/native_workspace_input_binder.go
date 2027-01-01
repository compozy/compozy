package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/nativeapps"

	core "github.com/compozy/compozy/internal/api/core"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	nativeWorkspaceInputKey           = "workspace"
	nativeWorkspaceScopeGlobal        = "global"
	nativeWorkspaceSchemaAllOfKeyword = "allOf"
	nativeWorkspaceSchemaAnyOfKeyword = "anyOf"
	nativeWorkspaceSchemaOneOfKeyword = "oneOf"
)

var nativeWorkspaceCompositeKeywords = [...]string{
	nativeWorkspaceSchemaAllOfKeyword,
	nativeWorkspaceSchemaAnyOfKeyword,
	nativeWorkspaceSchemaOneOfKeyword,
}

type nativeWorkspaceInputBinder struct {
	nativeApps      *nativeapps.Service
	computers       core.ComputersService
	profiles        nativeProfileReader
	workspaces      core.WorkspaceService
	sessions        core.SessionManager
	workspaceAccess workspaceaccess.Policy
	prompter        workspaceAccessPrompter
}

var (
	_ toolspkg.CallInputBinder     = (*nativeWorkspaceInputBinder)(nil)
	_ toolspkg.CallInputAuthorizer = (*nativeWorkspaceInputBinder)(nil)
)

func newNativeWorkspaceInputBinder(
	workspaces core.WorkspaceService,
	sessions core.SessionManager,
	workspaceAccess workspaceaccess.Policy,
	prompter workspaceAccessPrompter,
) *nativeWorkspaceInputBinder {
	return &nativeWorkspaceInputBinder{
		workspaces:      workspaces,
		sessions:        sessions,
		workspaceAccess: workspaceAccess,
		prompter:        prompter,
	}
}

func (b *nativeWorkspaceInputBinder) BindCallInput(
	ctx context.Context,
	scope toolspkg.Scope,
	descriptor toolspkg.Descriptor,
	input json.RawMessage,
) (json.RawMessage, error) {
	if descriptor.Backend.Kind != toolspkg.BackendNativeGo {
		return input, nil
	}
	if scope.RemoteCaller != nil && descriptor.ID == toolspkg.ToolIDTerminalExec {
		if _, err := terminalApprovalPromptPolicy(
			toolspkg.CallRequest{ToolID: descriptor.ID, Input: input},
			descriptor.ID,
		); err != nil {
			return nil, err
		}
	}
	schema, acceptsWorkspace := nativeWorkspaceInputSchema(descriptor)
	if !acceptsWorkspace {
		return input, nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(input, &payload); err != nil {
		return nil, nativeWorkspaceObjectInputError(descriptor.ID, err)
	}
	if payload == nil {
		return nil, nativeWorkspaceObjectInputError(descriptor.ID, nil)
	}
	if descriptor.ID == toolspkg.ToolIDSessionCheckpointsRecover {
		if err := checkNativeRecoveryAccess(ctx, scope, descriptor.ID); err != nil {
			return nil, core.NativeToolError(descriptor.ID, err)
		}
	}
	if descriptor.ID == toolspkg.ToolIDSessionRewind {
		req := toolspkg.CallRequest{ToolID: descriptor.ID, Input: input}
		if _, _, err := nativeRewindInput(ctx, req); err != nil {
			return nil, core.NativeToolError(descriptor.ID, err)
		}
	}
	if err := b.bindNativeSessionTargetWorkspace(ctx, scope, descriptor.ID, schema, payload); err != nil {
		return nil, err
	}
	if err := b.bindNativeWorkspaceNode(ctx, scope, descriptor, schema, payload); err != nil {
		return nil, err
	}
	return json.Marshal(payload)
}

func (b *nativeWorkspaceInputBinder) bindNativeWorkspaceNode(
	ctx context.Context,
	scope toolspkg.Scope,
	descriptor toolspkg.Descriptor,
	schema map[string]json.RawMessage,
	payload map[string]json.RawMessage,
) error {
	id := descriptor.ID
	properties := nativeWorkspaceSchemaProperties(schema)
	if _, ok := properties[nativeWorkspaceInputKey]; ok {
		if err := b.bindNativeWorkspaceField(ctx, scope, descriptor, payload); err != nil {
			return err
		}
	}
	for name, rawSchema := range properties {
		if name == nativeWorkspaceInputKey {
			continue
		}
		childSchema := nativeWorkspaceSchemaObject(rawSchema)
		if !nativeWorkspaceSchemaAcceptsWorkspace(childSchema) {
			continue
		}
		rawPayload, ok := payload[name]
		if !ok {
			continue
		}
		var childPayload map[string]json.RawMessage
		if err := json.Unmarshal(rawPayload, &childPayload); err != nil || childPayload == nil {
			return nativeWorkspaceObjectInputError(id, err)
		}
		if err := b.bindNativeWorkspaceNode(ctx, scope, descriptor, childSchema, childPayload); err != nil {
			return err
		}
		encoded, err := json.Marshal(childPayload)
		if err != nil {
			return fmt.Errorf("daemon: encode bound native workspace input %q: %w", name, err)
		}
		payload[name] = encoded
	}
	for _, keyword := range nativeWorkspaceCompositeKeywords {
		for _, childSchema := range nativeWorkspaceCompositeSchemas(schema[keyword]) {
			if !nativeWorkspaceSchemaAcceptsWorkspace(childSchema) {
				continue
			}
			if err := b.bindNativeWorkspaceNode(ctx, scope, descriptor, childSchema, payload); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *nativeWorkspaceInputBinder) bindNativeWorkspaceField(
	ctx context.Context,
	scope toolspkg.Scope,
	descriptor toolspkg.Descriptor,
	payload map[string]json.RawMessage,
) error {
	id := descriptor.ID
	requested, validString := nativeWorkspaceInputValue(payload[nativeWorkspaceInputKey])
	if !validString {
		return nil
	}
	if requested == nativeWorkspaceScopeGlobal && descriptor.ExecutionMetadata().ReservedWorkspacePartition {
		if !nativeWorkspaceScopeHasOperatorAuthority(scope) {
			return toolspkg.NewWorkspaceAccessDeniedError(id, "this desktop partition is operator-only")
		}
		return setNativeWorkspaceInput(payload, requested)
	}
	trusted := strings.TrimSpace(scope.WorkspaceID)
	hasOperatorAuthority := nativeWorkspaceScopeHasOperatorAuthority(scope)
	if nativeInputHasGlobalScope(payload) {
		return nil
	}
	if requested == "" {
		if trusted == "" {
			return nil
		}
		if hasOperatorAuthority {
			return b.resolveNativeWorkspaceInput(ctx, id, payload, trusted)
		}
		return setNativeWorkspaceInput(payload, trusted)
	}
	if hasOperatorAuthority {
		return b.resolveNativeWorkspaceInput(ctx, id, payload, requested)
	}
	if trusted == "" {
		return b.resolveNativeWorkspaceInput(ctx, id, payload, requested)
	}
	if requested == trusted {
		return setNativeWorkspaceInput(payload, trusted)
	}
	return b.resolveNativeWorkspaceInput(ctx, id, payload, requested)
}

func nativeInputHasGlobalScope(payload map[string]json.RawMessage) bool {
	raw, ok := payload["scope"]
	if !ok {
		return false
	}
	var scope string
	if err := json.Unmarshal(raw, &scope); err != nil {
		return false
	}
	switch strings.TrimSpace(scope) {
	case nativeWorkspaceScopeGlobal, "all":
		return true
	default:
		return false
	}
}

func (b *nativeWorkspaceInputBinder) resolveNativeWorkspaceInput(
	ctx context.Context,
	id toolspkg.ToolID,
	payload map[string]json.RawMessage,
	ref string,
) error {
	if workspacepkg.ParseRef(ref).Kind == workspacepkg.RefUser {
		if strings.Contains(string(id), "worktree") || nativeUserHasWorktree(payload) {
			return nativeInputError(id, workspacepkg.ErrUserScopeWorktreeUnsupported)
		}
		return setNativeWorkspaceInput(payload, workspaceaccess.UserSelector)
	}
	if b == nil || b.workspaces == nil {
		return nativeInputError(id, workspacepkg.ErrWorkspaceResolverUnavailable)
	}
	// Archive lifecycle uses registry identity even when the project folder is unavailable.
	if id == toolspkg.ToolIDWorkspaceArchive || id == toolspkg.ToolIDWorkspaceUnarchive {
		registration, err := b.workspaces.Get(ctx, ref)
		if err != nil {
			return nativeInputError(id, err)
		}
		if strings.TrimSpace(registration.ID) == "" {
			return nativeInputError(id, fmt.Errorf("daemon: registered workspace id is empty"))
		}
		return setNativeWorkspaceInput(payload, registration.ID)
	}
	resolved, err := b.workspaces.Resolve(ctx, ref)
	if errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) && nativeAllowsMissingWorkspace(id) {
		registration, getErr := b.workspaces.Get(ctx, ref)
		if getErr != nil {
			return nativeInputError(id, getErr)
		}
		return setNativeWorkspaceInput(payload, registration.ID)
	}
	if err != nil {
		return nativeInputError(id, err)
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return nativeInputError(id, err)
	}
	return setNativeWorkspaceInput(payload, workspaceID)
}

func nativeWorkspaceInputSchema(
	descriptor toolspkg.Descriptor,
) (map[string]json.RawMessage, bool) {
	schema := nativeWorkspaceSchemaObject(descriptor.InputSchema)
	return schema, nativeWorkspaceSchemaAcceptsWorkspace(schema)
}

func nativeWorkspaceSchemaAcceptsWorkspace(schema map[string]json.RawMessage) bool {
	if len(schema) == 0 {
		return false
	}
	for name, rawSchema := range nativeWorkspaceSchemaProperties(schema) {
		if name == nativeWorkspaceInputKey ||
			nativeWorkspaceSchemaAcceptsWorkspace(nativeWorkspaceSchemaObject(rawSchema)) {
			return true
		}
	}
	for _, keyword := range nativeWorkspaceCompositeKeywords {
		if slices.ContainsFunc(
			nativeWorkspaceCompositeSchemas(schema[keyword]),
			nativeWorkspaceSchemaAcceptsWorkspace,
		) {
			return true
		}
	}
	return false
}

func nativeWorkspaceSchemaProperties(
	schema map[string]json.RawMessage,
) map[string]json.RawMessage {
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(schema["properties"], &properties); err != nil {
		return nil
	}
	return properties
}

func nativeWorkspaceCompositeSchemas(raw json.RawMessage) []map[string]json.RawMessage {
	var encoded []json.RawMessage
	if err := json.Unmarshal(raw, &encoded); err != nil {
		return nil
	}
	schemas := make([]map[string]json.RawMessage, 0, len(encoded))
	for _, item := range encoded {
		if schema := nativeWorkspaceSchemaObject(item); len(schema) > 0 {
			schemas = append(schemas, schema)
		}
	}
	return schemas
}

func nativeWorkspaceSchemaObject(raw json.RawMessage) map[string]json.RawMessage {
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil
	}
	return schema
}

func nativeWorkspaceObjectInputError(id toolspkg.ToolID, cause error) error {
	if cause == nil {
		cause = toolspkg.ErrToolInvalidInput
	} else {
		cause = fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, cause)
	}
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeInvalidInput,
		id,
		fmt.Sprintf("tool %q input must be a JSON object", id),
		cause,
		toolspkg.ReasonSchemaInvalid,
	)
}

func nativeWorkspaceInputValue(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", true
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false
	}
	return strings.TrimSpace(value), true
}

func setNativeWorkspaceInput(
	payload map[string]json.RawMessage,
	workspace string,
) error {
	encoded, err := json.Marshal(strings.TrimSpace(workspace))
	if err != nil {
		return err
	}
	payload[nativeWorkspaceInputKey] = encoded
	return nil
}

func (n *daemonNativeTools) nativeWorkspaceRoot(
	ctx context.Context,
	id toolspkg.ToolID,
	ref string,
) (string, error) {
	if strings.TrimSpace(ref) == "" {
		return "", nil
	}
	if n == nil || n.deps == nil || n.deps.Workspaces == nil {
		return "", nativeInputError(id, workspacepkg.ErrWorkspaceResolverUnavailable)
	}
	resolved, err := n.deps.Workspaces.Resolve(ctx, ref)
	if err != nil {
		return "", nativeInputError(id, err)
	}
	return strings.TrimSpace(resolved.RootDir), nil
}

func nativeUserHasWorktree(payload map[string]json.RawMessage) bool {
	for _, key := range []string{worktreeKey, "new_worktree"} {
		raw := bytes.TrimSpace(payload[key])
		if len(raw) != 0 && !bytes.Equal(raw, []byte("null")) && !bytes.Equal(raw, []byte(`""`)) {
			return true
		}
	}
	return false
}
