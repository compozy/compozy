package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

const (
	sessionContinueRouteFlag = "route"
	errContinueRouteRuntime  = "cli: --route cannot be combined with runtime flags " +
		"(--provider, --model, --reasoning-effort, --speed, --acp-option)"
	errDeriveFencesTogether = "cli: set all transcript fence flags together or omit all three"
)

var sessionContinueRuntimeFlags = []string{
	"provider", agentModelKey, "reasoning-effort", agentSpeedField, "acp-option",
}

// SessionContinueRequest is the daemon continue request.
type SessionContinueRequest = contract.ContinueSessionRequest

// SessionDeriveRecord is the daemon continue/fork response.
type SessionDeriveRecord = contract.SessionDeriveResponse

// cliUsageError is a command-line usage error; the process exits with status 2.
type cliUsageError struct {
	message string
}

func (e *cliUsageError) Error() string { return e.message }

func (e *cliUsageError) cliExitCode() int { return 2 }

func newCLIUsageError(message string) error {
	return &cliUsageError{message: message}
}

type sessionContinueFlags struct {
	agent, provider, model, reasoningEffort, speed string
	acpOptions                                     []string
	route                                          int
	name, message, idempotencyKey                  string
	epoch, generation, maxSequence                 int64
	replaceSource                                  bool
}

func newSessionContinueCommand(deps commandDeps) *cobra.Command {
	var flags sessionContinueFlags
	cmd := &cobra.Command{
		Use:   "continue <session-id>",
		Short: "Continue a session with another agent, runtime, or declared route",
		Long: "Start a new session for another agent with the source conversation carried over as " +
			"historical context. Use --replace-source to stop and hide the source. Re-running with the same " +
			"--idempotency-key and arguments prints the recorded result instead of creating a second session.",
		Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			request, err := buildSessionContinueRequest(cmd, &flags)
			if err != nil {
				return err
			}
			request.Message, err = messageFromFile(cmd, request.Message)
			if err != nil {
				return err
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			target, err := resolveSessionDeriveTarget(cmd, deps, client, args[0],
				&request.ExpectedEpoch, &request.ExpectedGeneration, &request.ExpectedMaxSequence)
			if err != nil {
				return err
			}
			record, err := client.ContinueSession(cmd.Context(), target, request)
			if err != nil {
				return sessionDeriveCommandFailure(cmd, err, request.IdempotencyKey)
			}
			return writeCommandOutput(cmd, sessionDeriveBundle(&record))
		},
	}
	cmd.Flags().StringVar(&flags.agent, "agent", "", "Agent that continues the session (required)")
	cmd.Flags().StringVar(&flags.provider, "provider", "", "Provider for the new session's runtime")
	cmd.Flags().StringVar(&flags.model, agentModelKey, "", "Model for the new session's runtime")
	cmd.Flags().StringVar(&flags.reasoningEffort, "reasoning-effort", "", "Reasoning effort for the new session")
	cmd.Flags().StringVar(&flags.speed, agentSpeedField, "", "Speed for the new session (normal|fast)")
	cmd.Flags().StringArrayVar(&flags.acpOptions, "acp-option", nil, "ACP config option as id=value (repeatable)")
	cmd.Flags().IntVar(&flags.route, sessionContinueRouteFlag, 0,
		"1-based declared route of the agent's fallback_chain (excludes every runtime flag)")
	cmd.Flags().StringVar(&flags.name, "name", "", "Name of the new session (defaults to the source title)")
	cmd.Flags().StringVar(&flags.message, "message", "", "First message for the new session")
	addMessageFileFlag(cmd)
	mustMarkFlagsMutuallyExclusive(cmd, "message", messageFileFlagName)
	addDeriveFenceFlags(cmd, &flags.epoch, &flags.generation, &flags.maxSequence)
	const replaceSourceHelp = "Stop and hide the source after the new session takes its place"
	cmd.Flags().BoolVar(&flags.replaceSource, "replace-source", false, replaceSourceHelp)
	cmd.Flags().StringVar(&flags.idempotencyKey, "idempotency-key", "", "Stable retry key (generated when omitted)")
	return cmd
}

