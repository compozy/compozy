package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
)

const (
	// MaxAgentCommandArgsBytes bounds the free-form arguments accepted by the
	// command endpoint. It intentionally mirrors the busy-input text limit.
	MaxAgentCommandArgsBytes = 64 << 10
	compactionCommandName    = "compact"
	compressionCommandName   = "compress"
)

var (
	// ErrInvalidCommand reports an unusable command name or oversized arguments.
	ErrInvalidCommand = errors.New("session: invalid command")
	// ErrCommandNotAgentScoped reports a builtin or skill addressed as an agent command.
	ErrCommandNotAgentScoped = errors.New("session: command is not agent-scoped")
	// ErrCommandUnavailable reports a reserved or currently unavailable command.
	ErrCommandUnavailable = errors.New("session: command is unavailable")
	// ErrCommandNotAdvertised reports an agent command the agent did not announce.
	ErrCommandNotAdvertised = errors.New("session: command is not advertised")
	// ErrCommandCatalogRevisionMismatch reports a stale command catalog revision.
	ErrCommandCatalogRevisionMismatch = errors.New("session: command catalog revision mismatch")
	// ErrCommandRewritten reports a pre-submit hook that changed a forced command.
	ErrCommandRewritten = errors.New("session: command was rewritten before submission")
	// ErrCommandAgentMismatch reports @agent syntax targeting a different agent.
	ErrCommandAgentMismatch = errors.New("session: command targets a different agent")
	// ErrCommandIngressForbidden reports a non-human caller on the command surface.
	ErrCommandIngressForbidden = errors.New("session: command requires human operator ingress")
)

// CommandUnavailableError carries the catalog's verbatim unavailability reason.
type CommandUnavailableError struct {
	Name   string
	Reason string
}

func (e *CommandUnavailableError) Error() string {
	name := strings.TrimSpace(e.Name)
	reason := strings.TrimSpace(e.Reason)
	if reason == "" {
		return fmt.Sprintf("%s: /%s", ErrCommandUnavailable.Error(), name)
	}
	return fmt.Sprintf("%s: /%s (%s)", ErrCommandUnavailable.Error(), name, reason)
}

func (e *CommandUnavailableError) Unwrap() error { return ErrCommandUnavailable }

// AgentCommandRequest is the operator's request to invoke one agent command.
type AgentCommandRequest struct {
	Name                    string
	Args                    string
	AllowUnadvertised       bool
	ExpectedCatalogRevision string
	MessageID               string
	IdempotencyKey          string
	Caller                  PromptCaller
}

// AgentCommandResult is the typed receipt for an accepted agent command.
type AgentCommandResult struct {
	SessionID       string
	TurnID          string
	Delivery        PromptDelivery
	ResolvedCommand string
	Advertised      bool
	Replayed        bool
	Events          <-chan acp.AgentEvent
}

// RequestAgentCommand admits one operator slash command as a forced agent command.
// It never steers, queues, or resumes a stopped session: a busy turn and a parked
// session are both refused with their own error.
func (m *Manager) RequestAgentCommand(
	ctx context.Context,
	id string,
	request AgentCommandRequest,
) (AgentCommandResult, error) {
	if m == nil {
		return AgentCommandResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return AgentCommandResult{}, errors.New("session: command context is required")
	}
	name, err := m.normalizeAgentCommandRequest(request)
	if err != nil {
		return AgentCommandResult{}, err
	}
	session, err := m.lookupPromptSession(ctx, strings.TrimSpace(id))
	if err != nil {
		return AgentCommandResult{}, err
	}
	info := session.Info()
	if info == nil || info.State != StateActive {
		return AgentCommandResult{}, fmt.Errorf(
			"%w: %s (%s)",
			ErrSessionNotActive,
			strings.TrimSpace(id),
			infoState(info),
		)
	}
	if session.IsPrompting() {
		return AgentCommandResult{}, ErrPromptInProgress
	}
	catalog, err := m.CommandCatalog(ctx, session.ID)
	if err != nil {
		return AgentCommandResult{}, err
	}
	return m.dispatchAgentCommand(ctx, session, catalog, name, request)
}

func (m *Manager) normalizeAgentCommandRequest(request AgentCommandRequest) (string, error) {
	if request.Caller.AppIngress ||
		!strings.EqualFold(strings.TrimSpace(request.Caller.Kind), "human") {
		return "", ErrCommandIngressForbidden
	}
	if err := request.Caller.Validate(); err != nil {
		return "", fmt.Errorf("%w: %v", ErrCommandIngressForbidden, err)
	}
	name := request.Name
	if err := commandpkg.ValidateName(name); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidCommand, err)
	}
	if len(request.Args) > MaxAgentCommandArgsBytes {
		return "", fmt.Errorf(
			"%w: arguments exceed %d bytes",
			ErrInvalidCommand,
			MaxAgentCommandArgsBytes,
		)
	}
	messageID := strings.TrimSpace(request.MessageID)
	idempotencyKey := strings.TrimSpace(request.IdempotencyKey)
	if (messageID == "") != (idempotencyKey == "") {
		return "", fmt.Errorf(
			"%w: message id and idempotency key must be provided together",
			ErrInvalidCommand,
		)
	}
	return name, nil
}

