package acp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	providerNativeToolIDRead  = "Read"
	providerNativeToolIDWrite = "Write"
	providerNativeToolIDBash  = "Bash"
)

// ToolExecutionRequest captures one provider-native tool call before any real
// side effect happens.
type ToolExecutionRequest struct {
	ToolID   string
	ReadOnly bool
	Input    json.RawMessage
	// Execute marks a permission request for a shell command, whose title
	// differs per provider and may never read Bash.
	Execute bool
}

// ToolExecutionGateway authoritatively intercepts provider-native tool calls
// at the execution boundary.
type ToolExecutionGateway interface {
	Intercept(context.Context, ToolExecutionRequest) (ToolExecutionRequest, error)
}

type providerNativeToolPrecheck struct {
	turnID        string
	toolCallID    acpsdk.ToolCallId
	toolID        string
	inputDigest   [sha256.Size]byte
	recordedAtUTC time.Time
}

type providerNativeToolUpdatePayload struct {
	Name      string          `json:"name,omitempty"`
	Title     string          `json:"title,omitempty"`
	Kind      acpsdk.ToolKind `json:"kind,omitempty"`
	ToolInput json.RawMessage `json:"rawInput,omitempty"`
	Meta      acpsdk.Meta     `json:"_meta,omitempty"`
}

func canonicalProviderNativeToolID(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "read", "read file":
		return providerNativeToolIDRead
	case "write", "write file":
		return providerNativeToolIDWrite
	case "bash", "create terminal":
		return providerNativeToolIDBash
	default:
		return strings.TrimSpace(name)
	}
}

func cloneToolExecutionRequest(req ToolExecutionRequest) ToolExecutionRequest {
	return ToolExecutionRequest{
		ToolID:   strings.TrimSpace(req.ToolID),
		ReadOnly: req.ReadOnly,
		Input:    CloneRawMessage(req.Input),
		Execute:  req.Execute,
	}
}

// Permission comparisons must distinguish integers above the exact range of float64.
func decodePermissionJSON(raw json.RawMessage, dst any) bool {
	if len(raw) == 0 {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(dst) == nil && len(bytes.TrimSpace(raw[decoder.InputOffset():])) == 0
}

// Keep only the digest in the precheck queue. Reorder object keys without
// converting provider numbers to float64.
func providerNativeToolInputDigest(raw json.RawMessage) [sha256.Size]byte {
	if len(raw) == 0 {
		return [sha256.Size]byte{}
	}
	if canonical, err := jsontext.AppendFormat(nil, raw, jsontext.ReorderRawObjects(true)); err == nil {
		return sha256.Sum256(canonical)
	}
	return sha256.Sum256(raw)
}

func decodeProviderNativeToolUpdate(raw json.RawMessage, fallbackTitle string) (string, json.RawMessage, bool) {
	if len(raw) == 0 {
		return "", nil, false
	}

	var payload providerNativeToolUpdatePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", nil, false
	}

	toolID := payload.toolID(fallbackTitle)
	if toolID == "" {
		return "", nil, false
	}

	return toolID, payload.ToolInput, true
}

func decodeProviderNativePermissionRequest(
	request acpsdk.RequestPermissionRequest,
) (ToolExecutionRequest, bool, error) {
	kind, _ := request.ToolCall.Kind.Value()
	name, _ := request.ToolCall.Name.Value()
	meta, _ := request.ToolCall.Meta.Value()
	payload := providerNativeToolUpdatePayload{Kind: kind, Name: name, Meta: meta}
	toolID := payload.toolID(toolCallTitle(request.ToolCall))
	if toolID == "" {
		return ToolExecutionRequest{}, false, nil
	}

	input, supplied := request.ToolCall.RawInput.Value()
	if supplied && !json.Valid(input) {
		return ToolExecutionRequest{}, false, errors.New("acp: the permission input must contain valid JSON")
	}
	return ToolExecutionRequest{
		ToolID:   toolID,
		ReadOnly: kind == acpsdk.ToolKindRead,
		Input:    CloneRawMessage(input),
		Execute:  kind == acpsdk.ToolKindExecute,
	}, true, nil
}

