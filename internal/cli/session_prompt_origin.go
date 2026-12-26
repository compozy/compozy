package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/spf13/cobra"
)

const (
	fromSessionFlagName = "from-session"
	// fromSessionAuto acts as the managed session the CLI runs in (its daemon-issued environment).
	fromSessionAuto = "auto"
	// fromSessionNone acts as the operator. It is the default this release.
	fromSessionNone = "none"
)

// fromSessionHint tells a CLI caller running inside a managed session how to send as that session. Stamping
// is opt-in this release so operator semantics (interrupt, slash commands, human priority) do not change
// silently for existing scripts.
const fromSessionHint = "Hint: this prompt is sent as operator input. Pass --from-session auto to send it as " +
	"this session (%s) so the receiver sees the sender and can reply; that becomes the default in a later release."

// creatorSessionHint tells the same caller how to record this session as the creator of a new session.
const creatorSessionHint = "Hint: this session is created as the operator. Pass --from-session auto to record " +
	"this session (%s) as its creator. The default changes to auto in v0.8.21. " +
	"Use --from-session none to keep the operator."

type sessionPromptAsClient interface {
	SendSessionPromptAs(
		context.Context,
		string,
		SessionPromptRequest,
		agentidentity.Credentials,
	) (SessionPromptRecord, error)
}

type sessionPromptStreamAsClient interface {
	StreamPromptSessionAs(
		context.Context,
		string,
		SessionPromptRequest,
		agentidentity.Credentials,
		SSEHandler,
	) error
}

var (
	errPromptReplyRequiresSession = cliErrorf(
		"cli: --in-reply-to requires a calling agent session (--from-session auto or --from-session <id>)",
	)
	errPromptSupersedeRequiresSession = cliErrorf(
		"cli: --supersede requires a calling agent session (--from-session auto or --from-session <id>)",
	)
	errFromSessionAutoOutsideSession = cliErrorf(
		"cli: --from-session auto requires a managed session (%s is not set)", agentidentity.EnvSessionID,
	)
	errFromSessionBlank = cliErrorf("cli: --from-session must not be blank")
)

func bindSessionPromptOriginFlags(cmd *cobra.Command, flags *sessionPromptCommandFlags) {
	cmd.Flags().StringVar(
		&flags.fromSession,
		fromSessionFlagName,
		"",
		"Send as an agent session so the receiver sees who wrote it and can reply: a session id, or "+
			"\"auto\" for the managed session this runs in ("+agentidentity.EnvSessionID+"). "+
			"Omitted or \"none\" sends as operator input",
	)
	cmd.Flags().StringVar(
		&flags.inReplyTo,
		"in-reply-to",
		"",
		"Message id this prompt answers; requires a calling agent session",
	)
	cmd.Flags().BoolVar(
		&flags.supersede,
		"supersede",
		false,
		"Replace your own older queued prompt to the same session; requires a calling agent session",
	)
}

// originCredentials resolves which agent session, if any, the prompt is sent as. Stamping is opt-in this
// release: only --from-session auto (the daemon-issued environment) or --from-session <id> (validated by the
// daemon like every agent identity) sends as a session. The daemon trusts the local session id it receives;
// identity is not protected against a local operator who names another session. Without the flag a caller
// inside a managed session gets a one-line stderr hint and the prompt stays operator input.
func (flags *sessionPromptCommandFlags) originCredentials(
	cmd *cobra.Command,
	deps commandDeps,
	client any,
) (agentidentity.Credentials, error) {
	fromSession := strings.TrimSpace(flags.fromSession)
	if fromSession == "" {
		if err := hintFromSession(cmd, deps, fromSessionHint); err != nil {
			return agentidentity.Credentials{}, err
		}
		return agentidentity.Credentials{}, flags.requireNoReply()
	}
	credentials, err := fromSessionCredentials(cmd, deps, client, fromSession)
	if err != nil {
		return agentidentity.Credentials{}, err
	}
	if !hasOriginCredentials(credentials) {
		return agentidentity.Credentials{}, flags.requireNoReply()
	}
	return credentials, nil
}

