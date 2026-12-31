package cli

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/spf13/cobra"
)

const (
	fromSessionFlagName = "from-session"
	// fromSessionAuto acts as the managed session the CLI runs in (its daemon-issued environment).
	fromSessionAuto = "auto"
	// fromSessionNone acts as the operator.
	fromSessionNone = "none"
)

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
		"Send as a session ID, auto for this session, or none for the operator. "+
			"The default is auto inside a managed session and none elsewhere. "+
			"With --computer, a managed session always sends as itself",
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

// originCredentials uses the calling session by default. Outside a managed session, the operator sends.
func (flags *sessionPromptCommandFlags) originCredentials(
	cmd *cobra.Command,
	deps commandDeps,
	client any,
) (agentidentity.Credentials, error) {
	credentials := agentCredentialsFromEnv(deps)
	if fromSession := strings.TrimSpace(flags.fromSession); fromSession != "" {
		var err error
		credentials, err = fromSessionCredentials(cmd, deps, client, fromSession)
		if err != nil {
			return agentidentity.Credentials{}, err
		}
	}
	if !hasOriginCredentials(credentials) {
		return agentidentity.Credentials{}, flags.requireNoReply()
	}
	return credentials, nil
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