// Permission hooks and tool events must use the same identity, even if the display title differs.
func (payload providerNativeToolUpdatePayload) toolID(fallbackTitle string) string {
	switch payload.Kind {
	case acpsdk.ToolKindRead:
		return providerNativeToolIDRead
	case acpsdk.ToolKindEdit:
		return providerNativeToolIDWrite
	}
	if name := strings.TrimSpace(payload.Name); name != "" {
		return canonicalProviderNativeToolID(name)
	}
	for _, value := range payload.Meta {
		var nested map[string]any
		if json.Unmarshal(value, &nested) != nil {
			continue
		}
		if toolName := stringMapValue(nested, "toolName"); toolName != "" {
			return canonicalProviderNativeToolID(toolName)
		}
	}
	title := firstTrimmedNonEmpty(payload.Title, fallbackTitle)
	if title == "" && payload.Kind == acpsdk.ToolKindExecute {
		return providerNativeToolIDBash
	}
	return canonicalProviderNativeToolID(title)
}

func stringMapValue(payload map[string]any, key string) string {
	if payload == nil {
		return ""
	}
	value, ok := payload[key]
	if !ok {
		return ""
	}
	typed, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(typed)
}

func providerNativeToolPatchUnsupported(
	original ToolExecutionRequest,
	patched ToolExecutionRequest,
) bool {
	if canonicalProviderNativeToolID(original.ToolID) != canonicalProviderNativeToolID(patched.ToolID) {
		return true
	}
	return !bytes.Equal(original.Input, patched.Input) &&
		providerNativeToolInputDigest(original.Input) != providerNativeToolInputDigest(patched.Input)
}

func (p *AgentProcess) interceptProviderNativeTool(
	ctx context.Context,
	request ToolExecutionRequest,
) (ToolExecutionRequest, error) {
	if p != nil && p.executionPolicy == ExecutionPolicyTriage &&
		(p.permissions.mode == compozyconfig.PermissionModeDenyAll || !request.ReadOnly || request.Execute) {
		p.emitTriageDenial("")
		return ToolExecutionRequest{}, ErrPermissionDenied
	}
	normalized := cloneToolExecutionRequest(request)
	normalized.ToolID = canonicalProviderNativeToolID(normalized.ToolID)
	if normalized.ToolID == "" {
		return normalized, nil
	}

	if p == nil || p.toolGateway == nil {
		return normalized, nil
	}

	patched, err := p.toolGateway.Intercept(ctx, normalized)
	if err != nil {
		return ToolExecutionRequest{}, err
	}
	p.recordProviderNativeToolPrecheck("", normalized)
	return cloneToolExecutionRequest(patched), nil
}

func (p *AgentProcess) interceptProviderNativePermissionRequest(
	ctx context.Context,
	request acpsdk.RequestPermissionRequest,
) (bool, error) {
	original, ok, err := decodeProviderNativePermissionRequest(request)
	if err != nil {
		return true, err
	}
	if !ok && p != nil && p.permissions.requireToolGateway {
		return true, fmt.Errorf("%w: a required tool hook needs a valid provider tool call", ErrPermissionDenied)
	}
	if !ok {
		return false, nil
	}

	normalized := cloneToolExecutionRequest(original)
	normalized.ToolID = canonicalProviderNativeToolID(normalized.ToolID)
	if normalized.ToolID == "" || p == nil || p.toolGateway == nil {
		return normalized.ToolID != "", nil
	}

	patched, err := p.toolGateway.Intercept(ctx, normalized)
	if err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			p.recordProviderNativeToolPrecheck(request.ToolCall.ToolCallId, normalized)
		}
		return true, err
	}
	if providerNativeToolPatchUnsupported(normalized, patched) {
		p.recordProviderNativeToolPrecheck(request.ToolCall.ToolCallId, normalized)
		return true, fmt.Errorf(
			"%w: provider-native permission callbacks do not support tool input patches",
			ErrPermissionDenied,
		)
	}

	p.recordProviderNativeToolPrecheck(request.ToolCall.ToolCallId, normalized)
	return true, nil
}

