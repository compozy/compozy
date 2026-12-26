package config

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/vault"
)

// ResolveAgentMCPReferences binds agent references against the current configured servers.
func ResolveAgentMCPReferences(servers, configured []MCPServer) []MCPServer {
	result := make([]MCPServer, 0, len(servers))
	index := indexMCPServersByName(configured)
	for _, server := range servers {
		if !server.Reference {
			result = append(result, cloneMCPServer(server))
			continue
		}
		at, ok := index[normalizeMCPServerName(server.Name)]
		if ok && !configured[at].Reference {
			result = append(result, cloneMCPServer(configured[at]))
		}
	}
	return result
}

// AgentMCPReferenceBroken reports whether a name reference has no configured target.
func AgentMCPReferenceBroken(server MCPServer, configured []MCPServer) bool {
	return server.Reference && len(ResolveAgentMCPReferences([]MCPServer{server}, configured)) == 0
}

// ErrAgentMCPRemoval identifies a missing server or a conflicting attachment.
var ErrAgentMCPRemoval = errors.New("invalid agent MCP server removal")

// Remove matching definitions from both sources so an override cannot reveal a server with the same name.
func removeAgentMCPServers(
	doc *editableMCPJSONDocument, draft *AgentDefinitionDraft, additions []MCPServer, removals []string,
) (bool, error) {
	if len(removals) == 0 {
		return false, nil
	}
	sidecarChanged := false
	attached := indexMCPServersByName(additions)
	frontmatter := slices.Clone(draft.MCPServers)
	for _, raw := range removals {
		name := normalizeMCPServerName(raw)
		if _, ok := attached[name]; ok {
			return false, fmt.Errorf("%w: cannot attach and remove %q in one update", ErrAgentMCPRemoval, name)
		}
		before := len(frontmatter)
		frontmatter = slices.DeleteFunc(frontmatter, func(server MCPServer) bool {
			return normalizeMCPServerName(server.Name) == name
		})
		if doc.Delete(name) {
			sidecarChanged = true
		} else if before == len(frontmatter) {
			return false, fmt.Errorf("%w: server %q is not attached to this agent", ErrAgentMCPRemoval, name)
		}
	}
	draft.MCPServers = frontmatter
	return sidecarChanged, nil
}

func prepareAgentMCPSidecar(
	path string, content []byte, draft *AgentDefinitionDraft, additions []MCPServer, removals []string,
) ([]byte, []MCPServer, error) {
	if err := validateUniqueMCPJSONServerNames(additions, path); err != nil {
		return nil, nil, errors.Join(ErrInvalidAgentDefinition, err)
	}
	doc, err := loadEditableMCPJSONDocument(content, path)
	if err != nil {
		return nil, nil, err
	}
	sidecarChanged, err := removeAgentMCPServers(doc, draft, additions, removals)
	if err != nil {
		return nil, nil, err
	}
	for i, server := range additions {
		server.Name = normalizeMCPServerName(server.Name)
		if err := server.Validate(fmt.Sprintf("agent.mcp_servers[%d]", i)); err != nil {
			return nil, nil, errors.Join(ErrInvalidAgentDefinition, err)
		}
		if err := validateAgentMCPSecretRefs(server); err != nil {
			return nil, nil, errors.Join(ErrInvalidAgentDefinition, err)
		}
		if len(server.Headers) > 0 {
			return nil, nil, fmt.Errorf(
				"%w: agent header credentials require secret_headers Vault references",
				ErrInvalidAgentDefinition,
			)
		}
		if err := doc.Put(server); err != nil {
			return nil, nil, err
		}
	}
	rendered, err := doc.Bytes()
	if err != nil {
		return nil, nil, err
	}
	servers, err := parseMCPServersJSON(rendered, path, true)
	if !sidecarChanged && len(additions) == 0 {
		rendered = content
	}
	return rendered, servers, err
}

// CreateAgentDefWithMCPServers writes an authored definition and its sidecar changes together.
func CreateAgentDefWithMCPServers(
	ctx context.Context,
	path string,
	draft AgentDefinitionDraft,
	overwrite bool,
	additions []MCPServer,
	removals []string,
) (AgentDef, error) {
	return createAgentDefWithMCPServers(ctx, path, draft, overwrite, additions, removals, writeAgentMCPFile, nil)
}