func (m *Manager) dispatchAgentCommand(
	ctx context.Context,
	session *Session,
	catalog commandpkg.Catalog,
	name string,
	request AgentCommandRequest,
) (AgentCommandResult, error) {
	if expected := strings.TrimSpace(request.ExpectedCatalogRevision); expected != "" &&
		expected != catalog.Revision {
		return AgentCommandResult{}, fmt.Errorf(
			"%w: expected %q, current %q",
			ErrCommandCatalogRevisionMismatch,
			expected,
			catalog.Revision,
		)
	}
	descriptor, visible := catalog.Lookup(name)
	advertised, err := resolveAgentCommandScope(catalog, descriptor, visible, name, session.Info())
	if err != nil {
		return AgentCommandResult{}, err
	}
	if !advertised && !request.AllowUnadvertised {
		return AgentCommandResult{}, fmt.Errorf(
			"%w: /%s",
			ErrCommandNotAdvertised,
			name,
		)
	}
	if advertised && isCompactionCommand(name) {
		return m.requestAdvertisedCompaction(WithOperatorCompaction(ctx), session.ID, request)
	}
	return m.submitForcedAgentCommand(ctx, session, name, request, advertised)
}

// resolveAgentCommandScope applies the catalog lane, availability, and
// advertisement rules in the spec's resolution order.
func resolveAgentCommandScope(
	catalog commandpkg.Catalog,
	descriptor commandpkg.Descriptor,
	visible bool,
	name string,
	info *Info,
) (bool, error) {
	if visible {
		switch descriptor.Lane {
		case commandpkg.LaneBuiltin, commandpkg.LaneSkill:
			return false, fmt.Errorf(
				"%w: /%s (%s)",
				ErrCommandNotAgentScoped,
				name,
				descriptor.Lane,
			)
		case commandpkg.LaneAgent:
			if !descriptor.Available {
				return false, &CommandUnavailableError{
					Name:   name,
					Reason: descriptor.UnavailableReason,
				}
			}
			return advertisedCommand(info, name), nil
		}
	}
	if builtin, ok := commandpkg.ReservedBuiltin(name); ok {
		if !builtin.Available {
			return false, &CommandUnavailableError{
				Name:   name,
				Reason: builtin.UnavailableReason,
			}
		}
		return false, fmt.Errorf("%w: /%s (builtin)", ErrCommandNotAgentScoped, name)
	}
	if catalog.IsWithheld(name) {
		// A withheld skill is still a skill: refusing it as merely "not
		// advertised" would invite an allow_unadvertised retry that can never work.
		return false, fmt.Errorf("%w: /%s (withheld)", ErrCommandNotAgentScoped, name)
	}
	// An unlisted name may be an unavailable skill the catalog withheld. It is
	// never an agent command, so the explicit opt-in cannot send it either.
	if catalog.IsWithheld(name) {
		return false, fmt.Errorf("%w: /%s (skill)", ErrCommandNotAgentScoped, name)
	}
	// An unlisted name is simply not advertised: the explicit opt-in may send
	// it as literal text, exactly like an unannounced agent command.
	return false, nil
}

func advertisedCommand(info *Info, name string) bool {
	if info == nil {
		return false
	}
	for _, command := range info.AdvertisedCommands {
		if strings.EqualFold(strings.TrimSpace(command.Name), name) {
			return true
		}
	}
	return false
}

func isCompactionCommand(name string) bool {
	return name == compactionCommandName || name == compressionCommandName
}

func (m *Manager) requestAdvertisedCompaction(
	ctx context.Context,
	sessionID string,
	request AgentCommandRequest,
) (AgentCommandResult, error) {
	compaction, events, err := m.RequestCompactionWithOpts(ctx, sessionID, CompactionRequestOpts{
		MessageID:      request.MessageID,
		IdempotencyKey: request.IdempotencyKey,
		Args:           request.Args,
	})
	if err != nil {
		return AgentCommandResult{}, err
	}
	return AgentCommandResult{
		SessionID:       compaction.SessionID,
		TurnID:          compaction.PromptID,
		Delivery:        PromptDeliveryMaintenance,
		ResolvedCommand: compaction.Command,
		Advertised:      true,
		Replayed:        compaction.Replayed,
		Events:          events,
	}, nil
}

func (m *Manager) submitForcedAgentCommand(
	ctx context.Context,
	session *Session,
	name string,
	request AgentCommandRequest,
	advertised bool,
) (AgentCommandResult, error) {
	opts := SendPromptOpts{
		Message:        agentCommandMessage(name, request.Args),
		MessageID:      request.MessageID,
		IdempotencyKey: request.IdempotencyKey,
		Mode:           BusyInputModeSteer,
		Caller:         request.Caller,
		AllowCommands:  true,
	}
	preparation, _, err := m.prepareSendPrompt(ctx, session.ID, opts)
	if err != nil {
		return AgentCommandResult{}, err
	}
	// The command path owns delivery: it never reinterprets authored args as
	// mentions or skill invocations and never downgrades on a hook rewrite.
	preparation.request.delivery = PromptDeliveryAgentCommand
	preparation.request.skillInvocations = nil
	preparation.request.mentions = nil
	preparation.request.rejectIfBusy = true

	var result SendPromptResult
	if preparation.request.hasPromptAdmissionIdentity() {
		result, err = m.submitAdmittedPromptByTarget(ctx, preparation)
	} else {
		result, err = m.submitPreparedPrompt(ctx, session, preparation)
	}
	if err != nil {
		return AgentCommandResult{}, err
	}
	turnID := strings.TrimSpace(result.NewTurnID)
	if turnID == "" {
		turnID = preparation.request.turnID
	}
	return AgentCommandResult{
		SessionID:       session.ID,
		TurnID:          turnID,
		Delivery:        PromptDeliveryAgentCommand,
		ResolvedCommand: name,
		Advertised:      advertised,
		Replayed:        result.Replayed,
		Events:          result.Events,
	}, nil
}

func agentCommandMessage(name string, args string) string {
	message := "/" + name
	if args == "" {
		return message
	}
	return message + " " + args
}

func infoState(info *Info) State {
	if info == nil {
		return ""
	}
	return info.State
}