// hintFromSession writes the hint to stderr only inside a managed session.
func hintFromSession(cmd *cobra.Command, deps commandDeps, hint string) error {
	env := agentCredentialsFromEnv(deps)
	if env.SessionID == "" {
		return nil
	}
	_, err := fmt.Fprintf(cmd.ErrOrStderr(), commandLabel(cmd, hint)+"\n", env.SessionID)
	return err
}

// fromSessionCredentials resolves a named --from-session value. "none" gives no identity.
func fromSessionCredentials(
	cmd *cobra.Command,
	deps commandDeps,
	client any,
	fromSession string,
) (agentidentity.Credentials, error) {
	env := agentCredentialsFromEnv(deps)
	switch fromSession {
	case fromSessionNone:
		return agentidentity.Credentials{}, nil
	case fromSessionAuto:
		if env.SessionID == "" {
			return agentidentity.Credentials{}, errFromSessionAutoOutsideSession
		}
		return env, nil
	case env.SessionID:
		return env, nil
	}
	lookup, ok := client.(agentSessionClient)
	if !ok {
		return agentidentity.Credentials{}, cliErrorf("cli: --from-session requires a daemon session lookup")
	}
	record, err := lookup.GetSessionForRouting(cmd.Context(), fromSession)
	if err != nil {
		return agentidentity.Credentials{}, wrapCLIError("cli: resolve --from-session %q", err, fromSession)
	}
	return agentidentity.Credentials{SessionID: fromSession, AgentName: strings.TrimSpace(record.AgentName)}, nil
}

func fromSessionFlagIsBlank(cmd *cobra.Command, value string) bool {
	return cmd.Flags().Changed(fromSessionFlagName) && strings.TrimSpace(value) == ""
}

func (flags *sessionPromptCommandFlags) requireNoReply() error {
	if strings.TrimSpace(flags.inReplyTo) != "" {
		return errPromptReplyRequiresSession
	}
	if flags.supersede {
		return errPromptSupersedeRequiresSession
	}
	return nil
}

func (flags *sessionPromptCommandFlags) validateOriginFlags(cmd *cobra.Command) error {
	if fromSessionFlagIsBlank(cmd, flags.fromSession) {
		return errFromSessionBlank
	}
	if cmd.Flags().Changed("in-reply-to") && strings.TrimSpace(flags.inReplyTo) == "" {
		return cliErrorf("cli: --in-reply-to must not be blank")
	}
	if flags.steer &&
		(cmd.Flags().Changed(fromSessionFlagName) || cmd.Flags().Changed("in-reply-to") || flags.supersede) {
		return cliErrorf("cli: --from-session, --in-reply-to, and --supersede apply only to submitted prompts")
	}
	return nil
}

func hasOriginCredentials(credentials agentidentity.Credentials) bool {
	return strings.TrimSpace(credentials.SessionID) != ""
}

func sendSessionPromptWithOrigin(
	ctx context.Context,
	client sessionPromptClient,
	id string,
	request SessionPromptRequest,
	credentials agentidentity.Credentials,
) (SessionPromptRecord, error) {
	if asClient, ok := client.(sessionPromptAsClient); ok && hasOriginCredentials(credentials) {
		return asClient.SendSessionPromptAs(ctx, id, request, credentials)
	}
	return client.SendSessionPrompt(ctx, id, request)
}

func streamSessionPromptWithOrigin(
	ctx context.Context,
	client sessionPromptStreamClient,
	id string,
	request SessionPromptRequest,
	credentials agentidentity.Credentials,
	handler SSEHandler,
) error {
	if asClient, ok := client.(sessionPromptStreamAsClient); ok && hasOriginCredentials(credentials) {
		return asClient.StreamPromptSessionAs(ctx, id, request, credentials, handler)
	}
	return client.StreamPromptSession(ctx, id, request, handler)
}
