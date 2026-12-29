package acp

import (
	"context"
	"errors"

	"strings"
	"sync"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/compozy/compozy/internal/store"
)

func (d *Driver) runPrompt(ctx context.Context, proc *AgentProcess, active *activePromptState, req PromptRequest) {
	sectionsDelivered := false
	defer func() {
		if !sectionsDelivered && !req.BypassesContext() {
			proc.forgetPromptSections(req.Sections)
		}
		if active != nil && active.cancel != nil {
			active.cancel()
		}
		proc.endPrompt(active)
	}()

	stopReporter := startPromptActivityReporter(ctx, req)
	defer stopReporter()

	promptRequest, manifest, err := buildWirePromptRequest(proc, req)
	if err != nil {
		emitPromptBuildError(proc, req, err)
		return
	}
	proc.setThreadUnused(false)
	rpcCtx, span := startRPCSpan(ctx, proc.providerName, acpsdk.AgentMethodSessionPrompt)
	promptRequest.Meta = withTraceParent(rpcCtx, promptRequest.Meta)
	// The SDK turns context cancellation into request-scoped $/cancel_request.
	response, err := acpsdk.SendRequest[wirePromptResponse](
		proc.conn,
		rpcCtx,
		acpsdk.AgentMethodSessionPrompt,
		promptRequest,
	)
	endPromptRPCSpan(ctx, span, active, req.Model, response.StopReason, err)
	// Drain admitted steering before closing its owning turn's event stream.
	active.steerMu.Lock()
	active.finishing.Store(true)
	active.steerMu.Unlock()
	active.steerWG.Wait()

	if err != nil {
		if proc.stopWasRequested() && shouldSuppressPromptErrorOnStop(err) {
			return
		}
		proc.emitPromptEvent(proc.promptErrorEvent(req, err, timeNowUTC()))
		return
	}
	if !req.BypassesContext() && ctx.Err() == nil && response.StopReason != acpsdk.StopReasonCancelled {
		if _, included := promptRequest.Meta["system"]; included {
			proc.markSystemPromptSent()
		}
		proc.markPromptSectionsDelivered(req)
		sectionsDelivered = true
	}

	// Late notifications can still carry a terminal compaction that invalidates the
	// accumulated occupancy, so the final usage snapshot is taken only after they drain.
	d.waitForPromptQuiescence(active)
	usage := proc.mergePromptUsage(proc.validatedUsage(tokenUsageFromPromptResponse(req.TurnID, response.Usage)))
	doneEvent := AgentEvent{
		Type:       EventTypeDone,
		SessionID:  proc.SessionID,
		TurnID:     req.TurnID,
		Timestamp:  timeNowUTC(),
		StopReason: string(response.StopReason), PromptStopReason: PromptStopReason(response.StopReason),
	}
	if !usage.IsZero() {
		doneEvent.Usage = &usage
	} else {
		doneEvent = doneEvent.WithDailyBudgetUsageEvidence(false, true)
	}
	proc.emitPromptEvent(AgentEvent{Type: EventTypePromptDelivery, SessionID: proc.SessionID,
		TurnID: req.TurnID, Timestamp: timeNowUTC()}.WithDelivery(&manifest))

	proc.emitPromptEvent(doneEvent)
}

// Prompt and steer only need scalar capabilities. Keep the model catalog on the process.
func (p *AgentProcess) promptCaps() Caps {
	p.capsMu.RLock()
	defer p.capsMu.RUnlock()
	return Caps{
		SteerCapability:       p.caps.SteerCapability,
		PromptImage:           p.caps.PromptImage,
		PromptAudio:           p.caps.PromptAudio,
		PromptEmbeddedContext: p.caps.PromptEmbeddedContext,
	}
}

func buildWirePromptRequest(proc *AgentProcess, req PromptRequest) (acpsdk.PromptRequest, DeliveryManifest, error) {
	attachmentBlocks, err := attachmentContentBlocks(req.Attachments, proc.promptCaps())
	if err != nil {
		return acpsdk.PromptRequest{}, DeliveryManifest{}, err
	}
	message := req.Message
	var spans []DeliveredSpan
	if !req.BypassesContext() {
		message, spans = proc.compactPromptSections(message, req.Sections)
	}
	promptText, includedSystemPrompt, promptDelivery, startup := proc.nextPromptText(message, req)
	mentionBlocks := mentionContentBlocks(req)
	prompt := make([]acpsdk.ContentBlock, 0, 1+len(mentionBlocks)+len(attachmentBlocks))
	if promptText != "" {
		block, err := textBlockWithPromptCacheControl(promptText, proc.promptCacheControl)
		if err != nil {
			return acpsdk.PromptRequest{}, DeliveryManifest{}, err
		}
		prompt = append(prompt, block)
	}
	// Business Rule 12: prompt text, session references, resource links, attachments.
	prompt = append(prompt, mentionBlocks...)
	prompt = append(prompt, attachmentBlocks...)
	promptRequest := acpsdk.PromptRequest{
		SessionId: acpsdk.SessionId(proc.SessionID),
		Prompt:    prompt,
	}
	meta := req.Meta.Normalize()
	if includedSystemPrompt {
		if promptDelivery == "" {
			promptDelivery = SystemPromptDeliveryFirstTurnPrefix
		}
		meta.System = &PromptSystemMeta{
			PromptDelivery: string(promptDelivery),
		}
	}
	if meta != (PromptMeta{}) {
		if err := meta.validateNormalized(); err != nil {
			return acpsdk.PromptRequest{}, DeliveryManifest{}, err
		}
		promptRequest.Meta, err = meta.sdkMeta()
		if err != nil {
			return acpsdk.PromptRequest{}, DeliveryManifest{}, err
		}
	}
	manifest := promptDeliveryManifest(req, spans, attachmentBlocks, startup, promptDelivery)
	return promptRequest, manifest, nil
}

func emitPromptBuildError(proc *AgentProcess, req PromptRequest, err error) {
	proc.emitPromptEvent(AgentEvent{
		Type:      EventTypeError,
		SessionID: proc.SessionID,
		TurnID:    req.TurnID,
		Timestamp: timeNowUTC(),
		Error:     err.Error(),
	})
}

func shouldSuppressPromptErrorOnStop(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if reqErr, ok := errors.AsType[*acpsdk.RequestError](err); ok {
		text := strings.ToLower(strings.TrimSpace(requestErrorDiagnosticText(reqErr)))
		if strings.Contains(text, "context canceled") ||
			strings.Contains(text, "context deadline exceeded") ||
			strings.Contains(text, "peer disconnected before response") {
			return true
		}
	}
	failure, ok := FailureFromError(err, store.FailurePrompt)
	return ok && failure != nil && failure.Kind == store.FailureCanceled
}

func startPromptActivityReporter(ctx context.Context, req PromptRequest) func() {
	if req.ActivityReporter == nil {
		return func() {}
	}
	interval := req.ActivityHeartbeatInterval
	if interval <= 0 {
		interval = 30 * time.Second
	}

	done := make(chan struct{})
	stopped := make(chan struct{})
	report := func(ts time.Time) {
		req.ActivityReporter(PromptActivityReport{
			Timestamp: ts,
			Kind:      clientAgentWaitingKey,
			Detail:    "waiting for session/prompt response",
		})
	}
	report(timeNowUTC())

	go func() {
		defer close(stopped)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case ts := <-ticker.C:
				report(ts.UTC())
			}
		}
	}()

	stop := sync.OnceFunc(func() { close(done) })
	return func() {
		stop()
		<-stopped
	}
}