func (p *AgentProcess) recordProviderNativeToolPrecheck(callID acpsdk.ToolCallId, request ToolExecutionRequest) {
	if p == nil {
		return
	}

	precheck := providerNativeToolPrecheck{
		turnID:        strings.TrimSpace(p.activeTurnID()),
		toolCallID:    callID,
		toolID:        canonicalProviderNativeToolID(request.ToolID),
		recordedAtUTC: timeNowUTC(),
	}
	if precheck.turnID == "" || precheck.toolID == "" {
		return
	}
	precheck.inputDigest = providerNativeToolInputDigest(request.Input)

	p.toolPrecheckMu.Lock()
	defer p.toolPrecheckMu.Unlock()

	p.pruneProviderNativeToolPrechecksLocked(precheck.recordedAtUTC)
	p.toolPrechecks = append(p.toolPrechecks, precheck)
}

func (p *AgentProcess) markToolEventPrechecked(event AgentEvent) AgentEvent {
	if p == nil || event.Type != EventTypeToolCall {
		return event
	}

	// Most status patches arrive without a pending permission check.
	p.toolPrecheckMu.Lock()
	pending := len(p.toolPrechecks) != 0
	p.toolPrecheckMu.Unlock()
	if !pending {
		return event
	}
	toolID, input, ok := decodeProviderNativeToolUpdate(event.Raw, event.Title)
	if !ok {
		return event
	}

	if !p.consumeProviderNativeToolPrecheck(&event, toolID, input) {
		return event
	}

	event = event.WithToolPrechecked()
	return event
}

func (p *AgentProcess) consumeProviderNativeToolPrecheck(event *AgentEvent, toolID string, input json.RawMessage) bool {
	if p == nil {
		return false
	}

	normalizedTurnID := strings.TrimSpace(event.TurnID)
	normalizedToolID := canonicalProviderNativeToolID(toolID)
	if normalizedTurnID == "" || normalizedToolID == "" {
		return false
	}

	inputDigest := providerNativeToolInputDigest(input)
	now := timeNowUTC()

	p.toolPrecheckMu.Lock()
	defer p.toolPrecheckMu.Unlock()

	p.pruneProviderNativeToolPrechecksLocked(now)
	var emptyDigest [sha256.Size]byte
	for i, candidate := range p.toolPrechecks {
		if candidate.turnID != normalizedTurnID || candidate.toolID != normalizedToolID {
			continue
		}
		// Direct filesystem and terminal requests have no ACP tool call ID.
		if candidate.toolCallID != "" && candidate.toolCallID != acpsdk.ToolCallId(event.ToolCallID) {
			continue
		}
		if inputDigest != emptyDigest && candidate.inputDigest != emptyDigest && candidate.inputDigest != inputDigest {
			continue
		}
		p.toolPrechecks = slices.Delete(p.toolPrechecks, i, i+1)
		return true
	}
	return false
}

func (p *AgentProcess) pruneProviderNativeToolPrechecksLocked(now time.Time) {
	if p == nil || len(p.toolPrechecks) == 0 {
		return
	}

	cutoff := now.Add(-time.Minute)
	kept := p.toolPrechecks[:0]
	for _, candidate := range p.toolPrechecks {
		if !candidate.recordedAtUTC.Before(cutoff) {
			kept = append(kept, candidate)
		}
	}
	clear(p.toolPrechecks[len(kept):])
	p.toolPrechecks = kept
}
