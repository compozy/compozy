package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/resources"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// heldSourceKind names the authored item that a publication pass left out.
type heldSourceKind string

const (
	heldSourceProject   heldSourceKind = "project"
	heldSourceProfile   heldSourceKind = "profile"
	heldSourceUser      heldSourceKind = "user"
	heldSourceAgent     heldSourceKind = "agent"
	heldSourceSkill     heldSourceKind = "skill"
	heldSourceLoop      heldSourceKind = "loop"
	heldSourceHook      heldSourceKind = "hook"
	heldSourceTool      heldSourceKind = "tool"
	heldSourceMCPServer heldSourceKind = "mcp_server"
	heldSourceExtension heldSourceKind = "extension"
)

const workspaceProfileScopeSeparator = "@pf:"

// heldSource is one authored item that does not load. The other items of the pass are complete.
//
// A held project, profile or user scope publishes nothing new, and its published records stay.
// Absence is then not evidence that a person removed a record. A guard hook of a running session
// must not disappear because of a typo in a config file.
type heldSource struct {
	kind  heldSourceKind
	name  string
	path  string
	scope resources.ResourceScope
	// extension names the extension that declares the item.
	extension string
	// files lists the files of a held scope. A change of one of them makes a new attempt useful.
	files   []string
	err     error
	message string
}

type heldSources []heldSource

// reportKey joins the scopes that have the same cause, and keeps one entry for each authored file.
func (s *heldSource) reportKey() string {
	if len(s.files) == 0 && s.path != "" {
		return string(s.kind) + "\x00" + s.path
	}
	return string(s.kind) + "\x00" + s.message
}

func (s *heldSource) holdsScope(scope resources.ResourceScope) bool {
	switch s.kind {
	case heldSourceProject, heldSourceProfile, heldSourceUser:
	default:
		return false
	}
	if s.scope == scope {
		return true
	}
	if scope.Kind != resources.ResourceScopeKindWorkspaceProfile {
		return false
	}
	workspaceID, profileName, _ := strings.Cut(scope.ID, workspaceProfileScopeSeparator)
	switch s.scope.Kind {
	case resources.ResourceScopeKindWorkspace:
		return workspaceID == s.scope.ID
	case resources.ResourceScopeKindProfile:
		return profileName == s.name
	default:
		return false
	}
}

func (h heldSources) holdsScope(scope resources.ResourceScope) bool {
	normalized := scope.Normalize()
	for idx := range h {
		if h[idx].holdsScope(normalized) {
			return true
		}
	}
	return false
}

// keepsRecord reports whether a published record stays although this pass does not declare it.
// An extension declares its own records, so a held project never keeps them. They stay when the
// extension itself does not load, because the absent record is then not a removed one.
func (h heldSources) keepsRecord(scope resources.ResourceScope, owner resources.ResourceOwner) bool {
	if owner.Kind.Normalize() == extensionResourceOwnerKind {
		return h.holdsExtension(strings.TrimSpace(owner.ID))
	}
	return h.holdsScope(scope)
}

func (h heldSources) holdsExtension(name string) bool {
	return name != "" && slices.ContainsFunc(h, func(item heldSource) bool {
		return item.extension == name || (item.kind == heldSourceExtension && item.name == name)
	})
}

// leavesOut reports whether a pass declares nothing for an item. The content of a daemon record is
// part of its ID, so a partial set of a held scope would sit beside the records that stay. An
// extension record has a stable ID, so its valid items are always declared.
func (h heldSources) leavesOut(scope resources.ResourceScope, owner *resources.ResourceOwner) bool {
	if owner != nil && owner.Kind.Normalize() == extensionResourceOwnerKind {
		return false
	}
	return h.holdsScope(scope)
}

// heldInvalidItem leaves one invalid item out of a pass. An ended context is not a problem of the
// item, and it stops the pass.
func heldInvalidItem(
	ctx context.Context,
	item heldSource,
	owner *resources.ResourceOwner,
	err error,
) (heldSource, error) {
	if ctx.Err() != nil {
		return heldSource{}, err
	}
	if owner != nil && owner.Kind.Normalize() == extensionResourceOwnerKind {
		item.extension = strings.TrimSpace(owner.ID)
	}
	item.scope = item.scope.Normalize()
	item.err = err
	return item, nil
}

// extensionError reports the invalid items of extensions to a caller that changes an extension.
func (h heldSources) extensionError() error {
	var failures []error
	for idx := range h {
		if h[idx].extension != "" {
			failures = append(failures, &extensionResourceError{extension: h[idx].extension, err: h[idx].err})
		}
	}
	return newExtensionProjectionError(failures)
}

// heldExtensions lists the extensions whose resources a pass left out.
func heldExtensions(err error) heldSources {
	projection, ok := errors.AsType[*extensionProjectionError](err)
	if !ok {
		return nil
	}
	held := make(heldSources, 0, len(projection.failures))
	for _, failure := range projection.failures {
		item := heldSource{kind: heldSourceExtension, err: failure}
		if named, ok := errors.AsType[*extensionResourceError](failure); ok {
			item.name = named.extension
		}
		held = append(held, item)
	}
	return held
}

