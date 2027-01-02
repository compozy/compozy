package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"

	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	persistenceValueKey = "value"
)

var (
	// ErrUnsupportedTOMLMutation reports a mutation that would require rewriting
	// unrelated TOML structure instead of editing the targeted document fragment.
	ErrUnsupportedTOMLMutation = errors.New("config: unsupported TOML mutation")
)

// WriteScope identifies the config scope a write should target.
type WriteScope string

const (
	// WriteScopeUser targets the user-wide Compozy home config.
	WriteScopeUser WriteScope = "user"
	// WriteScopeProfile targets the active profile's personal config.
	WriteScopeProfile WriteScope = "profile"
	// WriteScopeWorkspace targets a workspace-local Compozy overlay.
	WriteScopeWorkspace WriteScope = "workspace"
)

// Validate ensures the write scope is supported.
func (s WriteScope) Validate() error {
	switch s {
	case WriteScopeUser, WriteScopeProfile, WriteScopeWorkspace:
		return nil
	default:
		return fmt.Errorf("config: invalid write scope %q", s)
	}
}

// WriteTargetKind describes the canonical persistence destination without
// exposing filesystem paths to higher layers.
type WriteTargetKind string

const (
	// WriteTargetGlobalConfig writes `~/.compozy/config.toml`.
	WriteTargetGlobalConfig WriteTargetKind = "global-config"
	// WriteTargetProfileConfig writes `~/.compozy/profiles/<name>/config.toml`.
	WriteTargetProfileConfig WriteTargetKind = "profile-config"
	// WriteTargetWorkspaceConfig writes `<workspace>/.compozy/config.toml`.
	WriteTargetWorkspaceConfig        WriteTargetKind = "workspace-config"
	WriteTargetWorkspaceProfileConfig WriteTargetKind = "workspace-profile-config"
	// WriteTargetGlobalMCPSidecar writes `~/.compozy/mcp.json`.
	WriteTargetGlobalMCPSidecar WriteTargetKind = "global-mcp-sidecar"
	// WriteTargetProfileMCPSidecar writes `~/.compozy/profiles/<name>/mcp.json`.
	WriteTargetProfileMCPSidecar WriteTargetKind = "profile-mcp-sidecar"
	// WriteTargetWorkspaceMCPSidecar writes `<workspace>/.compozy/mcp.json`.
	WriteTargetWorkspaceMCPSidecar        WriteTargetKind = "workspace-mcp-sidecar"
	WriteTargetWorkspaceProfileMCPSidecar WriteTargetKind = "workspace-profile-mcp-sidecar"
)

// WriteTarget captures a semantic destination while keeping the on-disk path
// internal to the config package.
type WriteTarget struct {
	kind          WriteTargetKind
	scope         WriteScope
	path          string
	workspaceRoot string
	profileName   string
}

// Kind returns the semantic destination identifier for the write target.
func (t WriteTarget) Kind() WriteTargetKind {
	return t.kind
}

// Scope returns the write scope for the target.
func (t WriteTarget) Scope() WriteScope {
	return t.scope
}

// Path returns the resolved filesystem path for operator-facing diagnostics and tools.
func (t WriteTarget) Path() string {
	return t.path
}

func (t WriteTarget) isConfigTarget() bool {
	return t.kind == WriteTargetGlobalConfig || t.kind == WriteTargetProfileConfig ||
		t.kind == WriteTargetWorkspaceConfig || t.kind == WriteTargetWorkspaceProfileConfig
}

func (t WriteTarget) isMCPSidecarTarget() bool {
	return t.kind == WriteTargetGlobalMCPSidecar || t.kind == WriteTargetProfileMCPSidecar ||
		t.kind == WriteTargetWorkspaceMCPSidecar || t.kind == WriteTargetWorkspaceProfileMCPSidecar
}

// ResolveConfigWriteTarget resolves the canonical config overlay destination for
// the requested scope.
func ResolveConfigWriteTarget(
	homePaths HomePaths,
	workspaceRoot string,
	scope WriteScope,
	profileName string,
) (WriteTarget, error) {
	return resolveWriteTarget(homePaths, workspaceRoot, scope, false, profileName)
}

// ResolveMCPSidecarWriteTarget resolves the canonical MCP sidecar destination
// for the requested scope.
func ResolveMCPSidecarWriteTarget(
	homePaths HomePaths,
	workspaceRoot string,
	scope WriteScope,
	profileName string,
) (WriteTarget, error) {
	return resolveWriteTarget(homePaths, workspaceRoot, scope, true, profileName)
}

