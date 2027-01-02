package cli

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/api/contract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	shellquote "github.com/kballard/go-shellquote"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const sessionCreateExample = `  # Start a session in the current workspace using the configured default agent
  compozy session new

  # Let Auto select a computer for the current workspace
  compozy session new --computer auto

  # Start a named session for a specific registered workspace and agent
  compozy session new --workspace checkout-api --agent reviewer --name review-api

  # Auto-register an absolute workspace path before creating the session
  compozy session new --cwd "$PWD" --agent reviewer

  # Start a session inside a session folder
  compozy session new --agent reviewer --folder sfold-1234

  # Start a recovery session for a failed parent session
  compozy session new --agent codex --parent sess_01J9R2K7M4T1 --lineage-kind recovery

  # Record the managed session that runs the command as the creator
  compozy session new --agent reviewer --from-session auto`

const sessionNewWorktreeAutoValue = "__compozy_auto__"

type sessionCreateCommandFlags struct {
	userScope      bool
	agentName      string
	cwd            string
	name           string
	workspaceRef   string
	parentID       string
	lineageKind    string
	folderID       string
	worktreeRef    string
	newWorktree    string
	fromSession    string
	idempotencyKey string
}

func newSessionCreateCommand(deps commandDeps) *cobra.Command {
	flags := &sessionCreateCommandFlags{}
	cmd := &cobra.Command{
		Use:     sessionNewKey,
		Short:   "Create a new session",
		Example: sessionCreateExample,
		Args:    sessionNewArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return flags.run(cmd, deps)
		},
	}
	cmd.Flags().
		StringVar(&flags.idempotencyKey, "idempotency-key", "", "Stable retry key (Auto generates one when omitted)")
	cmd.Flags().BoolVar(&flags.userScope, "user", false, "Create a session in User scope")
	cmd.Flags().StringVar(&flags.agentName, "agent", "", "Agent definition name (defaults to config default)")
	cmd.Flags().
		StringVar(&flags.workspaceRef, workspaceSkillSource, "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(&flags.cwd, "cwd", "", "Absolute workspace directory to auto-register")
	cmd.Flags().StringVar(&flags.worktreeRef, "worktree", "", "Start in an existing ready worktree")
	cmd.Flags().
		StringVar(&flags.newWorktree, "new-worktree", "", "Create a worktree before starting; optionally provide its name")
	cmd.Flags().Lookup("new-worktree").NoOptDefVal = sessionNewWorktreeAutoValue
	cmd.Flags().StringVar(&flags.name, sessionNameKey, "", "Optional session label")
	cmd.Flags().
		StringVar(&flags.folderID, sessionFolderFlagName, "", "Create the session at the end of this session folder")
	cmd.Flags().
		StringVar(&flags.parentID, "parent", "", "Record a same-workspace parent session as creation provenance")
	cmd.Flags().StringVar(
		&flags.lineageKind,
		"lineage-kind",
		"",
		"Relation to --parent: provenance (default) or recovery",
	)
	cmd.Flags().StringVar(
		&flags.fromSession,
		fromSessionFlagName,
		"",
		"Use a session ID, \"auto\" for the current managed session, or \"none\" for the operator. "+
			"The default is \"auto\" inside a managed session and \"none\" elsewhere",
	)
	cmd.MarkFlagsMutuallyExclusive("user", "workspace")
	cmd.MarkFlagsMutuallyExclusive("user", "cwd")
	cmd.MarkFlagsMutuallyExclusive("user", "worktree")
	cmd.MarkFlagsMutuallyExclusive("user", "new-worktree")
	cmd.MarkFlagsMutuallyExclusive("cwd", "worktree", "new-worktree")
	return cmd
}

// sessionNewArgs refuses a word that Cobra would drop. Without the check, the word looks like the
// name of the agent or of the worktree, and the session starts with the defaults.
func sessionNewArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	pattern := "cli: unexpected argument %q; use --agent %q to choose the agent"
	if name, err := cmd.Flags().GetString("new-worktree"); err == nil && name == sessionNewWorktreeAutoValue {
		pattern = "cli: unexpected argument %q; use --new-worktree=%q to name the worktree"
	}
	return withCommandExitCode(2, cliErrorf(pattern, args[0], args[0]))
}

func (flags *sessionCreateCommandFlags) run(cmd *cobra.Command, deps commandDeps) error {
	if strings.TrimSpace(flags.lineageKind) != "" && strings.TrimSpace(flags.parentID) == "" {
		return cliErrorf("cli: --lineage-kind requires --parent")
	}
	if fromSessionFlagIsBlank(cmd, flags.fromSession) {
		return errFromSessionBlank
	}
	client, auto, err := sessionCreateClient(deps)
	if err != nil {
		return err
	}
	if err := warnLegacyAutoComputer(cmd, deps, client); err != nil {
		return err
	}
	if err := prepareProfileReadSelection(cmd, deps, optionalProfileResolutionClient(client), client); err != nil {
		return err
	}
	workspaceRef := flags.workspaceRef
	if flags.userScope {
		workspaceRef = workspaceaccess.UserSelector
	}
	workspace, workspacePath, err := resolveSessionCreateWorkspace(cmd, deps, client, workspaceRef, flags.cwd)
	if err != nil {
		return err
	}
	creator, err := flags.creatorCredentials(cmd, deps, client)
	if err != nil {
		return err
	}
	request := CreateSessionRequest{
		AgentName:       flags.agentName,
		Name:            flags.name,
		Workspace:       workspace,
		WorkspacePath:   workspacePath,
		Worktree:        strings.TrimSpace(flags.worktreeRef),
		ParentSessionID: strings.TrimSpace(flags.parentID),
		LineageKind:     strings.TrimSpace(flags.lineageKind),
		FolderID:        strings.TrimSpace(flags.folderID),
		NewWorktree:     sessionNewWorktreeRequest(cmd.Flags().Changed("new-worktree"), flags.newWorktree),
	}
	request.IdempotencyKey = strings.TrimSpace(flags.idempotencyKey)
	if auto {
		request.Computer = automaticComputer
		request.IdempotencyKey, err = deriveIdempotencyKey(request.IdempotencyKey)
		if err != nil {
			return err
		}
	}
	// Only the create request carries the identity, so the lookups before it keep the access of the operator.
	created, err := client.CreateSession(withClientAgentCredentials(cmd.Context(), creator), request)
	if err != nil {
		if auto {
			return autoCreateFailure(cmd, &request, err)
		}
		return sessionCreatorRefusal(err)
	}
	return writeCommandOutput(cmd, sessionBundle(&created, deps.now))
}

