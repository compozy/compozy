package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
)

const actionDecidedByPerson = "person"

type boundReviewer interface {
	actiongate.Reviewer
	Ready(context.Context, *session.Info) bool
	Prepare(context.Context, actiongate.ReviewRequest) (actiongate.ReviewRequest, error)
}

type daemonActionGate struct {
	actCalls      actCallStore
	observer      *actionContent
	providerHolds atomic.Pointer[providerHolds]
	content       func(context.Context, *session.Info, actiongate.Call, actiongate.Classification) (bool, bool, error)
	collect       func(context.Context, *session.Info, *actiongate.Call)
	reviewer      boundReviewer
	status        func(context.Context, string) (*session.Info, error)
	ask           func(context.Context, string, string) (bool, error)
	record        func(context.Context, agentinstance.ActionDecision) error
}

func newDaemonActionGate(state *bootState) *daemonActionGate {
	observer := &actionContent{state: state}
	var actCalls actCallStore
	if repo, ok := state.registry.(actCallStore); ok {
		actCalls = repo
	}
	return &daemonActionGate{
		actCalls: actCalls,
		observer: observer,
		content:  observer.facts,
		reviewer: newActionReviewer(state),
		collect: func(ctx context.Context, info *session.Info, c *actiongate.Call) {
			collectActionFacts(ctx, state, info, c)
		},
		status: func(ctx context.Context, id string) (*session.Info, error) {
			if state.sessions == nil {
				return nil, session.ErrSessionNotActive
			}
			return state.sessions.Status(ctx, id)
		},
		ask: func(ctx context.Context, id, subject string) (bool, error) {
			return alwaysAsk(ctx, state, id, subject)
		},
		record: func(ctx context.Context, d agentinstance.ActionDecision) error {
			return recordActionDecision(ctx, state, d)
		},
	}
}

type boundAction struct {
	executeRule       bool
	remoteArguments   []byte
	provider          *providerRequest
	sessionID, turnID string
	requesterID       string
	sensitive         []string
	facts             actiongate.Facts
	call              actiongate.Call
}

type actionResult struct {
	class    actiongate.Class
	record   agentinstance.ActionDecision
	onceOnly bool
}

func (g *daemonActionGate) decide(ctx context.Context, a boundAction) (actionResult, error) {
	info, err := g.status(ctx, a.sessionID)
	if err != nil {
		return actionResult{}, err
	}
	if info == nil || info.ID != a.sessionID {
		return actionResult{}, session.ErrSessionNotActive
	}
	info, err = actionSession(ctx, g.status, info)
	if err != nil {
		return actionResult{}, err
	}
	class := g.classify(ctx, info, &a)
	digest, err := tools.ApprovalInputDigest(a.call.Input, "")
	if err != nil {
		return actionResult{}, err
	}
	subject := class.Subject
	if a.facts.Origin == actiongate.OriginProviderRequest && !a.call.RemoteTool && subject == a.call.Tool {
		subject = ""
	}
	if a.provider != nil {
		out, handled, err := g.providerDecision(ctx, info, &a, subject, digest)
		if err != nil || handled {
			return out, err
		}
	}
	if err := g.applyPolicy(ctx, info, &a, class, subject); err != nil {
		return actionResult{}, err
	}
	return g.reviewAndRecord(ctx, info, a, class, subject, digest)
}

func (g *daemonActionGate) classify(ctx context.Context, info *session.Info, a *boundAction) actiongate.Classification {
	a.call.Agent = info.AgentName
	if len(a.call.Input) == 0 {
		a.call.Input = []byte("{}")
	}
	if g.collect != nil {
		g.collect(ctx, info, &a.call)
	}
	call := a.call
	if a.remoteArguments != nil {
		call.Input = a.remoteArguments
	}
	class := actiongate.Classify(call)
	if a.facts.Origin == actiongate.OriginProviderRequest && a.call.Kind == "edit" && !a.call.ContainedEdit &&
		a.facts.Level == config.PermissionModeAuto && (a.provider == nil || len(a.provider.input.Locations) != 0) {
		// The policy withholds contained edit permission for sensitive home paths.
		// Without a location, keep the ordinary change classification for review.
		class.Class = actiongate.ClassPersonOnly
	}
	// A broad execute rule can permit a merge for review. It is not an
	// approval of a specific outward or person-only action.
	if a.executeRule && a.facts.Remembered == actiongate.DecisionNone &&
		(info.InstanceID == "" || !actionMergeRule(info.PermissionRules) ||
			class.Class != actiongate.ClassPersonOnly && class.Class != actiongate.ClassOutward) {
		a.facts.Remembered = actiongate.DecisionAllow
	}
	a.facts.Class = class.Class
	a.facts.Denied = a.facts.Denied || class.Denied
	a.facts.External = class.External
	return class
}