// A non-empty result on error means credential references may remain on disk.
func createAgentDefWithMCPServers(
	ctx context.Context,
	path string,
	draft AgentDefinitionDraft,
	overwrite bool,
	additions []MCPServer,
	removals []string,
	write agentMCPWriter,
	update *AgentMCPUpdate,
) (result AgentDef, err error) {
	if err := ctx.Err(); err != nil {
		return AgentDef{}, err
	}
	if len(removals) != 0 && !overwrite {
		return AgentDef{}, fmt.Errorf("%w: use an agent update to remove servers", ErrAgentMCPRemoval)
	}
	if len(additions) == 0 && len(removals) == 0 {
		return createAgentDefFile(ctx, path, draft, overwrite, nil)
	}
	if _, _, err := RenderAgentDefinition(draft); err != nil {
		return AgentDef{}, err
	}
	directory, name, err := fileutil.OpenOrCreateParentDirectory(path, privateDirMode)
	if err != nil {
		return AgentDef{}, err
	}
	defer func() { err = errors.Join(err, directory.Close()) }()
	if update == nil {
		update = new(AgentMCPUpdate)
	}
	if err := update.prepare(ctx, directory, path, name); err != nil {
		return AgentDef{}, err
	}
	result, err = update.commit(ctx, directory, path, draft, overwrite, additions, removals, write)
	return result, errors.Join(err, update.finishJournals(directory))
}

func (u *AgentMCPUpdate) commit(
	ctx context.Context, directory *fileutil.Directory, path string, draft AgentDefinitionDraft, overwrite bool,
	additions []MCPServer, removals []string, write agentMCPWriter,
) (AgentDef, error) {
	definition, sidecar := &u.files[0], &u.files[1]
	if len(removals) > 0 && definition.prior == nil {
		return AgentDef{}, errAgentMCPFilesChanged
	}
	sidecarPath := filepath.Join(filepath.Dir(path), MCPJSONName)
	rendered, servers, err := prepareAgentMCPSidecar(sidecarPath, sidecar.before, &draft, additions, removals)
	if err != nil {
		return AgentDef{}, err
	}
	publish := (*agentMCPFile).publish
	if len(removals) > 0 {
		publish = (*agentMCPFile).publishRemoval
	}
	agent, err := createAgentDefFile(ctx, path, draft, overwrite, func(_ string, contents []byte) error {
		return publish(definition, ctx, directory, contents, overwrite, write)
	})
	if err == nil && (sidecar.prior != nil || len(additions) > 0) {
		err = publish(sidecar, ctx, directory, rendered, true, write)
	}
	if err == nil {
		u.writesComplete = true
		err = u.verifyPublication(ctx, directory)
	}
	if err == nil {
		agent.MCPServers = OverrideMCPServers(agent.MCPServers, servers)
		return agent, nil
	}
	if !definition.needsRecovery() && !sidecar.needsRecovery() {
		return AgentDef{}, u.WithRecoveryFiles(err)
	}
	// Finish local recovery after cancellation, including cancellation between the two writes.
	recovery, cancel := u.RecoveryContext(ctx)
	defer cancel()
	sidecarPublished := sidecar.committed != nil
	restoreErr := u.restore(recovery, directory, write)
	err = u.WithRecoveryFiles(err)
	if restoreErr != nil && sidecarPublished {
		agent.MCPServers = OverrideMCPServers(agent.MCPServers, servers)
		return agent, errors.Join(err, restoreErr)
	}
	return AgentDef{}, errors.Join(err, restoreErr)
}

// rejectConfiguredMCPReferences keeps name indirection confined to agent definitions.
func rejectConfiguredMCPReferences(servers []MCPServer) error {
	for _, server := range servers {
		if server.Reference {
			return fmt.Errorf("MCP references are only supported in agent sidecars")
		}
	}
	return nil
}

// Agent-local connections may reuse explicitly shared credentials. Use a name
// reference to attach a configured server together with its owned credentials.
func validateAgentMCPSecretRefs(server MCPServer) error {
	refs := []string{server.Auth.ClientSecretRef}
	for _, ref := range server.SecretHeaders {
		refs = append(refs, ref)
	}
	for _, ref := range server.SecretEnv {
		refs = append(refs, ref)
	}
	for _, ref := range refs {
		if ref == "" {
			continue
		}
		if err := vault.ValidateSecretRefNamespace(ref, "mcp"); err != nil {
			return err
		}
		if !strings.HasPrefix(vault.NormalizeRef(ref), vault.MCPSharedRefPrefix) {
			return fmt.Errorf("agent-local MCP credentials require explicitly shared Vault references")
		}
	}
	return nil
}

func stampAgentMCPDefinitionSources(agent *AgentDef, path string) {
	for i := range agent.MCPServers {
		agent.MCPServers[i].DefinitionSource = path
	}
}
