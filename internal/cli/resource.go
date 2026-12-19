package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/resources"
	"github.com/spf13/cobra"
)

const (
	taskOwnerKey = "owner"
)

const (
	resourceCreatedValue = "Created"
	resourceKindValue    = "Kind"
	resourceOwnerValue   = "Owner"
	resourceScopeValue   = "Scope"
	resourceSourceValue  = "Source"
	resourceStatusValue  = "Status"
	resourceUpdatedValue = "Updated"
	resourceVersionValue = "Version"
	resourceCreatedAtKey = "created_at"
	resourceDeletedKey   = "deleted"
	resourceKindKey      = "kind"
	resourceListKey      = "list"
	resourceResourceKey  = "resource"
	resourceStatusKey    = "status"
)

type resourcePutInput struct {
	scopeKind       string
	workspaceRef    string
	spec            string
	specFile        string
	expectedVersion int64
}

func newResourceCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   resourceResourceKey,
		Short: "Manage desired-state resources",
	}
	cmd.AddCommand(newResourceListCommand(deps))
	cmd.AddCommand(newResourceGetCommand(deps))
	cmd.AddCommand(newResourcePutCommand(deps))
	cmd.AddCommand(newResourceDeleteCommand(deps))
	return cmd
}

func newResourceListCommand(deps commandDeps) *cobra.Command {
	var query ResourceListQuery
	var (
		kindRaw       string
		scopeKindRaw  string
		workspaceRef  string
		ownerKindRaw  string
		sourceKindRaw string
	)
	cmd := &cobra.Command{
		Use:   resourceListKey,
		Short: "List desired-state resources",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			query.Kind = resources.ResourceKind(strings.TrimSpace(kindRaw))
			query.ScopeKind = resources.ResourceScopeKind(scopeKindRaw).Normalize()
			if query.ScopeKind != "" {
				if err := query.ScopeKind.Validate("scope_kind"); err != nil {
					return resourceScopeError(err, "--scope-kind", query.ScopeKind)
				}
			}
			workspaceID, err := resolveResourceListWorkspace(
				cmd,
				deps,
				client,
				query.ScopeKind,
				workspaceRef,
			)
			if err != nil {
				return err
			}
			if workspaceID != "" {
				query.ScopeKind = resources.ResourceScopeKindWorkspace
				query.ScopeID = workspaceID
			}
			query.OwnerKind = resources.ResourceOwnerKind(strings.TrimSpace(ownerKindRaw))
			query.SourceKind = resources.ResourceSourceKind(strings.TrimSpace(sourceKindRaw))
			records, err := client.ListResources(cmd.Context(), query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, resourceListBundle(records))
		},
	}
	cmd.Flags().StringVar(&kindRaw, resourceKindKey, "", "Filter by resource kind")
	cmd.Flags().StringVar(&scopeKindRaw, "scope-kind", "", "Filter by scope kind")
	cmd.Flags().StringVar(&workspaceRef, "workspace", "", "Override workspace filter (ID, name, or path)")
	cmd.Flags().StringVar(&ownerKindRaw, "owner-kind", "", "Filter by owner kind")
	cmd.Flags().StringVar(&query.OwnerID, "owner-id", "", "Filter by owner id")
	cmd.Flags().StringVar(&sourceKindRaw, "source-kind", "", "Filter by source kind")
	cmd.Flags().StringVar(&query.SourceID, "source-id", "", "Filter by source id")
	cmd.Flags().IntVar(&query.Limit, "last", 0, "Maximum number of resources to return")
	return cmd
}

func newResourceGetCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <kind> <id>",
		Short: "Show one desired-state resource",
		Args:  exactTwoNonBlankArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			record, err := client.GetResource(cmd.Context(), args[0], args[1])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, resourceBundle(record))
		},
	}
	return cmd
}

func newResourcePutCommand(deps commandDeps) *cobra.Command {
	var input resourcePutInput
	cmd := &cobra.Command{
		Use:   "put <kind> <id>",
		Short: "Create or update one desired-state resource",
		Args:  exactTwoNonBlankArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			workspaceID, err := resolveResourcePutWorkspace(cmd, deps, client, input)
			if err != nil {
				return err
			}
			request, err := buildResourcePutRequest(cmd, input, workspaceID)
			if err != nil {
				return err
			}
			record, err := client.PutResource(cmd.Context(), args[0], args[1], request)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, resourceBundle(record))
		},
	}
	cmd.Flags().
		StringVar(
			&input.scopeKind,
			automationScopeKey,
			string(resources.ResourceScopeKindUser),
			"Scope kind: user, workspace, profile, or workspace_profile",
		)
	cmd.Flags().
		StringVar(&input.workspaceRef, "workspace", "", "Override workspace binding (ID, name, or path)")
	cmd.Flags().StringVar(&input.spec, "spec", "", "Inline JSON resource spec")
	cmd.Flags().StringVar(&input.specFile, "spec-file", "", "Path to JSON resource spec file, or '-' for stdin")
	cmd.Flags().Int64Var(&input.expectedVersion, "expected-version", 0, "Optimistic version for updates")
	return cmd
}