func addDeriveFenceFlags(cmd *cobra.Command, epoch, generation, maxSequence *int64) {
	cmd.Flags().Int64Var(epoch, "expected-epoch", 0, "Transcript epoch the source must still have")
	cmd.Flags().Int64Var(generation, "expected-generation", 0, "Transcript generation the source must still have")
	cmd.Flags().Int64Var(maxSequence, "expected-max-sequence", 0, "Maximum event sequence the source must still have")
}

func buildSessionContinueRequest(cmd *cobra.Command, flags *sessionContinueFlags) (SessionContinueRequest, error) {
	agent := strings.TrimSpace(flags.agent)
	if agent == "" {
		return SessionContinueRequest{}, newCLIUsageError("cli: --agent is required")
	}
	runtimeChanged := false
	for _, name := range sessionContinueRuntimeFlags {
		if cmd.Flags().Changed(name) {
			runtimeChanged = true
		}
	}
	if cmd.Flags().Changed(sessionContinueRouteFlag) && runtimeChanged {
		return SessionContinueRequest{}, newCLIUsageError(errContinueRouteRuntime)
	}
	if cmd.Flags().Changed(sessionContinueRouteFlag) && flags.route <= 0 {
		return SessionContinueRequest{}, newCLIUsageError("cli: --route must be a positive 1-based index")
	}
	request := SessionContinueRequest{
		AgentName: agent, Route: flags.route, Name: strings.TrimSpace(flags.name), Message: flags.message,
		ReplaceSource: flags.replaceSource,
	}
	if runtimeChanged {
		runtime, err := sessionContinueRuntime(cmd, flags)
		if err != nil {
			return SessionContinueRequest{}, err
		}
		request.Runtime = runtime
	}
	if err := applyDeriveFenceFlags(cmd, flags.epoch, flags.generation, flags.maxSequence,
		&request.ExpectedEpoch, &request.ExpectedGeneration, &request.ExpectedMaxSequence); err != nil {
		return SessionContinueRequest{}, err
	}
	key, err := deriveIdempotencyKey(flags.idempotencyKey)
	if err != nil {
		return SessionContinueRequest{}, err
	}
	request.IdempotencyKey = key
	return request, nil
}

func sessionContinueRuntime(
	cmd *cobra.Command,
	flags *sessionContinueFlags,
) (*contract.PromptRuntimeSelectionPayload, error) {
	runtime := &contract.PromptRuntimeSelectionPayload{
		Provider:        strings.TrimSpace(flags.provider),
		Model:           strings.TrimSpace(flags.model),
		ReasoningEffort: contract.ReasoningEffort(strings.TrimSpace(flags.reasoningEffort)),
		Speed:           contract.Speed(strings.TrimSpace(flags.speed)),
	}
	for _, raw := range flags.acpOptions {
		id, value, ok := strings.Cut(raw, "=")
		if !ok || strings.TrimSpace(id) == "" || strings.TrimSpace(value) == "" {
			return nil, newCLIUsageError(
				fmt.Sprintf(commandLabel(cmd, "cli: --acp-option must be id=value, got %q"), raw),
			)
		}
		runtime.ACPOptions = append(runtime.ACPOptions, contract.AgentACPOptionSelection{
			ID: strings.TrimSpace(id), ValueID: strings.TrimSpace(value),
		})
	}
	return runtime, nil
}

func applyDeriveFenceFlags(
	cmd *cobra.Command,
	epoch, generation, maxSequence int64,
	epochOut, generationOut, maxSequenceOut **int64,
) error {
	changed := 0
	for _, name := range []string{"expected-epoch", "expected-generation", "expected-max-sequence"} {
		if cmd.Flags().Changed(name) {
			changed++
		}
	}
	switch changed {
	case 0:
		return nil
	case 3:
		if epoch < 0 || generation < 0 || maxSequence < 0 {
			return newCLIUsageError("cli: transcript fences cannot be negative")
		}
		*epochOut, *generationOut, *maxSequenceOut = &epoch, &generation, &maxSequence
		return nil
	default:
		return newCLIUsageError(errDeriveFencesTogether)
	}
}

