package tools

const (
	ToolIDOperationList       ToolID = "compozy__operation_list"
	ToolIDOperationResolve    ToolID = "compozy__operation_resolve"
	ToolIDFollowUpList        ToolID = "compozy__follow_up_list"
	ToolIDFollowUpAdd         ToolID = "compozy__follow_up_add"
	ToolIDFollowUpUpdate      ToolID = "compozy__follow_up_update"
	ToolIDAgentSkillPropose   ToolID = "compozy__agent_skill_propose"
	ToolIDAgentSkillReviews   ToolID = "compozy__agent_skill_reviews"
	ToolIDAgentInstanceCheck  ToolID = "compozy__agent_instance_check"
	ToolIDAgentInstanceChecks ToolID = "compozy__agent_instance_checks"
	// ToolIDAgentInstanceSkillAutoApprove turns per-instance skill auto-approve on (operator) or off.
	ToolIDAgentInstanceSkillAutoApprove ToolID = "compozy__agent_instance_skill_auto_approve"
	ToolIDAgentInstanceOccurrence       ToolID = "compozy__agent_instance_occurrence"
	ToolIDAgentActivity                 ToolID = "compozy__agent_activity"
	ToolIDAgentDeliveries               ToolID = "compozy__agent_deliveries"
	ToolIDAgentInstanceGet              ToolID = "compozy__agent_instance_get"
	ToolIDAgentInstanceAway             ToolID = "compozy__agent_instance_away"
	ToolIDAgentInstanceSeen             ToolID = "compozy__agent_instance_mark_seen"
	ToolIDAgentInstanceCheckIns         ToolID = "compozy__agent_instance_check_ins"
	ToolIDAgentInstanceCreate           ToolID = "compozy__agent_instance_create"
	ToolIDAgentInstanceList             ToolID = "compozy__agent_instance_list"
	ToolIDAgentInstancePause            ToolID = "compozy__agent_instance_pause"
	ToolIDAgentInstanceResume           ToolID = "compozy__agent_instance_resume"
	ToolIDAgentInstanceUnarchive        ToolID = "compozy__agent_instance_unarchive"
	ToolIDAgentInstanceArchive          ToolID = "compozy__agent_instance_archive"
	ToolIDAgentInstanceEnsureMain       ToolID = "compozy__agent_instance_ensure_main"
	ToolIDAgentInstanceClearMain        ToolID = "compozy__agent_instance_clear_main"
	ToolIDAgentInstanceProposalDismiss  ToolID = "compozy__agent_instance_proposal_dismiss"
	ToolIDAgentInstanceDecisions        ToolID = "compozy__agent_instance_decisions"
	ToolIDAgentInstanceAlwaysAsk        ToolID = "compozy__agent_instance_always_ask"
	ToolIDAgentInstanceProposalKinds    ToolID = "compozy__agent_instance_proposal_kinds"
	ToolIDAgentInstanceProposalPick     ToolID = "compozy__agent_instance_proposal_pick"
	ToolIDAgentInstanceProposalSnooze   ToolID = "compozy__agent_instance_proposal_snooze"
	ToolIDAgentInstanceProposalUnsnooze ToolID = "compozy__agent_instance_proposal_unsnooze"
	ToolIDAgentInstanceMovePropose      ToolID = "compozy__agent_instance_move_propose"
	ToolIDAgentInstanceMoveStatus       ToolID = "compozy__agent_instance_move_status"
	ToolIDAgentInstanceDayCards         ToolID = "compozy__agent_instance_day_cards"
	ToolIDAgentInstanceGoals            ToolID = "compozy__agent_instance_goals"
	ToolIDAgentInstanceReports          ToolID = "compozy__agent_instance_reports"
)

// ProposalOperatorGuard rejects agent calls before an approval can suggest operator authority.
func ProposalOperatorGuard(scope Scope, id ToolID) error {
	if scope.HumanOperator() && scope.SessionID == "" {
		return nil
	}
	code := proposalOperatorCode(id)
	if code == "" {
		return nil
	}
	failure := NewToolError(code, id, "Only the operator can change a proposal.", ErrToolDenied)
	failure.HTTPStatus = 403
	failure.PublicMessage = failure.Message
	return failure
}

func proposalOperatorCode(id ToolID) ErrorCode {
	switch id {
	case ToolIDAgentInstanceProposalPick:
		return "proposal_pick_operator_only"
	case ToolIDAgentInstanceProposalDismiss, ToolIDAgentInstanceProposalSnooze, ToolIDAgentInstanceProposalUnsnooze:
		return "proposal_disposition_operator_only"
	default:
		return ""
	}
}