func newResourceDeleteCommand(deps commandDeps) *cobra.Command {
	var expectedVersion int64
	cmd := &cobra.Command{
		Use:   "delete <kind> <id>",
		Short: "Delete one desired-state resource",
		Args:  exactTwoNonBlankArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if expectedVersion <= 0 {
				return cliErrorf("cli: --expected-version must be positive")
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			if err := client.DeleteResource(cmd.Context(), args[0], args[1], ResourceDeleteRequest{
				ExpectedVersion: expectedVersion,
			}); err != nil {
				return err
			}
			return writeCommandOutput(cmd, resourceDeleteBundle(args[0], args[1], expectedVersion))
		},
	}
	cmd.Flags().Int64Var(&expectedVersion, "expected-version", 0, "Version required for optimistic delete")
	mustMarkFlagRequired(cmd, "expected-version")
	return cmd
}

func resolveResourceListWorkspace(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	scope resources.ResourceScopeKind,
	workspaceRef string,
) (string, error) {
	if scope == resources.ResourceScopeKindWorkspace {
		resolution, err := resolveCommandWorkspace(
			cmd.Context(),
			cmd,
			deps,
			client,
			workspaceResolutionRequest{FlagRef: workspaceRef},
		)
		if err != nil {
			return "", err
		}
		return resolution.ID, nil
	}
	if scope == resources.ResourceScopeKindUser && strings.TrimSpace(workspaceRef) != "" {
		return "", cliErrorf("cli: --workspace cannot be combined with --scope-kind user")
	}
	return resolveOptionalWorkspaceOverride(
		cmd.Context(),
		cmd,
		deps,
		client,
		workspaceRef,
	)
}

func resolveResourcePutWorkspace(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	input resourcePutInput,
) (string, error) {
	scope := resources.ResourceScopeKind(strings.TrimSpace(input.scopeKind))
	if scope != resources.ResourceScopeKindWorkspace {
		if strings.TrimSpace(input.workspaceRef) != "" {
			return "", cliErrorf("cli: --workspace requires --scope workspace")
		}
		return "", nil
	}
	resolution, err := resolveCommandWorkspace(
		cmd.Context(),
		cmd,
		deps,
		client,
		workspaceResolutionRequest{FlagRef: input.workspaceRef},
	)
	if err != nil {
		return "", err
	}
	return resolution.ID, nil
}

func buildResourcePutRequest(
	cmd *cobra.Command,
	input resourcePutInput,
	workspaceID string,
) (ResourcePutRequest, error) {
	spec, err := resolveResourceSpec(cmd, input.spec, input.specFile)
	if err != nil {
		return ResourcePutRequest{}, err
	}
	scope := resources.ResourceScope{
		Kind: resources.ResourceScopeKind(strings.TrimSpace(input.scopeKind)),
		ID:   strings.TrimSpace(workspaceID),
	}
	if err := scope.Validate(automationScopeKey); err != nil {
		return ResourcePutRequest{}, resourceScopeError(fmt.Errorf("cli: %w", err), "--scope", scope.Kind)
	}
	return ResourcePutRequest{
		Scope:           scope.Normalize(),
		ExpectedVersion: input.expectedVersion,
		Spec:            spec,
	}, nil
}

func resourceScopeError(cause error, flag string, kind resources.ResourceScopeKind) error {
	return &cliContextError{cause: cause, render: func(format OutputFormat) string {
		if format != OutputHuman || !usePortuguese() {
			return cause.Error()
		}
		if errors.Is(cause, resources.ErrInvalidScopeBinding) {
			switch kind {
			case resources.ResourceScopeKindUser:
				return format.label("cli: user scope requires an empty ID")
			case resources.ResourceScopeKindWorkspaceProfile:
				return format.label(
					"cli: workspace_profile requires an ID of the form <workspace_id>@pf:<profile_name>",
				)
			default:
				return fmt.Sprintf(format.label("cli: scope %q requires an ID"), kind)
			}
		}
		return fmt.Sprintf(
			format.label("cli: invalid %s value %q. Use user, workspace, profile, or workspace_profile"),
			flag, kind,
		)
	}}
}

func resolveResourceSpec(cmd *cobra.Command, inline string, filePath string) (json.RawMessage, error) {
	inlineChanged := cmd.Flags().Lookup("spec") != nil && cmd.Flags().Lookup("spec").Changed
	filePath = strings.TrimSpace(filePath)
	if inlineChanged && filePath != "" {
		return nil, cliErrorf("cli: provide --spec or --spec-file, not both")
	}
	if inlineChanged {
		return compactResourceJSON("spec", inline)
	}
	if filePath == "" {
		return nil, cliErrorf("cli: --spec or --spec-file is required")
	}
	var payload []byte
	var err error
	if filePath == "-" {
		payload, err = io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return nil, wrapCLIError("cli: read resource spec stdin", err)
		}
	} else {
		payload, err = os.ReadFile(filePath)
		if err != nil {
			return nil, wrapCLIError("cli: read resource spec file", err)
		}
	}
	return compactResourceJSON("spec", string(payload))
}