func (g *daemonActionGate) providerDecision(
	ctx context.Context,
	info *session.Info,
	a *boundAction,
	subject, digest string,
) (actionResult, bool, error) {
	p := a.provider
	granted, err := g.prepareProviderHold(ctx, info, p, a.facts.Denied, subject)
	if err != nil {
		return actionResult{}, false, err
	}
	if granted || p.waiting {
		record := agentinstance.ActionDecision{
			SessionID:   info.ID,
			InstanceID:  info.InstanceID,
			ToolID:      a.call.Tool,
			InputDigest: digest,
			Verdict:     string(actiongate.Ask),
			Reason:      "approval_waiting",
			DecidedBy:   "policy",
			Subject:     subject,
			Summary:     cmp.Or(subject, a.call.Tool),
		}
		if granted {
			record.Verdict, record.Reason = string(actiongate.Run), "person_approved"
			record.DecidedBy = actionDecidedByPerson
		}
		return actionResult{onceOnly: true, record: record}, true, g.record(ctx, record)
	}
	if p.input.Rejected != nil && p.input.Rejected() {
		a.facts.Remembered = actiongate.DecisionReject
	}
	return actionResult{}, false, nil
}

func (g *daemonActionGate) applyPolicy(
	ctx context.Context,
	info *session.Info,
	a *boundAction,
	class actiongate.Classification,
	subject string,
) error {
	if a.facts.Denied || a.facts.Remembered == actiongate.DecisionReject ||
		a.facts.Level == config.PermissionModeApproveAll || a.facts.Level == config.PermissionModeDenyAll {
		return nil
	}
	if info.InstanceID != "" {
		keys := append([]string{subject}, class.Subjects...)
		if a.facts.Origin == actiongate.OriginHostedTool && subject != a.call.Tool {
			keys = append(keys, a.call.Tool)
		}
		for _, key := range keys {
			if key == "" || !actiongate.ValidSubject(key) {
				continue
			}
			match, err := g.ask(ctx, info.InstanceID, key)
			if err != nil {
				return err
			}
			if match {
				a.facts.AlwaysAsk = true
				break
			}
		}
	}
	return g.applySessionMarks(ctx, info, a, class)
}

func (g *daemonActionGate) applySessionMarks(
	ctx context.Context, info *session.Info, a *boundAction, class actiongate.Classification,
) error {
	if g.content == nil || a.facts.AlwaysAsk {
		return nil
	}
	if err := g.applyContent(ctx, info, a, class); err != nil {
		return err
	}
	if a.requesterID == "" || a.requesterID == info.ID {
		return nil
	}
	requester, err := g.status(ctx, a.requesterID)
	if err != nil {
		return err
	}
	if requester == nil || requester.ID != a.requesterID || requester.ProfileID != info.ProfileID {
		return tools.ErrApprovalUnauthorized
	}
	return g.applyContent(ctx, requester, a, class)
}

// A delegated decision must respect both sessions' marks. A known URL in one cannot clear the other's mark.
func (g *daemonActionGate) applyContent(
	ctx context.Context, info *session.Info, a *boundAction, class actiongate.Classification,
) error {
	suspicious, knownURL, err := g.content(ctx, info, a.call, class)
	if err != nil || !suspicious {
		return err
	}
	a.facts.Suspicious = true
	if !knownURL && (a.call.Kind == "fetch" || a.call.Tool == "compozy__browser_open" ||
		a.call.Tool == "compozy__browser_navigate") {
		a.facts.BuiltURL = true
	}
	return nil
}

