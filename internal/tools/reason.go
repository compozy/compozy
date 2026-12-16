package tools

const ReasonResultViewPinned ReasonCode = "result_view_pinned"

// ReasonCode is a deterministic machine-readable reason.
type ReasonCode string

const (
	ReasonCheckInNoMainSession ReasonCode = "check_in_no_main_session"
	// ReasonIDEmpty reports an empty id.
	ReasonIDEmpty ReasonCode = "id_empty"
	// ReasonIDEmptySegment reports a missing namespace segment.
	ReasonIDEmptySegment ReasonCode = "id_empty_segment"
	// ReasonIDInvalidFormat reports a grammar violation.
	ReasonIDInvalidFormat ReasonCode = "id_invalid_format"
	// ReasonIDReservedConflict reports ambiguous reserved separator usage.
	ReasonIDReservedConflict ReasonCode = "reserved_conflict"
	// ReasonReservedNamespace reports an extension or external source claiming a reserved namespace.
	ReasonReservedNamespace ReasonCode = "reserved_namespace"
	// ReasonIDTooLong reports an id over the provider-safe limit.
	ReasonIDTooLong ReasonCode = "id_too_long"
	// ReasonDependencyMissing reports a missing dependency.
	ReasonDependencyMissing ReasonCode = "dependency_missing"
	// ReasonBackendUnhealthy reports an unhealthy backend.
	ReasonBackendUnhealthy ReasonCode = "backend_unhealthy"
	// ReasonBackendDead reports a durably suppressed backend awaiting recovery.
	ReasonBackendDead ReasonCode = "backend_dead"
	// ReasonBackendNotExecutable reports a descriptor without an executable backend.
	ReasonBackendNotExecutable ReasonCode = "backend_not_executable"
	// ReasonExtensionInactive reports an inactive extension.
	ReasonExtensionInactive ReasonCode = "extension_inactive"
	// ReasonExtensionRuntimeMismatch reports a manifest/runtime mismatch.
	ReasonExtensionRuntimeMismatch ReasonCode = "extension_runtime_mismatch"
	// ReasonExtensionCapabilityMissing reports a missing extension capability.
	ReasonExtensionCapabilityMissing ReasonCode = "extension_capability_missing"
	// ReasonExtensionSourceForbidden reports a denied or unconfigured extension source.
	ReasonExtensionSourceForbidden ReasonCode = "extension_source_forbidden"
	// ReasonExtensionNotInstalled reports a missing installed extension.
	ReasonExtensionNotInstalled ReasonCode = "extension_not_installed"
	// ReasonExtensionValidationFailed reports extension lifecycle validation failure.
	ReasonExtensionValidationFailed ReasonCode = "extension_validation_failed"
	// ReasonExtensionGitUnavailable reports that Git cannot be resolved by the daemon.
	ReasonExtensionGitUnavailable ReasonCode = "extension_git_unavailable"
	// ReasonExtensionGitVersionUnsupported reports that the resolved Git version is too old.
	ReasonExtensionGitVersionUnsupported ReasonCode = "extension_git_version_unsupported"
	// ReasonWorktreeGitUnavailable reports that Git cannot support worktree operations.
	ReasonWorktreeGitUnavailable ReasonCode = "worktree_git_unavailable"
	// ReasonWorktreeGitVersionUnsupported reports that Git is too old for worktree operations.
	ReasonWorktreeGitVersionUnsupported ReasonCode = "worktree_git_version_unsupported"
	// ReasonRuntimeDescriptorMissing reports a missing runtime descriptor.
	ReasonRuntimeDescriptorMissing ReasonCode = "runtime_descriptor_missing"
	// ReasonRuntimeDescriptorMismatch reports a runtime descriptor mismatch.
	ReasonRuntimeDescriptorMismatch ReasonCode = "runtime_descriptor_mismatch"
	// ReasonHandlerMissing reports a missing extension handler.
	ReasonHandlerMissing ReasonCode = "handler_missing"
	// ReasonMCPUnreachable reports an unreachable MCP server.
	ReasonMCPUnreachable ReasonCode = "mcp_unreachable"
	// ReasonMCPAuthUnconfigured reports missing MCP auth configuration.
	ReasonMCPAuthUnconfigured ReasonCode = "mcp_auth_unconfigured"
	// ReasonMCPAuthRequired reports that MCP login is required.
	ReasonMCPAuthRequired ReasonCode = "mcp_auth_required"
	// ReasonMCPAuthExpired reports expired MCP auth.
	ReasonMCPAuthExpired ReasonCode = "mcp_auth_expired"
	// ReasonMCPAuthInvalid reports invalid MCP auth.
	ReasonMCPAuthInvalid ReasonCode = "mcp_auth_invalid"
	// ReasonMCPAuthRefreshFailed reports failed MCP auth refresh.
	ReasonMCPAuthRefreshFailed ReasonCode = "mcp_auth_refresh_failed"
	// ReasonSourceDisabled reports a disabled source.
	ReasonSourceDisabled ReasonCode = "source_disabled"
	// ReasonPolicyDenied reports a policy denial.
	ReasonPolicyDenied ReasonCode = "policy_denied"
	// ReasonVisibilityDenied reports a descriptor hidden from a scoped projection.
	ReasonVisibilityDenied ReasonCode = "visibility_denied"
	// ReasonApprovalRequired reports required approval.
	ReasonApprovalRequired ReasonCode = "approval_required"
	// ReasonApprovalUnreachable reports no available approval channel.
	ReasonApprovalUnreachable ReasonCode = "approval_unreachable"
	// ReasonApprovalTimedOut reports approval timeout.
	ReasonApprovalTimedOut ReasonCode = "approval_timed_out"
	// ReasonApprovalCanceled reports approval cancellation.
	ReasonApprovalCanceled ReasonCode = "approval_canceled"
	// ReasonApprovalTokenMissing reports a missing local approval token.
	ReasonApprovalTokenMissing ReasonCode = "approval_token_missing"
	// ReasonApprovalTokenExpired reports an expired local approval token.
	ReasonApprovalTokenExpired ReasonCode = "approval_token_expired"
	// ReasonApprovalTokenMismatch reports a local approval token binding mismatch.
	ReasonApprovalTokenMismatch ReasonCode = "approval_token_mismatch"
	// ReasonApprovalTokenReplayed reports a replayed local approval token.
	ReasonApprovalTokenReplayed ReasonCode = "approval_token_replayed"
	// ReasonApprovalSelfDenied reports an attempted self-approval of a human gate.
	ReasonApprovalSelfDenied ReasonCode = "approval_self_denied"
	// ReasonSelfTargetDenied reports an attempted action against the caller session.
	ReasonSelfTargetDenied ReasonCode = "self_target_denied"
	// ReasonSessionRequired reports a tool call that needs a caller session and the
	// scope carries none.
	ReasonSessionRequired ReasonCode = "session_required"
	// ReasonSessionDenied reports session lineage denial.
	ReasonSessionDenied ReasonCode = "session_denied"
	// ReasonGoalNotActive reports that no visible or reportable Goal exists for the caller session.
	ReasonGoalNotActive ReasonCode = "goal_not_active"
	// ReasonGoalReportConflict reports a report retry whose status or evidence differs.
	ReasonGoalReportConflict ReasonCode = "goal_report_conflict"
	// ReasonGoalEvidenceTooLarge reports inline Goal evidence above the public byte limit.
	ReasonGoalEvidenceTooLarge ReasonCode = "goal_evidence_too_large"
	// ReasonLoopVersionConflict reports a stale Loop definition compare-and-swap.
	ReasonLoopVersionConflict ReasonCode = "loop_version_conflict"
	// ReasonLoopSourceImmutable reports a mutation attempt against a read-only Loop source.
	ReasonLoopSourceImmutable ReasonCode = "loop_source_immutable"
	// ReasonLoopInvalidStatusTransition reports a Loop control requested from an unsupported run status.
	ReasonLoopInvalidStatusTransition ReasonCode = "invalid_status_transition"
	// ReasonLoopTerminalRun reports a Loop control requested after the run reached a terminal status.
	ReasonLoopTerminalRun ReasonCode = "terminal_loop_run"
	// ReasonLoopRunTerminal reports a node lifecycle verb rejected by terminal run truth.
	ReasonLoopRunTerminal ReasonCode = "run_terminal"
	// ReasonLoopNodeNotPaused reports a resume request against a node that is not paused.
	ReasonLoopNodeNotPaused ReasonCode = "node_not_paused"
	// ReasonLoopNodeNotQuarantined reports a requeue request against a node outside quarantine.
	ReasonLoopNodeNotQuarantined ReasonCode = "node_not_quarantined"
	// ReasonLoopAlreadyDecided reports a lifecycle mutation that lost to a durable winner.
	ReasonLoopAlreadyDecided ReasonCode = "already_decided"
	// ReasonScopeMismatch reports caller-supplied scope conflicting with trusted scope.
	ReasonScopeMismatch ReasonCode = "scope_mismatch"
	// ReasonWorkspaceAccessDenied reports a workspace-axis policy denial.
	ReasonWorkspaceAccessDenied ReasonCode = "workspace_access_denied"
	// ReasonHookDenied reports hook denial.
	ReasonHookDenied ReasonCode = "hook_denied"
	// ReasonSchemaInvalid reports invalid JSON schema.
	ReasonSchemaInvalid ReasonCode = "schema_invalid"
	// ReasonConflictedID reports a canonical id conflict.
	ReasonConflictedID ReasonCode = "conflicted_id"
	// ReasonSpawnBudgetExhausted reports a governed spawn refused by a live-child cap.
	ReasonSpawnBudgetExhausted ReasonCode = "spawn_budget_exhausted"
	// ReasonConflictedSanitizedName reports an external-name sanitization conflict.
	ReasonConflictedSanitizedName ReasonCode = "conflicted_sanitized_name"
	// ReasonResultBudgetExceeded reports a result budget violation.
	ReasonResultBudgetExceeded ReasonCode = "result_budget_exceeded"
	// ReasonResultPersistenceFailed reports inability to retain an oversized result.
	ReasonResultPersistenceFailed ReasonCode = "result_persistence_failed"
	// ReasonToolArtifactNotFound reports a missing, expired, or foreign-workspace artifact.
	ReasonToolArtifactNotFound ReasonCode = "tool_artifact_not_found"
	// ReasonToolArtifactCorrupt reports retained bytes that fail integrity verification.
	ReasonToolArtifactCorrupt ReasonCode = "tool_artifact_corrupt"
	// ReasonCallCanceled reports dispatch cancellation.
	ReasonCallCanceled ReasonCode = "call_canceled"
	// ReasonCallTimedOut reports dispatch deadline expiration.
	ReasonCallTimedOut ReasonCode = "call_timed_out"
	// ReasonSecretMetadata reports sensitive metadata in a public envelope.
	ReasonSecretMetadata ReasonCode = "secret_metadata"
	// ReasonToolsetUnknown reports a policy reference to an unknown toolset.
	ReasonToolsetUnknown ReasonCode = "toolset_unknown"
	// ReasonToolsetCycle reports recursive toolset membership.
	ReasonToolsetCycle ReasonCode = "toolset_cycle"
	// ReasonToolUnknown reports a policy reference to an unknown tool.
	ReasonToolUnknown ReasonCode = "tool_unknown"
	// ReasonConfigPathNotFound reports an absent config entry.
	ReasonConfigPathNotFound ReasonCode = "config_path_not_found"
	// ReasonSkillResourceNotFound reports an absent file in a resolved skill.
	ReasonSkillResourceNotFound ReasonCode = "skill_resource_not_found"
	// ReasonSkillDefinitionInvalid reports malformed SKILL.md metadata.
	ReasonSkillDefinitionInvalid ReasonCode = "skill_definition_invalid"
	// ReasonConfigPathForbidden reports an agent-immutable config path.
	ReasonConfigPathForbidden ReasonCode = "config_path_forbidden"
	// ReasonConfigSecretPathForbidden reports a secret-bearing config path.
	ReasonConfigSecretPathForbidden ReasonCode = "config_secret_path_forbidden" // #nosec G101 -- reason code.
	// ReasonConfigTrustRootForbidden reports a trust-root config path.
	ReasonConfigTrustRootForbidden ReasonCode = "config_trust_root_forbidden"
	// ReasonConfigScopeNotAllowed reports an unsupported config write scope.
	ReasonConfigScopeNotAllowed ReasonCode = "config_scope_not_allowed"
	// ReasonConfigValidationFailed reports a validated config writer rejection.
	ReasonConfigValidationFailed ReasonCode = "config_validation_failed"
	// ReasonHookSourceImmutable reports a non-config hook source mutation attempt.
	ReasonHookSourceImmutable ReasonCode = "hook_source_immutable"
	// ReasonHookSecretInputForbidden reports a secret-bearing hook executor input.
	ReasonHookSecretInputForbidden ReasonCode = "hook_secret_input_forbidden"
	// ReasonHookValidationFailed reports a hook normalization or validation rejection.
	ReasonHookValidationFailed ReasonCode = "hook_validation_failed"
	// ReasonAutomationScopeForbidden reports an automation scope or source mutation denial.
	ReasonAutomationScopeForbidden ReasonCode = "automation_scope_forbidden"
	// ReasonAutomationSecretInputForbidden reports forbidden raw automation secret material.
	ReasonAutomationSecretInputForbidden ReasonCode = "automation_secret_input_forbidden" // #nosec G101 -- reason code.
	// ReasonAutomationValidationFailed reports automation manager or model validation rejection.
	ReasonAutomationValidationFailed ReasonCode = "automation_validation_failed"
	// ReasonAutonomySessionRequired reports a session-bound autonomy call without a caller session.
	ReasonAutonomySessionRequired ReasonCode = "autonomy_session_required"
	// ReasonAutonomyNoActiveLease reports no active run lease for the caller session.
	ReasonAutonomyNoActiveLease ReasonCode = "autonomy_no_active_lease"
	// ReasonAutonomyForeignRun reports a run id outside the caller session's active lease.
	ReasonAutonomyForeignRun ReasonCode = "autonomy_foreign_run"
	// ReasonAutonomyLeaseExpired reports an expired or non-active caller lease.
	ReasonAutonomyLeaseExpired ReasonCode = "autonomy_lease_expired"
	// ReasonAutonomyLeaseAlreadyHeld reports multiple active leases for one session.
	ReasonAutonomyLeaseAlreadyHeld ReasonCode = "autonomy_lease_already_held"
	// ReasonAutonomyWorkspaceCapacity reports a workspace whose active-run capacity is full.
	ReasonAutonomyWorkspaceCapacity ReasonCode = "autonomy_workspace_capacity"

	// ReasonA2UIInvalidMessage reports a malformed A2UI envelope, wrong order, or missing surfaceId.
	ReasonA2UIInvalidMessage ReasonCode = "a2ui_invalid_message"
	// ReasonA2UIUnknownCatalog reports a catalogId other than compozy/ui/v1.
	ReasonA2UIUnknownCatalog ReasonCode = "a2ui_unknown_catalog"
	// ReasonA2UIUnknownComponent reports a component outside the closed catalog.
	ReasonA2UIUnknownComponent ReasonCode = "a2ui_unknown_component"
	// ReasonA2UIUnknownProperty reports a property outside the component schema.
	ReasonA2UIUnknownProperty ReasonCode = "a2ui_unknown_property"
	// ReasonA2UIInvalidValue reports a wrong type, enum, range, shape, or dangling reference.
	ReasonA2UIInvalidValue ReasonCode = "a2ui_invalid_value"
	// ReasonA2UIUnknownAction reports an action name outside the surface action registry.
	ReasonA2UIUnknownAction ReasonCode = "a2ui_unknown_action"
	// ReasonA2UIBudgetExceeded reports a component, byte, depth, surface, or context budget.
	ReasonA2UIBudgetExceeded ReasonCode = "a2ui_budget_exceeded"
	// ReasonA2UIUnsupportedFeature reports a v1 exclusion such as @checks, @call, media, or theme.
	ReasonA2UIUnsupportedFeature ReasonCode = "a2ui_unsupported_feature"
	// ReasonA2UIIntegrityError reports a duplicate createSurface or an event id collision.
	ReasonA2UIIntegrityError ReasonCode = "a2ui_integrity_error"
	// ReasonA2UIStaleRevision reports an action against an older surface revision.
	ReasonA2UIStaleRevision ReasonCode = "a2ui_stale_revision"
	// ReasonCheckInWriteNotAllowed reports check-in write not allowed.
	ReasonCheckInWriteNotAllowed ReasonCode = "check_in_write_not_allowed"

	// ReasonCheckInToolNotWritable reports check-in tool not writable.
	ReasonCheckInToolNotWritable ReasonCode = "check_in_tool_not_writable"

	// ReasonCheckInWriteNeedsApproval reports check-in write needs approval.
	ReasonCheckInWriteNeedsApproval ReasonCode = "check_in_write_needs_approval"

	// ReasonCheckInToolBudgetExhausted reports check-in tool budget exhausted.
	ReasonCheckInToolBudgetExhausted ReasonCode = "check_in_tool_budget_exhausted"

	// ReasonCheckInAuditUnavailable reports check-in audit unavailable.
	ReasonCheckInAuditUnavailable ReasonCode = "check_in_audit_unavailable"

	// ReasonCheckInInputInvalid reports check-in input invalid.
	ReasonCheckInInputInvalid ReasonCode = "check_in_input_invalid"

	// ReasonCheckInHookDenied reports check-in hook denied.
	ReasonCheckInHookDenied ReasonCode = "check_in_hook_denied"

	// ReasonCheckInPolicyUnavailable reports check-in policy unavailable.
	ReasonCheckInPolicyUnavailable ReasonCode = "check_in_policy_unavailable"
)

