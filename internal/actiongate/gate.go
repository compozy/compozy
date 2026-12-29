// Package actiongate decides permissions from trusted facts about one bound call.
package actiongate

import "github.com/compozy/compozy/internal/config"

type Verdict string
type Reason string
type Origin string
type Class string
type Decision string

const (
	Run    Verdict = "run"
	Review Verdict = "review"
	Ask    Verdict = "ask"
	Refuse Verdict = "refuse"

	OriginHostedTool      Origin = "hosted_tool"
	OriginProviderRequest Origin = "provider_request"

	ClassRead       Class = "read"
	ClassInspect    Class = "inspect"
	ClassEdit       Class = "edit"
	ClassOwnWork    Class = "own_work"
	ClassChange     Class = "change"
	ClassOutward    Class = "outward"
	ClassPersonOnly Class = "person_only"

	DecisionNone   Decision = "none"
	DecisionAllow  Decision = "allow"
	DecisionReject Decision = "reject"
)

type Facts struct {
	Origin            Origin
	Level             config.PermissionMode
	Class             Class
	External          bool
	BuiltURL          bool
	TargetFromOwner   bool
	Denied            bool
	Remembered        Decision
	AlwaysAsk         bool
	Suspicious        bool
	ProviderEscalated bool
	ReviewerReady     bool
}

// Decide evaluates the first matching rule. A reason never contains call arguments.
func Decide(f Facts) (Verdict, Reason) {
	switch {
	case f.Denied || f.Level == config.PermissionModeDenyAll || f.Level.Rank() < 0:
		return Refuse, "denied"
	case f.Remembered == DecisionReject:
		return Refuse, "remembered_reject"
	case f.Level == config.PermissionModeApproveAll:
		return Run, "full_access"
	case f.AlwaysAsk:
		return Ask, "always_ask"
	}
	return decideAction(f)
}

func decideAction(f Facts) (Verdict, Reason) {
	auto := f.Level == config.PermissionModeAuto
	edits := auto || f.Level == config.PermissionModeApproveEdits
	builtURL := auto && f.Suspicious && f.BuiltURL && (f.Class == ClassInspect || f.Class == ClassRead)
	external := f.Suspicious && (f.External || f.Class == ClassOutward)
	permitted := f.Class == ClassRead || f.Class == ClassOwnWork ||
		edits && (f.Class == ClassEdit || f.Class == ClassInspect)
	switch {
	case !builtURL && permitted:
		return Run, "permitted"
	case f.Remembered == DecisionAllow && !external && !builtURL:
		return Run, "remembered_allow"
	}
	return decideReview(f, external, auto)
}

func decideReview(f Facts, external, auto bool) (Verdict, Reason) {
	switch {
	case f.Class == ClassPersonOnly:
		return Ask, "person_only"
	case f.Origin == OriginProviderRequest && f.ProviderEscalated:
		return Ask, "provider_escalated"
	case external && !f.TargetFromOwner:
		return Ask, "suspicious_external"
	case auto && f.ReviewerReady:
		return Review, "action_review"
	default:
		return Ask, "approval_required"
	}
}
