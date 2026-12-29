package mcp

import (
	"context"
	"errors"
	"net/http"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// ResolvedServer binds one MCP config to its OAuth credential owner.
type ResolvedServer struct {
	catalogBinding          catalogBinding
	credentialEpoch         mcpauth.CredentialEpoch
	remoteAuth              *remoteAuthorization
	requestHeaders          http.Header
	listingSpec             *mcpStdioSpec
	listingBinding          string
	authRevision            uint64
	requireResourceMetadata bool
	// toolCallLimit marks a connection for a tool call, which gets its limit from its context.
	toolCallLimit time.Duration

	ConsentScope           mcpauth.ConsentScope
	ReadOnlyOverrideOrigin *toolspkg.MCPReadOnlyOverrideOrigin
	Server                 compozyconfig.MCPServer
	Target                 mcpauth.Target
	HealthKey              RuntimeHealthKey
	// ProjectDir is the root folder of the project that owns a stdio server. It is empty for a user or
	// profile server. It stays out of Server.CWD, because the definition digest includes that field.
	ProjectDir string
}

// ServerResolver returns the daemon-visible MCP server selected by one source.
// definitionOwner constrains diagnostic lookups; discovered tools use their ResourceID.
type ServerResolver interface {
	ResolveMCPServer(ctx context.Context, source toolspkg.SourceRef, definitionOwner string) (ResolvedServer, error)
}

// ServerResolverFunc adapts a function into a server resolver.
type ServerResolverFunc func(
	ctx context.Context,
	source toolspkg.SourceRef,
	definitionOwner string,
) (ResolvedServer, error)

// ResolveMCPServer returns the configured MCP server selected by source.
func (f ServerResolverFunc) ResolveMCPServer(
	ctx context.Context,
	source toolspkg.SourceRef, definitionOwner string,
) (ResolvedServer, error) {
	if f == nil {
		return ResolvedServer{}, errors.New("mcp: server resolver is unavailable")
	}
	return f(ctx, source, definitionOwner)
}

func (r *ResolvedServer) overrideOrigin() toolspkg.MCPReadOnlyOverrideOrigin {
	if r.ReadOnlyOverrideOrigin == nil {
		return ""
	}
	return *r.ReadOnlyOverrideOrigin
}