func (g *daemonActionGate) reviewAndRecord(
	ctx context.Context,
	info *session.Info,
	a boundAction,
	class actiongate.Classification,
	subject, digest string,
) (actionResult, error) {
	var err error
	a.facts.ReviewerReady = g.reviewer != nil
	verdict, reason := actiongate.Decide(a.facts)
	reviewCtx := ctx
	var prepared actiongate.ReviewRequest
	if verdict == actiongate.Review ||
		(reason == "suspicious_external" && a.facts.Level == config.PermissionModeAuto && g.reviewer != nil) {
		var cancel context.CancelFunc
		reviewCtx, cancel = context.WithTimeout(ctx, actiongate.ReviewTimeout)
		defer cancel()
		prepared, err = g.prepare(reviewCtx, info, a, class, digest)
		if errors.Is(err, session.ErrActiveTurnMismatch) {
			return actionResult{}, err
		}
		a.facts.ReviewerReady = err == nil && g.reviewer.Ready(reviewCtx, info)
		if err == nil && a.facts.Suspicious {
			a.applyOwnerWords(class.Target, prepared)
		}
		verdict, reason = actiongate.Decide(a.facts)
	}
	out := a.decisionRecord(info, class, subject, digest, verdict, reason)
	if verdict == actiongate.Review {
		if err := g.review(reviewCtx, prepared, &out.record); err != nil {
			return actionResult{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return actionResult{}, err
	}
	if reason == "full_access" {
		// Audit both sessions. Missing content evidence cannot restrict Full access.
		if err := g.applySessionMarks(ctx, info, &a, class); err != nil {
			slog.WarnContext(ctx, "Cannot audit the session marks for Full access.", daemonPayloadSessionIDKey, info.ID)
		}
		if a.facts.Suspicious {
			out.record.Reason = "full_access_suspicious"
		}
	}
	if err := g.record(ctx, out.record); err != nil {
		return actionResult{}, fmt.Errorf("record action decision: %w", err)
	}
	return out, ctx.Err()
}

func (a *boundAction) decisionRecord(
	info *session.Info,
	class actiongate.Classification,
	subject, digest string,
	verdict actiongate.Verdict,
	reason actiongate.Reason,
) actionResult {
	out := actionResult{
		class: class.Class,
		onceOnly: class.Class == actiongate.ClassPersonOnly || a.facts.AlwaysAsk ||
			a.facts.Suspicious && (class.External || a.facts.Level == config.PermissionModeAuto && a.facts.BuiltURL),
		record: agentinstance.ActionDecision{
			SessionID: info.ID, InstanceID: info.InstanceID, ToolID: a.call.Tool, Subject: subject,
			InputDigest: digest, Verdict: string(verdict), Reason: string(reason), DecidedBy: "policy",
			Summary: cmp.Or(subject, a.call.Tool),
		},
	}
	if class.Target != "" {
		out.record.Summary += " · " + diagnostics.RedactAndBound(class.Target, 160)
	}
	return out
}

func (a *boundAction) applyOwnerWords(target string, prepared actiongate.ReviewRequest) {
	var words []string
	for _, word := range prepared.OwnerWords {
		words = append(words, word.Text)
	}
	a.facts.TargetFromOwner = actiongate.TargetFromOwner(target, words)
	if a.facts.BuiltURL && ownerNamedURL(a.call.Input, words) {
		a.facts.BuiltURL = false
	}
}

func (g *daemonActionGate) prepare(
	ctx context.Context,
	info *session.Info,
	a boundAction,
	class actiongate.Classification,
	digest string,
) (actiongate.ReviewRequest, error) {
	args := a.call.Input
	if len(a.sensitive) != 0 {
		var err error
		call := tools.CallRequest{ToolID: tools.ToolID(a.call.Tool), Input: args, SensitiveInputFields: a.sensitive}
		args, err = call.ReviewInput()
		if err != nil {
			return actiongate.ReviewRequest{}, err
		}
	}
	action, err := actiongate.RedactAction(
		actiongate.ActionView{Tool: a.call.Tool, Target: class.Target, Arguments: args},
	)
	if err != nil {
		return actiongate.ReviewRequest{}, err
	}
	req := actiongate.ReviewRequest{
		SessionID:   info.ID,
		InstanceID:  info.InstanceID,
		TurnID:      a.turnID,
		Class:       class.Class,
		Action:      action,
		InputDigest: digest,
	}
	if info.Lineage != nil {
		req.AgentRole = info.Lineage.SpawnRole
	}
	return g.reviewer.Prepare(ctx, req)
}

func (g *daemonActionGate) review(
	ctx context.Context,
	req actiongate.ReviewRequest,
	d *agentinstance.ActionDecision,
) error {
	d.Verdict, d.Reason = string(actiongate.Ask), "review_unavailable"
	result, err := g.reviewer.Review(ctx, req)
	if errors.Is(err, session.ErrActiveTurnMismatch) {
		return err
	}
	d.DecidedBy = "reviewer"
	if result.InputDigest == d.InputDigest {
		d.Model = result.Model
	}
	if err != nil || ctx.Err() != nil || result.InputDigest != d.InputDigest {
		d.Reason = "review_failed"
		return nil
	}
	d.Reason, d.Risk = actiongate.RedactText(
		cmp.Or(result.Reason, "review_uncertain"),
	), result.Risk
	switch result.Decision {
	case actiongate.ReviewAllow:
		d.Verdict = string(actiongate.Run)
	case actiongate.ReviewDeny:
		d.Verdict = string(actiongate.Refuse)
	}
	return nil
}

func (g *daemonActionGate) answer(ctx context.Context, d agentinstance.ActionDecision, allow bool) error {
	d.DecidedBy, d.Model, d.Risk = actionDecidedByPerson, "", ""
	d.Verdict, d.Reason = string(actiongate.Refuse), "person_rejected"
	if allow {
		d.Verdict, d.Reason = string(actiongate.Run), "person_approved"
	}
	if err := g.record(ctx, d); err != nil {
		return fmt.Errorf("record permission response: %w", err)
	}
	return ctx.Err()
}

func (g *daemonActionGate) provider(ctx context.Context, input acp.ProviderAction) (acp.ProviderActionResult, error) {
	provider := &providerRequest{input: input}
	action := boundProviderAction(input)
	action.provider = provider
	result, err := g.decide(ctx, action)
	if err != nil {
		return acp.ProviderActionResult{}, err
	}
	out := acp.ProviderActionResult{
		OnceOnly: result.onceOnly,
		Source:   result.record.DecidedBy,
		Reason:   result.record.Reason,
	}
	switch actiongate.Verdict(result.record.Verdict) {
	case actiongate.Run:
		out.Decision = acp.PermissionDecisionAllowOnce
	case actiongate.Refuse:
		out.Decision = acp.PermissionDecisionRejectOnce
	case actiongate.Ask:
		out.Decision = acp.PermissionDecisionPending
		provider.reason = result.record.Reason
		out.Hold = provider.hold
		out.Answered = func(ctx context.Context, allow bool) error {
			if err := g.answer(ctx, result.record, allow); err != nil {
				return err
			}
			g.recordActProvider(ctx, input, allow, "person_rejected", "")
			return nil
		}
	default:
		return out, errors.New("unknown action decision")
	}
	if out.Decision != acp.PermissionDecisionPending {
		g.recordActProvider(ctx, input, out.Decision == acp.PermissionDecisionAllowOnce, out.Reason, "")
	}
	return out, nil
}

func boundProviderAction(input acp.ProviderAction) boundAction {
	remembered := actiongate.DecisionNone
	executeRule := input.Permitted && input.Kind == actionKindExecute
	if input.Permitted && !executeRule {
		remembered = actiongate.DecisionAllow
	}
	call, args := providerGateCall(input)
	return boundAction{
		executeRule: executeRule, sessionID: input.SessionID, turnID: input.TurnID,
		facts: actiongate.Facts{
			Level: input.Level, Origin: actiongate.OriginProviderRequest, Denied: input.Denied,
			Remembered: remembered, ProviderEscalated: input.Escalated,
		},
		call: call, remoteArguments: args,
	}
}