func resolveWriteTarget(
	homePaths HomePaths,
	workspaceRoot string,
	scope WriteScope,
	sidecar bool,
	profileName string,
) (WriteTarget, error) {
	if err := scope.Validate(); err != nil {
		return WriteTarget{}, err
	}

	switch scope {
	case WriteScopeUser:
		profileName = strings.TrimSpace(profileName)
		if sidecar {
			return WriteTarget{
				kind:        WriteTargetGlobalMCPSidecar,
				scope:       scope,
				path:        globalMCPJSONFile(homePaths),
				profileName: profileName,
			}, nil
		}
		return WriteTarget{
			kind:        WriteTargetGlobalConfig,
			scope:       scope,
			path:        homePaths.ConfigFile,
			profileName: profileName,
		}, nil
	case WriteScopeProfile:
		profileName = strings.TrimSpace(profileName)
		if err := ValidateResourceProfileName(profileName); err != nil {
			return WriteTarget{}, fmt.Errorf("config: profile write target: %w", err)
		}
		if sidecar {
			return WriteTarget{
				kind: WriteTargetProfileMCPSidecar, scope: scope,
				path: profileMCPJSONFile(homePaths, profileName), profileName: profileName,
			}, nil
		}
		return WriteTarget{
			kind: WriteTargetProfileConfig, scope: scope,
			path: profileConfigFile(homePaths, profileName), profileName: profileName,
		}, nil
	case WriteScopeWorkspace:
		resolvedRoot, err := resolveWorkspaceRoot(workspaceRoot)
		if err != nil {
			return WriteTarget{}, err
		}
		if strings.TrimSpace(resolvedRoot) == "" {
			return WriteTarget{}, errors.New("config: workspace write target requires a workspace root")
		}
		if sidecar {
			return WriteTarget{
				kind:          WriteTargetWorkspaceMCPSidecar,
				scope:         scope,
				path:          workspaceMCPJSONFile(resolvedRoot),
				workspaceRoot: resolvedRoot,
				profileName:   strings.TrimSpace(profileName),
			}, nil
		}
		return WriteTarget{
			kind:          WriteTargetWorkspaceConfig,
			scope:         scope,
			path:          workspaceConfigFile(resolvedRoot),
			workspaceRoot: resolvedRoot,
			profileName:   strings.TrimSpace(profileName),
		}, nil
	default:
		return WriteTarget{}, fmt.Errorf("config: invalid write scope %q", scope)
	}
}

// OverlayEditor applies safe, comment-preserving mutations to one TOML overlay
// document.
type OverlayEditor struct {
	content []byte
	source  string
	scope   WriteScope
}

func (e *OverlayEditor) guardDaemonSessionScope(path []string) error {
	if e.scope != "" && e.scope != WriteScopeUser && len(path) >= 2 &&
		path[0] == sessionConfigKey && (path[1] == sessionMoveConfigKey || path[1] == "checkpoints") {
		return fmt.Errorf("config: session.%s must be set in user config", path[1])
	}
	return nil
}

// SetValue updates or creates one scalar or array value at the provided path.
// Changing defaults.provider also removes the document's provider-bound
// defaults.model and defaults.reasoning_effort.
func (e *OverlayEditor) SetValue(path []string, value any) error {
	cleanPath, err := normalizeMutationPath(path)
	if err != nil {
		return err
	}

	if err := e.guardDaemonSessionScope(cleanPath); err != nil {
		return err
	}
	normalized, err := normalizeTOMLValue(value)
	if err != nil {
		return fmt.Errorf("config: set TOML value %q: %w", strings.Join(cleanPath, "."), err)
	}
	if err := e.dropStaleDefaultsRuntime(cleanPath, normalized); err != nil {
		return err
	}

	content, err := prepareWorktreeCloneEdit(e.content, cleanPath)
	if err != nil {
		return err
	}
	updated, err := setValueInOverlayDocument(content, cleanPath, normalized)
	if err != nil {
		return err
	}
	e.content = updated
	return nil
}

// SetTable replaces or creates a TOML table at the provided path.
func (e *OverlayEditor) SetTable(path []string, values map[string]any) error {
	cleanPath, err := normalizeMutationPath(path)
	if err != nil {
		return err
	}
	if len(cleanPath) == 1 && cleanPath[0] == "session" {
		for key := range values {
			if err := e.guardDaemonSessionScope([]string{sessionConfigKey, key}); err != nil {
				return err
			}
		}
	}
	if err := e.guardDaemonSessionScope(cleanPath); err != nil {
		return err
	}
	updated, err := setTableInOverlayDocument(e.content, cleanPath, values)
	if err != nil {
		return fmt.Errorf("config: set TOML table %q: %w", strings.Join(cleanPath, "."), err)
	}
	e.content = updated
	return nil
}