var validReasonCodes = map[ReasonCode]struct{}{
	ReasonCheckInNoMainSession:       {},
	ReasonCheckInWriteNotAllowed:     {},
	ReasonCheckInToolNotWritable:     {},
	ReasonCheckInWriteNeedsApproval:  {},
	ReasonCheckInToolBudgetExhausted: {},
	ReasonCheckInAuditUnavailable:    {},
	ReasonCheckInInputInvalid:        {},
	ReasonCheckInHookDenied:          {},
	ReasonCheckInPolicyUnavailable:   {},

	ReasonIDEmpty:                        {},
	ReasonIDEmptySegment:                 {},
	ReasonIDInvalidFormat:                {},
	ReasonIDReservedConflict:             {},
	ReasonReservedNamespace:              {},
	ReasonIDTooLong:                      {},
	ReasonDependencyMissing:              {},
	ReasonBackendUnhealthy:               {},
	ReasonBackendDead:                    {},
	ReasonBackendNotExecutable:           {},
	ReasonExtensionInactive:              {},
	ReasonExtensionRuntimeMismatch:       {},
	ReasonExtensionCapabilityMissing:     {},
	ReasonExtensionSourceForbidden:       {},
	ReasonExtensionNotInstalled:          {},
	ReasonExtensionValidationFailed:      {},
	ReasonExtensionGitUnavailable:        {},
	ReasonExtensionGitVersionUnsupported: {},
	ReasonWorktreeGitUnavailable:         {},
	ReasonWorktreeGitVersionUnsupported:  {},
	ReasonRuntimeDescriptorMissing:       {},
	ReasonRuntimeDescriptorMismatch:      {},
	ReasonHandlerMissing:                 {},
	ReasonMCPUnreachable:                 {},
	ReasonMCPAuthUnconfigured:            {},
	ReasonMCPAuthRequired:                {},
	ReasonMCPAuthExpired:                 {},
	ReasonMCPAuthInvalid:                 {},
	ReasonMCPAuthRefreshFailed:           {},
	ReasonSourceDisabled:                 {},
	ReasonPolicyDenied:                   {},
	ReasonVisibilityDenied:               {},
	ReasonApprovalRequired:               {},
	ReasonApprovalUnreachable:            {},
	ReasonApprovalTimedOut:               {},
	ReasonApprovalCanceled:               {},
	ReasonApprovalTokenMissing:           {},
	ReasonApprovalTokenExpired:           {},
	ReasonApprovalTokenMismatch:          {},
	ReasonApprovalTokenReplayed:          {},
	ReasonApprovalSelfDenied:             {},
	ReasonSelfTargetDenied:               {},
	ReasonSessionRequired:                {},
	ReasonSessionDenied:                  {},
	ReasonGoalNotActive:                  {},
	ReasonGoalReportConflict:             {},
	ReasonGoalEvidenceTooLarge:           {},
	ReasonLoopVersionConflict:            {},
	ReasonLoopSourceImmutable:            {},
	ReasonLoopInvalidStatusTransition:    {},
	ReasonLoopTerminalRun:                {},
	ReasonLoopRunTerminal:                {},
	ReasonLoopNodeNotPaused:              {},
	ReasonLoopNodeNotQuarantined:         {},
	ReasonLoopAlreadyDecided:             {},
	ReasonWorkspaceAccessDenied:          {},
	ReasonHookDenied:                     {},
	ReasonSchemaInvalid:                  {},
	ReasonConflictedID:                   {},
	ReasonSpawnBudgetExhausted:           {},
	ReasonConflictedSanitizedName:        {},
	ReasonResultBudgetExceeded:           {},
	ReasonResultPersistenceFailed:        {},
	ReasonToolArtifactNotFound:           {},
	ReasonToolArtifactCorrupt:            {},
	ReasonCallCanceled:                   {},
	ReasonCallTimedOut:                   {},
	ReasonSecretMetadata:                 {},
	ReasonToolsetUnknown:                 {},
	ReasonToolsetCycle:                   {},
	ReasonToolUnknown:                    {},
	ReasonConfigPathNotFound:             {},
	ReasonSkillResourceNotFound:          {},
	ReasonSkillDefinitionInvalid:         {},
	ReasonConfigPathForbidden:            {},
	ReasonConfigSecretPathForbidden:      {},
	ReasonConfigTrustRootForbidden:       {},
	ReasonConfigScopeNotAllowed:          {},
	ReasonConfigValidationFailed:         {},
	ReasonHookSourceImmutable:            {},
	ReasonHookSecretInputForbidden:       {},
	ReasonHookValidationFailed:           {},
	ReasonAutomationScopeForbidden:       {},
	ReasonAutomationSecretInputForbidden: {},
	ReasonAutomationValidationFailed:     {},
	ReasonAutonomySessionRequired:        {},
	ReasonAutonomyNoActiveLease:          {},
	ReasonAutonomyForeignRun:             {},
	ReasonAutonomyLeaseExpired:           {},
	ReasonAutonomyLeaseAlreadyHeld:       {},
	ReasonAutonomyWorkspaceCapacity:      {},

	ReasonA2UIInvalidMessage:     {},
	ReasonA2UIUnknownCatalog:     {},
	ReasonA2UIUnknownComponent:   {},
	ReasonA2UIUnknownProperty:    {},
	ReasonA2UIInvalidValue:       {},
	ReasonA2UIUnknownAction:      {},
	ReasonA2UIBudgetExceeded:     {},
	ReasonA2UIUnsupportedFeature: {},
	ReasonA2UIIntegrityError:     {},
	ReasonA2UIStaleRevision:      {},
}

// Validate ensures the reason code is documented.
func (r ReasonCode) Validate(field string) error {
	if _, ok := validReasonCodes[r]; ok {
		return nil
	}
	return NewValidationError(field, ReasonPolicyDenied, "unsupported reason code")
}
