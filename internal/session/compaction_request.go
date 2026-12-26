package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
)

// ErrCompactionUnsupported reports an agent without a native compaction command.
var ErrCompactionUnsupported = errors.New("session: agent does not advertise a compaction command")

// CompactionRequestResult identifies the accepted maintenance turn.
type CompactionRequestResult struct {
	SessionID string
	PromptID  string
	Command   string
	// Replayed reports that a retried admission identity resolved to an existing turn.
	Replayed bool
}

// CompactionRequestOpts carries the durable admission identity of one compaction.
type CompactionRequestOpts struct {
	MessageID      string
	IdempotencyKey string
	// Args is the verbatim operator suffix sent after the resolved command. It is
	// never shell-parsed; the daemon forwards it as text.
	Args string
}

const (
	compactionSourceTool = "tool"
	compactionSourceHTTP = "http"
)
const sessionCompactionRequestedEvent = "session.compaction.requested"

type compactionRequestedByKey struct{}
type operatorCompactionKey struct{}

// WithCompactionRequestedBy records the transport initiating a compaction request.
func WithCompactionRequestedBy(ctx context.Context, source string) context.Context {
	return context.WithValue(ctx, compactionRequestedByKey{}, source)
}

// WithOperatorCompaction marks the operator-authorized maintenance path.
// Unlike RequestedBy's audit label, this provenance is explicitly supplied
// by the authenticated API handler, never from client headers or tool input.
func WithOperatorCompaction(ctx context.Context) context.Context {
	return context.WithValue(ctx, operatorCompactionKey{}, true)
}

// RequestCompaction submits the advertised native command through exclusive prompt admission.
func (m *Manager) RequestCompaction(
	ctx context.Context,
	sessionID string,
) (CompactionRequestResult, <-chan acp.AgentEvent, error) {
	return m.RequestCompactionWithOpts(ctx, sessionID, CompactionRequestOpts{})
}

// RequestCompactionWithOpts admits the advertised native command with an optional
// durable identity, so a retried command invoke replays the same turn.
func (m *Manager) RequestCompactionWithOpts(
	ctx context.Context,
	sessionID string,
	opts CompactionRequestOpts,
) (CompactionRequestResult, <-chan acp.AgentEvent, error) {
	if ctx == nil {
		return CompactionRequestResult{}, nil, errors.New("session: prompt context is required")
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return CompactionRequestResult{}, nil, errors.New("session: session id is required")
	}
	ctx, releaseMove, err := m.guardMove(ctx, target, moveWrite)
	if err != nil {
		return CompactionRequestResult{}, nil, err
	}
	defer releaseMove()
	defer m.trackPromptAdmission(target)()
	if err := m.checkNewWorkAdmission(ctx); err != nil {
		return CompactionRequestResult{}, nil, err
	}
	session, err := m.lookupPromptSession(ctx, target)
	if err != nil {
		return CompactionRequestResult{}, nil, err
	}
	if session.Info().State != StateActive {
		return CompactionRequestResult{}, nil, fmt.Errorf(
			"%w: %s (%s)",
			ErrSessionNotActive,
			target,
			session.Info().State,
		)
	}
	// Busy is refused by the admission/submission path below, after a durable
	// replay check, so a retried compaction identity can recover its receipt
	// while the original turn is still running.
	command, ok := ResolveCompactionCommand(session.Info().AdvertisedCommands)
	if !ok {
		return CompactionRequestResult{}, nil, ErrCompactionUnsupported
	}
	req, err := m.parsePromptRequest(
		ctx,
		target,
		PromptOpts{
			Message:  agentCommandMessage(command, opts.Args),
			Delivery: PromptDeliveryMaintenance,
		},
	)
	if err != nil {
		return CompactionRequestResult{}, nil, err
	}
	req.resumeStopped = false
	req.rejectIfBusy = true
	req.messageID = strings.TrimSpace(opts.MessageID)
	req.idempotencyKey = strings.TrimSpace(opts.IdempotencyKey)
	if err := req.validatePromptAdmissionIdentity(); err != nil {
		return CompactionRequestResult{}, nil, err
	}
	if operator, ok := ctx.Value(operatorCompactionKey{}).(bool); ok && operator {
		req.humanIngress = true
	} else {
		m.attachDaemonLocalBudgetAdmission(ctx, &req)
	}
	if req.hasPromptAdmissionIdentity() {
		return m.submitAdmittedCompaction(ctx, target, command, req)
	}
	events, err := m.submitPromptRequest(ctx, req)
	if err != nil {
		return CompactionRequestResult{}, nil, err
	}
	return CompactionRequestResult{SessionID: target, PromptID: req.turnID, Command: command}, events, nil
}

func (m *Manager) submitAdmittedCompaction(
	ctx context.Context,
	target string,
	command string,
	req promptRequest,
) (CompactionRequestResult, <-chan acp.AgentEvent, error) {
	result, err := m.submitAdmittedPromptByTarget(ctx, sendPromptPreparation{
		request: req,
		mode:    BusyInputModeSteer,
	})
	if err != nil {
		return CompactionRequestResult{}, nil, err
	}
	turnID := strings.TrimSpace(result.NewTurnID)
	if turnID == "" {
		turnID = req.turnID
	}
	return CompactionRequestResult{
		SessionID: target,
		PromptID:  turnID,
		Command:   command,
		Replayed:  result.Replayed,
	}, result.Events, nil
}

func (m *Manager) recordCompactionRequest(ctx context.Context, session *Session, req promptRequest) error {
	source, ok := ctx.Value(compactionRequestedByKey{}).(string)
	if !ok {
		source = ""
	}
	switch source {
	case "cli", compactionSourceHTTP, compactionSourceTool, managedInputOwnerGoal, "web":
	default:
		source = compactionSourceHTTP
		if req.meta.Synthetic != nil && req.meta.Synthetic.Goal != nil {
			source = managedInputOwnerGoal
		}
		if actingSessionID(ctx) != "" {
			source = compactionSourceTool
		}
	}
	raw, err := json.Marshal(struct {
		SessionID   string `json:"session_id"`
		Command     string `json:"command"`
		RequestedBy string `json:"requested_by"`
	}{
		SessionID:   session.ID,
		Command:     strings.TrimPrefix(firstCommandToken(req.message), "/"),
		RequestedBy: source,
	})
	if err != nil {
		return err
	}
	event := m.normalizeEvent(
		session,
		req.turnID,
		acp.AgentEvent{Type: sessionCompactionRequestedEvent, Raw: raw, Timestamp: m.now()},
	)
	if err := m.recordEvent(ctx, session, event); err != nil {
		return err
	}
	m.notifyAgentEvent(ctx, session, event)
	return nil
}