func deriveIdempotencyKey(value string) (string, error) {
	if key := strings.TrimSpace(value); key != "" {
		return key, nil
	}
	return store.NewID("idem")
}

func (c *daemonClient) ContinueSession(
	ctx context.Context,
	target SessionDeriveTarget,
	request SessionContinueRequest,
) (SessionDeriveRecord, error) {
	return c.deriveSession(ctx, target, "/continue", request)
}

func (c *daemonClient) deriveSession(
	ctx context.Context,
	target SessionDeriveTarget,
	suffix string,
	request any,
) (SessionDeriveRecord, error) {
	var response SessionDeriveRecord
	path, err := c.sessionDerivePath(ctx, target, suffix)
	if err != nil {
		return SessionDeriveRecord{}, err
	}
	if err := c.doJSON(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return SessionDeriveRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) sessionDerivePath(
	ctx context.Context,
	target SessionDeriveTarget,
	suffix string,
) (string, error) {
	workspaceRef := strings.TrimSpace(target.WorkspaceRef)
	if workspaceRef == "" {
		return c.sessionScopedPath(ctx, target.SessionID, suffix)
	}
	sessionID, err := requirePathValue("session_id", target.SessionID)
	if err != nil {
		return "", err
	}
	return "/api/workspaces/" + url.PathEscape(workspaceRef) + "/sessions/" + url.PathEscape(sessionID) + suffix, nil
}

func sessionDeriveBundle(record *SessionDeriveRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human:     func() (string, error) { return renderSessionDeriveHuman(record), nil },
		toon: func() (string, error) {
			derived := record.Derived
			return renderToonObject("session_derived", []string{
				"child_session_id", cliKindKey, "source_session_id", cliSeedKey,
				"first_prompt", cliReplayedKey,
			}, []string{
				derived.ChildSessionID, derived.Kind, derived.SourceSessionID, derived.Seed,
				derived.FirstPrompt, strconv.FormatBool(derived.Replayed),
			}), nil
		},
	}
}

func renderSessionDeriveHuman(record *SessionDeriveRecord) string {
	derived := record.Derived
	childAgent := humanLabel("deleted")
	if record.Session != nil {
		childAgent = stringOrDash(record.Session.AgentName)
	}
	headline := fmt.Sprintf(humanLabel("Continued %s (%s) into %s (%s)"), derived.SourceSessionID,
		stringOrDash(derived.OriginAgentName), derived.ChildSessionID, childAgent)
	if derived.Kind == string(store.LineageKindFork) {
		headline = fmt.Sprintf(
			humanLabel("Forked %s into %s (%s)"),
			derived.SourceSessionID,
			derived.ChildSessionID,
			childAgent,
		)
	}
	lines := []keyValue{
		{Label: cliOriginValue, Value: deriveOriginValue(derived)},
		{Label: "Context", Value: deriveContextValue(derived)},
		{Label: "Seed", Value: deriveSeedValue(derived)},
		{Label: "First prompt", Value: stringOrDash(humanLabel(derived.FirstPrompt))},
	}
	if derived.Replayed {
		lines = append(lines, keyValue{Label: "Replayed", Value: humanLabel(yesFlagName)})
	}
	if derived.ChildDeleted {
		lines = append(lines, keyValue{Label: "Child deleted", Value: humanLabel(yesFlagName)})
	}
	var builder strings.Builder
	builder.WriteString(headline)
	for _, line := range lines {
		fmt.Fprintf(&builder, "\n  %-13s %s", humanLabel(line.Label), line.Value)
	}
	return builder.String()
}