func compactResourceJSON(name string, raw string) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, cliErrorf("cli: --%s requires valid JSON", name)
	}
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, []byte(trimmed)); err != nil {
		return nil, wrapCLIError("cli: invalid --%s JSON", err, name)
	}
	return json.RawMessage(compacted.String()), nil
}

func resourceListBundle(items []ResourceRecord) outputBundle {
	return listBundle(
		struct {
			Records []ResourceRecord `json:"records"`
		}{Records: items},
		items,
		"Resources",
		[]string{cliKindHeader, "ID", "VERSION", "SCOPE", "OWNER", automationSourceHeader},
		"resources",
		[]string{resourceKindKey, "id", versionKey, automationScopeKey, taskOwnerKey, automationSourceKey},
		OutputHuman.resourceRow,
		OutputToon.resourceRow,
	)
}

func resourceBundle(item ResourceRecord) outputBundle {
	return outputBundle{
		jsonValue: struct {
			Record ResourceRecord `json:"record"`
		}{Record: item},
		human: func() (string, error) {
			return renderHumanSection("Resource", []keyValue{
				{Label: resourceKindValue, Value: stringOrDash(OutputHuman.resourceKind(string(item.Kind)))},
				{Label: "ID", Value: stringOrDash(item.ID)},
				{Label: resourceVersionValue, Value: humanNumber(item.Version)},
				{Label: resourceScopeValue, Value: stringOrDash(OutputHuman.formatResourceScope(item.Scope))},
				{Label: resourceOwnerValue, Value: stringOrDash(OutputHuman.formatResourceOwner(item.Owner))},
				{Label: resourceSourceValue, Value: stringOrDash(OutputHuman.formatResourceSource(item.Source))},
				{Label: resourceCreatedValue, Value: stringOrDash(humanTime(item.CreatedAt))},
				{Label: resourceUpdatedValue, Value: stringOrDash(humanTime(item.UpdatedAt))},
				{Label: "Spec", Value: stringOrDash(compactJSON(item.Spec))},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(resourceResourceKey, []string{
				resourceKindKey,
				"id",
				versionKey,
				automationScopeKey,
				taskOwnerKey,
				automationSourceKey,
				resourceCreatedAtKey,
				automationUpdatedAtKey,
				"spec",
			}, []string{
				string(item.Kind),
				item.ID,
				fmt.Sprintf("%d", item.Version),
				OutputToon.formatResourceScope(item.Scope),
				OutputToon.formatResourceOwner(item.Owner),
				OutputToon.formatResourceSource(item.Source),
				formatTime(item.CreatedAt),
				formatTime(item.UpdatedAt),
				compactJSON(item.Spec),
			}), nil
		},
	}
}

func resourceDeleteBundle(kind string, id string, version int64) outputBundle {
	item := struct {
		Kind            string `json:"kind"`
		ID              string `json:"id"`
		ExpectedVersion int64  `json:"expected_version"`
		Status          string `json:"status"`
	}{
		Kind:            strings.TrimSpace(kind),
		ID:              strings.TrimSpace(id),
		ExpectedVersion: version,
		Status:          resourceDeletedKey,
	}
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			return renderHumanSection("Resource", []keyValue{
				{Label: resourceKindValue, Value: stringOrDash(OutputHuman.resourceKind(item.Kind))},
				{Label: "ID", Value: stringOrDash(item.ID)},
				{Label: "Expected Version", Value: humanNumber(item.ExpectedVersion)},
				{Label: resourceStatusValue, Value: humanLabel(item.Status)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				resourceResourceKey,
				[]string{resourceKindKey, "id", "expected_version", resourceStatusKey},
				[]string{item.Kind, item.ID, fmt.Sprintf("%d", item.ExpectedVersion), item.Status},
			), nil
		},
	}
}

func (format OutputFormat) resourceRow(item ResourceRecord) []string {
	return []string{
		format.resourceKind(string(item.Kind)),
		item.ID,
		format.number(item.Version),
		format.formatResourceScope(item.Scope),
		format.formatResourceOwner(item.Owner),
		format.formatResourceSource(item.Source),
	}
}

func (format OutputFormat) formatResourceScope(scope resources.ResourceScope) string {
	normalized := scope.Normalize()
	return format.resourceReference(string(normalized.Kind), normalized.ID)
}

func (format OutputFormat) formatResourceOwner(owner resources.ResourceOwner) string {
	normalized := owner.Normalize()
	return format.resourceReference(string(normalized.Kind), normalized.ID)
}

func (format OutputFormat) formatResourceSource(source resources.ResourceSource) string {
	normalized := source.Normalize()
	return format.resourceReference(string(normalized.Kind), normalized.ID)
}

func (format OutputFormat) resourceReference(kind, id string) string {
	label := format.domainLabel("resource_reference.", kind)
	if id == "" {
		return label
	}
	return label + ":" + id
}

// Resource commands accept the kind as a positional argument.
func (format OutputFormat) resourceKind(kind string) string {
	label := format.domainLabel("resource_kind.", kind)
	if strings.EqualFold(label, kind) {
		return kind
	}
	return label + " (" + kind + ")"
}
