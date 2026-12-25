package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"maps"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/resources"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func validateAndEncodeTool(
	ctx context.Context,
	codec resources.KindCodec[toolspkg.Tool],
	scope resources.ResourceScope,
	spec toolspkg.Tool,
) (toolspkg.Tool, []byte, error) {
	encoded, err := codec.Encode(spec)
	if err != nil {
		return toolspkg.Tool{}, nil, err
	}
	validated, err := codec.DecodeAndValidate(ctx, scope.Normalize(), encoded)
	if err != nil {
		return toolspkg.Tool{}, nil, err
	}
	canonical, err := codec.Encode(validated)
	if err != nil {
		return toolspkg.Tool{}, nil, err
	}
	return validated, canonical, nil
}

func validateAndEncodeMCPServer(
	ctx context.Context,
	codec resources.KindCodec[compozyconfig.MCPServer],
	scope resources.ResourceScope,
	spec compozyconfig.MCPServer,
) (compozyconfig.MCPServer, []byte, error) {
	encoded, err := codec.Encode(spec)
	if err != nil {
		return compozyconfig.MCPServer{}, nil, err
	}
	validated, err := codec.DecodeAndValidate(ctx, scope.Normalize(), encoded)
	if err != nil {
		return compozyconfig.MCPServer{}, nil, err
	}
	canonical, err := codec.Encode(validated)
	if err != nil {
		return compozyconfig.MCPServer{}, nil, err
	}
	return validated, canonical, nil
}

func contentAddressedManagedPublicationID(
	prefix string,
	scope resources.ResourceScope,
	sourceKey string,
	encoded []byte,
) string {
	sum := sha256.Sum256([]byte(
		string(scope.Kind) + "\x00" + scope.ID + "\x00" + strings.TrimSpace(sourceKey) + "\x00" + string(encoded),
	))
	return prefix + hex.EncodeToString(sum[:12])
}

func extensionSourceKeyPublicationID(sourceKey string) string {
	return strings.TrimSpace(sourceKey)
}

func managedPublicationID(
	prefix string,
	scope resources.ResourceScope,
	sourceKey string,
	encoded []byte,
	owner *resources.ResourceOwner,
) string {
	if owner == nil || owner.Kind.Normalize() != extensionResourceOwnerKind {
		return contentAddressedManagedPublicationID(prefix, scope, sourceKey, encoded)
	}
	id := extensionSourceKeyPublicationID(sourceKey)
	normalizedScope := scope.Normalize()
	switch normalizedScope.Kind {
	case resources.ResourceScopeKindWorkspace:
		return id + "/workspace/" + normalizedScope.ID
	case resources.ResourceScopeKindProfile:
		return id + "/profile/" + normalizedScope.ID
	case resources.ResourceScopeKindWorkspaceProfile:
		return id + "/workspace_profile/" + normalizedScope.ID
	}
	return id
}

func cloneResourceRecords[T any](records []resources.Record[T], cloneSpec func(T) T) []resources.Record[T] {
	if len(records) == 0 {
		return nil
	}
	cloned := make([]resources.Record[T], len(records))
	for idx := range records {
		cloned[idx] = cloneResourceRecord(records[idx], cloneSpec)
	}
	return cloned
}

func cloneResourceRecord[T any](record resources.Record[T], cloneSpec func(T) T) resources.Record[T] {
	if cloneSpec != nil {
		record.Spec = cloneSpec(record.Spec)
	}
	return record
}

func cloneDaemonMCPServer(src compozyconfig.MCPServer) compozyconfig.MCPServer {
	var disabled *bool
	if src.Disabled != nil {
		disabled = new(*src.Disabled)
	}
	return compozyconfig.MCPServer{
		Disabled:         disabled,
		AgentPlugin:      src.AgentPlugin,
		Name:             src.Name,
		DefinitionSource: src.DefinitionSource,
		Reference:        src.Reference,
		Owner:            src.Owner,
		RuntimeName:      src.RuntimeName,
		CatalogEntry:     src.CatalogEntry,
		CatalogVersion:   src.CatalogVersion,
		Transport:        src.Transport,
		Command:          src.Command,
		CWD:              src.CWD,
		HomePolicy:       src.HomePolicy,
		ToolTimeout:      src.ToolTimeout,
		Args:             slices.Clone(src.Args),
		Env:              cloneStringMap(src.Env),
		SecretEnv:        cloneStringMap(src.SecretEnv),
		URL:              src.URL,
		Headers:          cloneStringMap(src.Headers),
		SecretHeaders:    cloneStringMap(src.SecretHeaders),
		InputValues:      maps.Clone(src.InputValues),
		Auth: compozyconfig.MCPAuthConfig{
			Registration:    src.Auth.Registration,
			IssuerURL:       src.Auth.IssuerURL,
			ClientID:        src.Auth.ClientID,
			ClientSecretRef: src.Auth.ClientSecretRef,
			Scopes:          slices.Clone(src.Auth.Scopes),
		},
	}
}