// UpsertArrayTableItem replaces or appends one named entry in an array-of-tables.
func (e *OverlayEditor) UpsertArrayTableItem(
	path []string,
	nameField string,
	name string,
	values map[string]any,
) error {
	cleanPath, err := normalizeMutationPath(path)
	if err != nil {
		return err
	}
	field := strings.TrimSpace(nameField)
	if field == "" {
		return errors.New("config: array-table name field is required")
	}
	key := strings.TrimSpace(name)
	if key == "" {
		return errors.New("config: array-table item name is required")
	}

	itemValues := cloneStringAnyMap(values)
	itemValues[field] = key

	updated, err := upsertArrayTableItemInOverlayDocument(e.content, cleanPath, field, key, itemValues)
	if err != nil {
		return fmt.Errorf("config: set TOML array-table item %q: %w", strings.Join(cleanPath, "."), err)
	}
	e.content = updated
	return nil
}

// Delete removes one TOML key path when present.
func (e *OverlayEditor) Delete(path []string) error {
	cleanPath, err := normalizeMutationPath(path)
	if err != nil {
		return err
	}
	content, err := prepareWorktreeCloneEdit(e.content, cleanPath)
	if err != nil {
		return err
	}
	updated, _, err := deletePathInOverlayDocument(content, cleanPath)
	if err != nil {
		return err
	}
	e.content = updated
	return e.dropStaleDefaultsRuntime(cleanPath, "")
}

// DeleteArrayTableItem removes one named entry from an array-of-tables.
func (e *OverlayEditor) DeleteArrayTableItem(path []string, nameField string, name string) (bool, error) {
	cleanPath, err := normalizeMutationPath(path)
	if err != nil {
		return false, err
	}
	field := strings.TrimSpace(nameField)
	if field == "" {
		return false, errors.New("config: array-table name field is required")
	}
	key := strings.TrimSpace(name)
	if key == "" {
		return false, errors.New("config: array-table item name is required")
	}

	updated, deleted, err := deleteArrayTableItemInOverlayDocument(e.content, cleanPath, field, key)
	if err != nil {
		return false, err
	}
	e.content = updated
	return deleted, nil
}

// HasPath reports whether the current document already contains the given path.
func (e *OverlayEditor) HasPath(path []string) bool {
	cleanPath, err := normalizeMutationPath(path)
	if err != nil {
		return false
	}
	document, err := parseOverlayDocument(e.content)
	if err != nil {
		return false
	}
	return overlayDocumentHasPath(document, cleanPath)
}

// Saved files can contain either name even after the command alias expires.
func isWorktreeClonePath(path []string) bool {
	return len(path) == 2 && path[0] == worktreesConfigKey &&
		(path[1] == worktreeCloneKey || path[1] == releasedWorktreeCloneKey)
}

func prepareWorktreeCloneEdit(content []byte, cleanPath []string) ([]byte, error) {
	if !isWorktreeClonePath(cleanPath) {
		return content, nil
	}
	cleanPath[1] = worktreeCloneKey
	document, err := parseOverlayDocument(content)
	if err != nil {
		return nil, err
	}
	old := document.findKeyValue([]string{worktreesConfigKey, releasedWorktreeCloneKey})
	if old == nil {
		return content, nil
	}
	if document.findKeyValue(cleanPath) != nil || !isUsableValueRange(old.raw, old.value) {
		return replaceRange(content, old.raw, nil), nil
	}
	// Keep a dotted key in place. Adding a table can conflict with other dotted keys.
	name := strings.Join(cleanPath[len(old.containerPath):], ".")
	return replaceOffsets(content, rangeStart(old.raw), rangeStart(old.value), []byte(name+" = ")), nil
}

func overlayDocumentHasKey(document *overlayDocument, path []string) bool {
	if isWorktreeClonePath(path) {
		return document.findKeyValue([]string{worktreesConfigKey, worktreeCloneKey}) != nil ||
			document.findKeyValue([]string{worktreesConfigKey, releasedWorktreeCloneKey}) != nil
	}
	return document.findKeyValue(path) != nil
}

func overlayDocumentHasPath(document *overlayDocument, path []string) bool {
	return overlayDocumentHasKey(document, path) ||
		document.findTable(path) != nil ||
		len(document.arrayTableBlocks(path)) > 0
}

func (e *OverlayEditor) Bytes() ([]byte, error) {
	return append([]byte(nil), e.content...), nil
}

func newOverlayEditor(path string, contents []byte) (*OverlayEditor, error) {
	source := cmp.Or(strings.TrimSpace(path), ConfigName)
	if _, err := parseOverlayDocument(contents); err != nil {
		return nil, fmt.Errorf("config: parse config overlay %q: %w", source, err)
	}
	// A saved overlay has no byte order mark.
	return &OverlayEditor{content: bytes.Clone(fileutil.TrimUTF8ByteOrderMark(contents)), source: source}, nil
}

// EditConfigOverlay applies one validated mutation to a canonical TOML overlay
// target and returns the merged effective config after the write.
func EditConfigOverlay(
	homePaths HomePaths,
	workspaceRoot string,
	target WriteTarget,
	mutate func(*OverlayEditor) error,
) (Config, error) {
	return EditConfigOverlayAndApply(homePaths, workspaceRoot, target, mutate, nil)
}