func deriveOriginValue(derived contract.SessionDerivedPayload) string {
	parts := []string{humanLabel(derived.Kind), fmt.Sprintf(humanLabel("from %s"), derived.SourceSessionID)}
	if derived.OriginMessageID != "" {
		parts = append(
			parts,
			fmt.Sprintf(humanLabel("through %s (turn %s)"), derived.OriginMessageID, derived.ThroughTurnID),
		)
		return strings.Join(parts, " · ")
	}
	parts = append(parts, stringOrDash(derived.OriginAgentName))
	if derived.ThroughTurnID != "" {
		parts = append(parts, fmt.Sprintf(humanLabel("through turn %s"), derived.ThroughTurnID))
	}
	return strings.Join(parts, " · ")
}

func deriveContextValue(derived contract.SessionDerivedPayload) string {
	count, size := 0, 0
	if derived.ReplayMessageCount != nil {
		count = *derived.ReplayMessageCount
	}
	if derived.ReplayBytes != nil {
		size = *derived.ReplayBytes
	}
	if usePortuguese() {
		return portugueseDeriveContext(count, size, derived.OmittedCount)
	}
	omitted := "nothing omitted"
	if derived.OmittedCount > 0 {
		omitted = strconv.Itoa(derived.OmittedCount) + " earlier messages omitted"
	}
	return fmt.Sprintf("%d messages · %.1f KiB · %s", count, float64(size)/1024, omitted)
}

func portugueseDeriveContext(count, size, omitted int) string {
	messages := fmt.Sprintf(humanLabel("%s messages"), OutputHuman.count(count))
	if count == 1 {
		messages = humanLabel("1 message")
	}
	summary := humanLabel("nothing omitted")
	switch {
	case omitted == 1:
		summary = humanLabel("1 earlier message omitted")
	case omitted > 1:
		summary = fmt.Sprintf(humanLabel("%s earlier messages omitted"), OutputHuman.count(omitted))
	}
	kib := message.NewPrinter(language.BrazilianPortuguese).Sprintf("%.1f", float64(size)/1024)
	return fmt.Sprintf("%s · %s KiB · %s", messages, kib, summary)
}

func deriveSeedValue(derived contract.SessionDerivedPayload) string {
	value := stringOrDash(humanLabel(derived.Seed))
	if derived.NativeState != "" {
		value += " · " + humanLabel(derived.NativeState)
	}
	if derived.NativeForkError != "" {
		value += " · " + derived.NativeForkError
	}
	return value
}

func sessionDerivationLines(info *SessionRecord) []keyValue {
	if info == nil {
		return nil
	}
	return derivationLines(info.Lineage, info.Derivation)
}

// derivationLines renders the Origin and Derivation lines of a continued or forked session.
func derivationLines(
	lineage *contract.SessionLineagePayload,
	derivation *contract.SessionDerivationPayload,
) []keyValue {
	if derivation == nil {
		return nil
	}
	source := fmt.Sprintf(humanLabel("from %s"), derivation.SourceSessionID)
	origin := humanLabel(string(derivation.Kind)) + " · " + source
	if lineage != nil && lineage.OriginAgentName != "" {
		origin += " · " + lineage.OriginAgentName
	}
	detail := fmt.Sprintf(humanLabel("seed %s"), stringOrDash(humanLabel(derivation.Seed)))
	switch {
	case derivation.NativeState == cliStatusFailed && derivation.NativeForkError != "":
		detail += " · " + fmt.Sprintf(
			humanLabel("failed: %s (replayed the carried context)"),
			derivation.NativeForkError,
		)
	case derivation.NativeState != "":
		detail += " · " + humanLabel(derivation.NativeState)
	default:
		detail += " · " + fmt.Sprintf(humanLabel("first prompt %s"), stringOrDash(humanLabel(derivation.FirstPrompt)))
	}
	return []keyValue{{Label: cliOriginValue, Value: origin}, {Label: "Derivation", Value: detail}}
}