// checkPublishedSpecSize rejects an item that the resource store does not accept. The store fails
// the complete pass, and this check holds only the one item.
func checkPublishedSpecSize(encoded []byte) error {
	if len(encoded) <= resources.DefaultMaxSpecBytes {
		return nil
	}
	return fmt.Errorf(
		"daemon: definition has %d bytes and the limit is %d: %w",
		len(encoded), resources.DefaultMaxSpecBytes, resources.ErrPayloadTooLarge,
	)
}

// keepsHook also covers the hooks of a held project that have no project matcher, and the hooks of
// one agent whose definition does not load.
func (h heldSources) keepsHook(record *resources.Record[hookspkg.HookDecl]) bool {
	if h.keepsRecord(record.Scope, record.Owner) {
		return true
	}
	if record.Owner.Kind.Normalize() == extensionResourceOwnerKind {
		return false
	}
	for idx := range h {
		source := &h[idx]
		switch source.kind {
		case heldSourceProject:
			if record.Scope.Kind == resources.ResourceScopeKindUser && source.path != "" &&
				record.Spec.WorkingDir == source.path {
				return true
			}
		case heldSourceAgent:
			if record.Scope == source.scope && record.Spec.Matcher.AgentName == source.name &&
				(record.Spec.Source == hookspkg.HookSourceAgentDefinition ||
					record.Spec.Source == hookspkg.HookSourceSkill) {
				return true
			}
		}
	}
	return false
}

// keepsLoop covers a Loop whose own definition file does not load.
func (h heldSources) keepsLoop(scope resources.ResourceScope, owner resources.ResourceOwner, name string) bool {
	if h.keepsRecord(scope, owner) {
		return true
	}
	if owner.Kind.Normalize() == extensionResourceOwnerKind {
		return false
	}
	for idx := range h {
		if h[idx].kind == heldSourceLoop && h[idx].scope == scope && h[idx].name == name {
			return true
		}
	}
	return false
}

func heldProject(workspace *workspacepkg.Workspace, err error) heldSource {
	root := strings.TrimSpace(workspace.RootDir)
	name := strings.TrimSpace(workspace.Name)
	if name == "" {
		name = strings.TrimSpace(workspace.ID)
	}
	return heldSource{
		kind: heldSourceProject,
		name: name,
		path: root,
		scope: resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspace,
			ID:   strings.TrimSpace(workspace.ID),
		},
		files: heldProjectFiles(root),
		err:   err,
	}
}

// heldProjectProfile holds the profile layer of one project. The project itself stays available.
func heldProjectProfile(
	workspace *workspacepkg.Workspace,
	scope resources.ResourceScope,
	profileName string,
	err error,
) heldSource {
	project := heldProject(workspace, err)
	directory := filepath.Join(project.path, compozyconfig.DirName, compozyconfig.ProfilesDirName, profileName)
	return heldSource{
		kind:  heldSourceProfile,
		name:  project.name + " / " + profileName,
		path:  directory,
		scope: scope,
		files: heldLayerFiles(directory),
		err:   err,
	}
}

// heldProjectLayer holds the project when its default profile does not load, because each other
// profile starts from the same files.
func heldProjectLayer(workspace *workspacepkg.Workspace, profileName string, err error) heldSource {
	if profileName == compozyconfig.DefaultProfileDirName {
		return heldProject(workspace, err)
	}
	return heldProjectProfile(workspace, resources.ResourceScope{
		Kind: resources.ResourceScopeKindWorkspaceProfile,
		ID:   strings.TrimSpace(workspace.ID) + workspaceProfileScopeSeparator + profileName,
	}, profileName, err)
}

// withoutLayersOfHeldProjects keeps one entry for a project whose own files do not load.
func (h heldSources) withoutLayersOfHeldProjects() heldSources {
	projects := make(heldSources, 0, len(h))
	for idx := range h {
		if h[idx].kind == heldSourceProject {
			projects = append(projects, h[idx])
		}
	}
	return slices.DeleteFunc(slices.Clone(h), func(item heldSource) bool {
		return item.kind == heldSourceProfile && projects.holdsScope(item.scope)
	})
}

func heldProjectFiles(root string) []string {
	if root == "" {
		return nil
	}
	directory := filepath.Join(root, compozyconfig.DirName)
	return []string{
		compozyconfig.WorkspaceDotEnvFile(root),
		filepath.Join(directory, compozyconfig.ConfigName),
		filepath.Join(directory, compozyconfig.MCPJSONName),
		filepath.Join(directory, workspacepkg.IdentityFileName),
	}
}

func heldLayerFiles(directory string) []string {
	return []string{
		filepath.Join(directory, compozyconfig.ConfigName),
		filepath.Join(directory, compozyconfig.MCPJSONName),
	}
}
