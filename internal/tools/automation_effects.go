package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/redact"
)

// AutomationEffects reserves a write for the pending source change of the active turn.
type AutomationEffects interface {
	BeginAutomationEffect(ctx context.Context, session, turn, digest, tool, target string) (
		confirm func(context.Context, []byte) error, cached []byte, err error,
	)
}

func (r *CallRequest) BindAutomationEffects(repo AutomationEffects) { r.automationEffects = repo }

var automationTargetID = regexp.MustCompile(`^[a-zA-Z0-9_@./:#-]{1,160}$`)

func (r *CallRequest) beginAutomationEffect(ctx context.Context, descriptor Descriptor) (
	func(context.Context, []byte) error, *ToolResult, error,
) {
	account, target, _ := operations.Facts(r.Input)
	tool := string(r.ToolID)
	server := operationServer(descriptor, r.ForwardComputer)
	digest, err := operations.EffectDigest("", tool, server, account, r.Input)
	if err != nil {
		return nil, nil, err
	}
	if !automationTargetID.MatchString(target) {
		target = fmt.Sprintf("target-%x", sha256.Sum256([]byte(target+server)))
	}
	confirm, data, err := r.automationEffects.BeginAutomationEffect(ctx, r.SessionID, r.TurnID, digest, tool, target)
	if errors.Is(err, operations.ErrUncertain) {
		return nil, nil, (&operationCall{}).uncertain(ctx, operations.Operation{ID: digest, ToolID: tool})
	}
	if err != nil || data == nil {
		return confirm, nil, err
	}
	cached, err := operationResult(operations.Operation{Receipt: data})
	return nil, cached, err
}

func confirmAutomationEffect(
	ctx context.Context,
	id ToolID,
	confirm func(context.Context, []byte) error,
	result ToolResult,
) error {
	if bytes.Equal(result.Metadata["is_error"], []byte("true")) {
		return nil
	}
	if isDesktopAppTool(id) {
		// The automation can reuse the confirmation, but a window snapshot belongs only to the live call.
		result = ToolResult{Structured: json.RawMessage(`{"effect":"confirmed"}`)}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return confirm(finish, redact.ProcessEngine().RedactJSONEverywhere(raw))
}