// Keep the resolved project and profile even if the next invocation has a different working directory.
func autoCreateFailure(cmd *cobra.Command, req *CreateSessionRequest, err error) error {
	api, ok := errors.AsType[*daemonAPIError](err)
	if !ok || api.payload.Code != "session_create_unconfirmed" || !api.payload.Retryable {
		return sessionCreatorRefusal(err)
	}
	args := append(
		strings.Fields(cmd.CommandPath()),
		"--"+computerFlagName, automaticComputer, "--"+workspaceFlagName, req.Workspace,
	)
	if profile, ok := commandProfileResolution(cmd); ok && profile.Profile.Name != "" {
		args = append(args, "--profile", profile.Profile.Name)
	}
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		switch flag.Name {
		case computerFlagName, workspaceFlagName, profileFlagName, "user", "cwd", "idempotency-key":
			return
		case "new-worktree":
			if flag.Value.String() == sessionNewWorktreeAutoValue {
				args = append(args, "--new-worktree")
				return
			}
		}
		args = append(args, "--"+flag.Name+"="+flag.Value.String())
	})
	retry := shellquote.Join(append(args, "--idempotency-key", req.IdempotencyKey)...)
	failure := *api
	failure.payload.Details = map[string]string{}
	maps.Copy(failure.payload.Details, api.payload.Details)
	failure.payload.Details[idempotencyKeyField] = req.IdempotencyKey
	failure.payload.Details["retry_command"] = retry
	failure.payload.Error += "\n" + commandLabel(cmd, "Retry within 10 minutes with this command.") + "\n" + retry
	return &failure
}

// A linked computer named auto takes precedence until v0.10.0. Only session creation
// interprets a missing computer with that name as a request for automatic placement.
func sessionCreateClient(deps commandDeps) (DaemonClient, bool, error) {
	client, err := clientFromDeps(deps)
	if err == nil || deps.computerTarget == nil {
		return client, false, err
	}
	selection, explicit := deps.computerTarget()
	failure, ok := errors.AsType[*daemonAPIError](err)
	if !explicit || selection != automaticComputer || !ok || failure.payload.Code != computerNotFoundCode {
		return nil, false, err
	}
	deps.computerTarget = nil
	client, err = clientFromDeps(deps)
	return client, true, err
}

// Remove this warning with the legacy name lookup in v0.10.0.
func warnLegacyAutoComputer(cmd *cobra.Command, deps commandDeps, client DaemonClient) error {
	remote, ok := client.(*daemonClient)
	if !ok || remote.target.computerID == "" || deps.computerTarget == nil {
		return nil
	}
	if name, selected := deps.computerTarget(); !selected || name != automaticComputer {
		return nil
	}
	const message = "auto names a computer here. Use its ID %s. From v0.10.0, auto selects a computer."
	_, err := fmt.Fprintf(cmd.ErrOrStderr(), commandLabel(cmd, message)+"\n", remote.target.computerID)
	return err
}

// creatorCredentials uses the calling session by default. A refused identity must
// reach the caller without a retry under operator authority.
func (flags *sessionCreateCommandFlags) creatorCredentials(
	cmd *cobra.Command,
	deps commandDeps,
	client any,
) (agentidentity.Credentials, error) {
	if fromSession := strings.TrimSpace(flags.fromSession); fromSession != "" {
		return fromSessionCredentials(cmd, deps, client, fromSession)
	}
	env := agentCredentialsFromEnv(deps)
	if env.SessionID == "" {
		return agentidentity.Credentials{}, nil
	}
	return env, nil
}

// sessionCreatorRefusal names the way to continue when the daemon does not accept the creator session.
func sessionCreatorRefusal(err error) error {
	item, ok := diagnosticspkg.ItemFromError(err)
	if !ok {
		return err
	}
	switch item.Code {
	case contract.CodeIdentityRequired, contract.CodeIdentityStale, contract.CodeIdentityMismatch:
		item.SuggestedCommand = "compozy session new --from-session none"
		return diagnosticspkg.NewStructuredError(item, err)
	default:
		return err
	}
}

func sessionNewWorktreeRequest(changed bool, name string) *contract.NewSessionWorktreeRequest {
	if !changed {
		return nil
	}
	name = strings.TrimSpace(name)
	if name == sessionNewWorktreeAutoValue {
		name = ""
	}
	return &contract.NewSessionWorktreeRequest{Name: name}
}
