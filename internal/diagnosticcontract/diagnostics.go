package diagnosticcontract

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// DiagnosticItem is the canonical actionable-diagnostic wire shape.
type DiagnosticItem struct {
	ID               string         `json:"id"`
	Code             string         `json:"code"`
	Severity         string         `json:"severity"`
	Category         string         `json:"category"`
	Title            string         `json:"title"`
	Message          string         `json:"message"`
	SuggestedCommand string         `json:"suggested_command,omitempty"`
	DocURL           string         `json:"doc_url,omitempty"`
	DataFreshness    string         `json:"data_freshness"`
	Evidence         map[string]any `json:"evidence,omitempty"`
}

const (
	SeverityOK       = "ok"
	SeverityInfo     = "info"
	SeverityWarn     = "warn"
	SeverityError    = "error"
	SeverityCritical = "critical"
)

const (
	FreshnessLive    = "live"
	FreshnessOffline = "offline"
	FreshnessStale   = "stale"
)

const (
	CategoryProvider   = "provider"
	CategoryDaemon     = "daemon"
	CategoryConfig     = "config"
	CategoryVault      = "vault"
	CategoryMCP        = "mcp"
	CategoryExtension  = "extension"
	CategorySession    = "session"
	CategoryTask       = "task"
	CategoryHome       = "home"
	CategorySecrets    = "secrets"
	CategoryMigrations = "migrations"
)

const (
	CodeAgentNameReserved                  = "agent_name_reserved"
	CodeBinaryVersionMismatch              = "binary_version_mismatch"
	CodeBulkTooLarge                       = "bulk_too_large"
	CodeBundleConsentRequired              = "bundle_consent_required"
	CodeBundlePartialFailure               = "bundle_partial_failure"
	CodeBundleSizeExceeded                 = "bundle_size_exceeded"
	CodeConfigActiveSessionsBlock          = "config_active_sessions_block"
	CodeConfigApplyUnsupported             = "config_apply_unsupported"
	CodeConfigDriftPresent                 = "config_drift_present"
	CodeConfigDriftStale                   = "config_drift_stale"
	CodeConfigInvalid                      = "config_invalid"
	CodeConfigPartialFailure               = "config_partial_failure"
	CodeConfigProfileLayerOrphaned         = "config_profile_layer_orphaned"
	CodeConfigReloadTimeout                = "config_reload_timeout"
	CodeConfigRestartRequired              = "config_restart_required"
	CodeConfigValidateFailed               = "config_validate_failed"
	CodeConfigValidated                    = "config_validated"
	CodeCursorConflict                     = "cursor_conflict"
	CodeDaemonHealthUnavailable            = "daemon_health_unavailable"
	CodeDaemonDraining                     = "daemon_draining"
	CodeDaemonRequestTimeout               = "daemon_request_timeout"
	CodeDaemonRestartPaused                = "daemon_restart_paused"
	CodeDaemonStateSuspect                 = "daemon_state_suspect"
	CodeDaemonStatusOK                     = "daemon_status_ok"
	CodeDaemonUnavailable                  = "daemon_unavailable"
	CodeDiskWriteFailed                    = "disk_write_failed"
	CodeExtensionChecksumUnverified        = "extension_checksum_unverified"
	CodeExtensionGitUnavailable            = "extension_git_unavailable"
	CodeExtensionGitVersionUnsupported     = "extension_git_version_unsupported"
	CodeExtensionInstallFailed             = "extension_install_failed"
	CodeExtensionInstallCleanupFailed      = "extension_install_cleanup_failed"
	CodeExtensionRemoveCleanupFailed       = "extension_remove_cleanup_failed"
	CodeExtensionUpdateFailed              = "extension_update_failed"
	CodeExtensionUpdateVersionUnknown      = "extension_update_version_unknown"
	CodeExtensionUpdateCleanupFailed       = "extension_update_cleanup_failed"
	CodeExtensionInUse                     = "extension_in_use"
	CodeExtensionNotFound                  = "extension_not_found"
	CodeExtensionNotBuiltin                = "extension_not_builtin"
	CodeExtensionBuiltinNotRemoved         = "extension_builtin_not_removed"
	CodeExtensionExists                    = "extension_exists"
	CodeExtensionRestoreFailed             = "extension_restore_failed"
	CodeExtensionRemovalCompensationFailed = "extension_removal_compensation_failed"
	CodeExtensionRuntimeUnavailable        = "extension_runtime_unavailable"
	CodeExtensionMCPServerUnhealthy        = "extension_mcp_server_unhealthy"
	CodeFlagNotApplicable                  = "flag_not_applicable"
	CodeForbiddenOperatorAction            = "forbidden_operator_action"
	CodeForceOpRateLimited                 = "force_op_rate_limited"
	CodeForceOpRequiresReason              = "force_op_requires_reason"
	CodeHomeDiskSpaceCritical              = "home_disk_space_critical"
	CodeHomeDiskSpaceLow                   = "home_disk_space_low"
	CodeHomePathMissing                    = "home_path_missing"
	CodeHomePermsWrong                     = "home_perms_wrong"
	CodeIDFormatUnknown                    = "id_format_unknown"
	CodeIdentityLookupUnavailable          = "identity_lookup_unavailable"
	CodeIdentityMismatch                   = "identity_mismatch"
	CodeIdentityRequired                   = "identity_required"
	CodeIdentityStale                      = "identity_stale"
	CodeIdentityUnauthorized               = "identity_unauthorized"
	CodeLegacyDatabase                     = "legacy_database"
	CodeMarketplaceUnavailable             = "marketplace_unavailable"
	CodeMarketplacePluginDuplicate         = "duplicate_plugin"
	CodeMarketplacePluginInvalid           = "invalid_plugin"
	CodeMarketplacePluginSourceUnsupported = "unsupported_source"
	CodeModelNotFound                      = "model_not_found"
	CodeModelUnavailable                   = "model_unavailable"
	CodeMCPAuthRequired                    = "mcp_auth_required"
	CodeMCPInstallEventPersistFailed       = "mcp_install_event_persist_failed"
	CodeMCPServerReady                     = "mcp_server_ready"
	CodeMCPServerUnavailable               = "mcp_server_unavailable"
	CodeMigrationsPending                  = "migrations_pending"
	CodeProbeFailed                        = "probe_failed"
	CodeProbeTimeout                       = "probe_timeout"
	CodePromptDispatchIndeterminate        = "prompt_dispatch_indeterminate"
	CodePromptIdempotencyConflict          = "prompt_idempotency_conflict"
	CodePromptMessageIdentityConflict      = "prompt_message_identity_conflict"
	CodeProviderClassificationUnknown      = "provider_classification_unknown"
	CodeProviderCLIMissing                 = "provider_cli_missing"
	CodeProviderCredentialUnresolved       = "provider_credential_unresolved"
	CodeProviderDefaultDisableRejected     = "provider_default_disable_rejected"
	CodeProviderDisabled                   = "provider_disabled"
	CodeProviderLoginRequiresLocalTTY      = "provider_login_requires_local_tty"
	CodeProviderProxyStatus                = "provider_proxy_status"
	CodeProviderAuthenticated              = "provider_authenticated"
	CodeProviderNotAuthenticated           = "provider_not_authenticated"
	CodeProviderNotInstalled               = "provider_not_installed"
	CodeProviderPermissionDenied           = "provider_permission_denied"
	CodeProviderRateLimited                = "provider_rate_limited"
	CodeProviderTransientFailure           = "provider_transient_failure"
	CodeReasoningEffortUnsupported         = "reasoning_effort_unsupported"
	CodeReasoningOptionMissing             = "reasoning_option_missing"
	CodeSpeedRejected                      = "speed_rejected"
	CodeRoleAgentNotFound                  = "role_agent_not_found"
	CodeRoleResolutionFailed               = "role_resolution_failed"
	CodeRoleUnknown                        = "role_unknown"
	CodeRetryChainTooDeep                  = "retry_chain_too_deep"
	CodeSchedulerReady                     = "scheduler_ready"
	CodeSchedulerPaused                    = "scheduler_paused"
	CodeSchemaAhead                        = "schema_ahead"
	// #nosec G101 -- diagnostic code label, not credential material.
	CodeSecretsPermsWrong      = "secrets_perms_wrong"
	CodeSessionBusy            = "session_busy"
	CodeCompactionUnsupported  = "compaction_unsupported"
	CodeSessionLocked          = "session_locked"
	CodeSessionQueueFull       = "session_queue_full"
	CodeSessionResumeAmbiguous = "session_resume_ambiguous"
	CodeSkillRegistryReady     = "skill_registry_ready"
	CodeSkillNotFound          = "skill_not_found"
	CodeSocketPathUnwritable   = "socket_path_unwritable"
	CodeTaskRunAlreadyTerminal = "task_run_already_terminal"
	CodeTaskRunCrashed         = "task_run_crashed"
	CodeTaskRunNotRecoverable  = "task_run_not_recoverable"
	CodeTaskRunNotReleasable   = "task_run_not_releasable"
	CodeTaskRunOrphan          = "task_run_orphan"
	CodeTaskRunStaleLease      = "task_run_stale_lease"
	CodeTaskRunStillActive     = "task_run_still_active"
	CodeTaskRunStranded        = "task_run_stranded"
	CodeTaskRunStuck           = "task_run_stuck"
	CodeUnknownActorFormat     = "unknown_actor_format"
	CodeUnknownComponent       = "unknown_component"
	CodeVaultRefUnresolved     = "vault_ref_unresolved"
)

const (
	CodeExtensionClientPlaceholderInvalid     = "client_placeholder_invalid"
	CodeExtensionClientFieldIgnored           = "client_field_ignored"
	CodeExtensionClientMCPDiscovered          = "client_mcp_discovered"
	CodeExtensionClientComponentIgnored       = "client_component_ignored"
	CodeExtensionAgentPluginComponentSkipped  = "extension_agent_plugin_component_skipped"
	CodeExtensionAgentPluginManifestInvalid   = "extension_agent_plugin_manifest_invalid"
	CodeExtensionAgentPluginNotManifest       = "extension_agent_plugin_not_manifest"
	CodeExtensionAgentPluginSchemaUnsupported = "extension_agent_plugin_schema_unsupported"
)

const (
	CodeExtensionActivationFailed        = "extension_activation_failed"
	CodeExtensionArchiveDigestMismatch   = "extension_archive_digest_mismatch"
	CodeExtensionNameConflict            = "extension_name_conflict"
	CodeExtensionSourceChanged           = "extension_source_changed"
	CodeExtensionInputsRequired          = "extension_inputs_required"
	CodeExtensionInputInvalid            = "extension_input_invalid"
	CodeExtensionInputOverwriteDenied    = "extension_input_overwrite_denied"
	CodeExtensionDependenciesRequired    = "extension_dependencies_required"
	CodeExtensionDependencyGraphInvalid  = "extension_dependency_graph_invalid"
	CodeExtensionDependencyInUse         = "extension_dependency_in_use"
	CodeExtensionAgentConflict           = "extension_agent_conflict"
	CodeExtensionEnvBindingDangling      = "extension_env_binding_dangling"
	CodeExtensionEnvBindingInvalid       = "extension_env_binding_invalid"
	CodeExtensionEnvBindingUndeclared    = "extension_env_binding_undeclared"
	CodeExtensionKindRemoved             = "extension_kind_removed"
	CodeExtensionRegistryTierUnverified  = "extension_registry_tier_unverified"
	CodeExtensionUnverifiedPolicyBlocked = "extension_unverified_policy_blocked"
)

// DiagnosticCodeSpec records the canonical owner metadata for one code.
type DiagnosticCodeSpec struct {
	Code     string
	Category string
}

var diagnosticCodeSpecs = []DiagnosticCodeSpec{
	{Code: CodeAgentNameReserved, Category: CategoryConfig},
	{Code: CodeBinaryVersionMismatch, Category: CategoryHome},
	{Code: CodeBulkTooLarge, Category: CategoryTask},
	{Code: CodeBundleConsentRequired, Category: CategoryDaemon},
	{Code: CodeBundlePartialFailure, Category: CategoryDaemon},
	{Code: CodeBundleSizeExceeded, Category: CategoryDaemon},
	{Code: CodeConfigActiveSessionsBlock, Category: CategoryConfig},
	{Code: CodeConfigApplyUnsupported, Category: CategoryConfig},
	{Code: CodeConfigDriftPresent, Category: CategoryConfig},
	{Code: CodeConfigDriftStale, Category: CategoryConfig},
	{Code: CodeConfigInvalid, Category: CategoryConfig},
	{Code: CodeConfigPartialFailure, Category: CategoryConfig},
	{Code: CodeConfigProfileLayerOrphaned, Category: CategoryConfig},
	{Code: CodeConfigReloadTimeout, Category: CategoryConfig},
	{Code: CodeConfigRestartRequired, Category: CategoryConfig},
	{Code: CodeConfigValidateFailed, Category: CategoryConfig},
	{Code: CodeConfigValidated, Category: CategoryConfig},
	{Code: CodeCursorConflict, Category: CategoryDaemon},
	{Code: CodeDaemonHealthUnavailable, Category: CategoryDaemon},
	{Code: CodeDaemonDraining, Category: CategoryDaemon},
	{Code: CodeDaemonRequestTimeout, Category: CategoryDaemon},
	{Code: CodeDaemonRestartPaused, Category: CategoryDaemon},
	{Code: CodeDaemonStateSuspect, Category: CategoryDaemon},
	{Code: CodeDaemonStatusOK, Category: CategoryDaemon},
	{Code: CodeDaemonUnavailable, Category: CategoryDaemon},
	{Code: CodeDiskWriteFailed, Category: CategoryDaemon},
	{Code: CodeExtensionActivationFailed, Category: CategoryExtension},
	{Code: CodeExtensionArchiveDigestMismatch, Category: CategoryExtension},
	{Code: CodeExtensionNameConflict, Category: CategoryExtension},
	{Code: CodeExtensionSourceChanged, Category: CategoryExtension},
	{Code: CodeExtensionInputsRequired, Category: CategoryExtension},
	{Code: CodeExtensionInputInvalid, Category: CategoryExtension},
	{Code: CodeExtensionInputOverwriteDenied, Category: CategoryExtension},
	{Code: CodeExtensionDependenciesRequired, Category: CategoryExtension},
	{Code: CodeExtensionDependencyGraphInvalid, Category: CategoryExtension},
	{Code: CodeExtensionDependencyInUse, Category: CategoryExtension},
	{Code: CodeExtensionAgentConflict, Category: CategoryExtension},
	{Code: CodeExtensionChecksumUnverified, Category: CategoryExtension},
	{Code: CodeExtensionEnvBindingDangling, Category: CategoryExtension},
	{Code: CodeExtensionEnvBindingInvalid, Category: CategoryExtension},
	{Code: CodeExtensionEnvBindingUndeclared, Category: CategoryExtension},
	{Code: CodeExtensionGitUnavailable, Category: CategoryExtension},
	{Code: CodeExtensionGitVersionUnsupported, Category: CategoryExtension},
	{Code: CodeExtensionKindRemoved, Category: CategoryExtension},
	{Code: CodeExtensionRegistryTierUnverified, Category: CategoryExtension},
	{Code: CodeExtensionUnverifiedPolicyBlocked, Category: CategoryExtension},
	{Code: CodeExtensionInstallFailed, Category: CategoryExtension},
	{Code: CodeExtensionInstallCleanupFailed, Category: CategoryExtension},
	{Code: CodeExtensionRemoveCleanupFailed, Category: CategoryExtension},
	{Code: CodeExtensionUpdateFailed, Category: CategoryExtension},
	{Code: CodeExtensionUpdateVersionUnknown, Category: CategoryExtension},
	{Code: CodeExtensionUpdateCleanupFailed, Category: CategoryExtension},
	{Code: CodeExtensionInUse, Category: CategoryExtension},
	{Code: CodeExtensionNotFound, Category: CategoryExtension},
	{Code: CodeExtensionNotBuiltin, Category: CategoryExtension},
	{Code: CodeExtensionBuiltinNotRemoved, Category: CategoryExtension},
	{Code: CodeExtensionExists, Category: CategoryExtension},
	{Code: CodeExtensionRestoreFailed, Category: CategoryExtension},
	{Code: CodeExtensionRemovalCompensationFailed, Category: CategoryExtension},
	{Code: CodeExtensionRuntimeUnavailable, Category: CategoryExtension},
	{Code: CodeExtensionMCPServerUnhealthy, Category: CategoryExtension},
	{Code: CodeExtensionAgentPluginComponentSkipped, Category: CategoryExtension},
	{Code: CodeExtensionClientComponentIgnored, Category: CategoryExtension},
	{Code: CodeExtensionClientPlaceholderInvalid, Category: CategoryExtension},
	{Code: CodeExtensionClientFieldIgnored, Category: CategoryExtension},
	{Code: CodeExtensionClientMCPDiscovered, Category: CategoryExtension},
	{Code: CodeExtensionAgentPluginManifestInvalid, Category: CategoryExtension},
	{Code: CodeExtensionAgentPluginNotManifest, Category: CategoryExtension},
	{Code: CodeExtensionAgentPluginSchemaUnsupported, Category: CategoryExtension},
	{Code: CodeFlagNotApplicable, Category: CategoryDaemon},
	{Code: CodeForbiddenOperatorAction, Category: CategoryTask},
	{Code: CodeForceOpRateLimited, Category: CategoryTask},
	{Code: CodeForceOpRequiresReason, Category: CategoryTask},
	{Code: CodeHomeDiskSpaceCritical, Category: CategoryHome},
	{Code: CodeHomeDiskSpaceLow, Category: CategoryHome},
	{Code: CodeHomePathMissing, Category: CategoryHome},
	{Code: CodeHomePermsWrong, Category: CategoryHome},
	{Code: CodeIDFormatUnknown, Category: CategoryTask},
	{Code: CodeIdentityLookupUnavailable, Category: CategorySession},
	{Code: CodeIdentityMismatch, Category: CategorySession},
	{Code: CodeIdentityRequired, Category: CategorySession},
	{Code: CodeIdentityStale, Category: CategorySession},
	{Code: CodeIdentityUnauthorized, Category: CategorySession},
	{Code: CodeLegacyDatabase, Category: CategoryMigrations},
	{Code: CodeMarketplaceUnavailable, Category: CategoryExtension},
	{Code: CodeMarketplacePluginDuplicate, Category: CategoryExtension},
	{Code: CodeMarketplacePluginInvalid, Category: CategoryExtension},
	{Code: CodeMarketplacePluginSourceUnsupported, Category: CategoryExtension},
	{Code: CodeModelNotFound, Category: CategoryProvider},
	{Code: CodeModelUnavailable, Category: CategoryProvider},
	{Code: CodeMCPAuthRequired, Category: CategoryMCP},
	{Code: CodeMCPInstallEventPersistFailed, Category: CategoryMCP},
	{Code: CodeMCPServerReady, Category: CategoryMCP},
	{Code: CodeMCPServerUnavailable, Category: CategoryMCP},
	{Code: CodeMigrationsPending, Category: CategoryMigrations},
	{Code: CodeProbeFailed, Category: CategoryDaemon},
	{Code: CodeProbeTimeout, Category: CategoryDaemon},
	{Code: CodePromptDispatchIndeterminate, Category: CategorySession},
	{Code: CodePromptIdempotencyConflict, Category: CategorySession},
	{Code: CodePromptMessageIdentityConflict, Category: CategorySession},
	{Code: CodeProviderClassificationUnknown, Category: CategoryProvider},
	{Code: CodeProviderCLIMissing, Category: CategoryProvider},
	{Code: CodeProviderCredentialUnresolved, Category: CategoryProvider},
	{Code: CodeProviderDefaultDisableRejected, Category: CategoryProvider},
	{Code: CodeProviderDisabled, Category: CategoryProvider},
	{Code: CodeProviderLoginRequiresLocalTTY, Category: CategoryProvider},
	{Code: CodeProviderProxyStatus, Category: CategoryProvider},
	{Code: CodeProviderAuthenticated, Category: CategoryProvider},
	{Code: CodeProviderNotAuthenticated, Category: CategoryProvider},
	{Code: CodeProviderNotInstalled, Category: CategoryProvider},
	{Code: CodeProviderPermissionDenied, Category: CategoryProvider},
	{Code: CodeProviderRateLimited, Category: CategoryProvider},
	{Code: CodeProviderTransientFailure, Category: CategoryProvider},
	{Code: CodeReasoningEffortUnsupported, Category: CategoryProvider},
	{Code: CodeReasoningOptionMissing, Category: CategoryProvider},
	{Code: CodeSpeedRejected, Category: CategoryProvider},
	{Code: CodeRoleAgentNotFound, Category: CategoryConfig},
	{Code: CodeRoleResolutionFailed, Category: CategoryConfig},
	{Code: CodeRoleUnknown, Category: CategoryConfig},
	{Code: CodeRetryChainTooDeep, Category: CategoryTask},
	{Code: CodeSchedulerReady, Category: CategoryTask},
	{Code: CodeSchedulerPaused, Category: CategoryTask},
	{Code: CodeSchemaAhead, Category: CategoryMigrations},
	{Code: CodeSecretsPermsWrong, Category: CategorySecrets},
	{Code: CodeSessionBusy, Category: CategorySession},
	{Code: CodeCompactionUnsupported, Category: CategorySession},
	{Code: CodeSessionLocked, Category: CategorySession},
	{Code: CodeSessionQueueFull, Category: CategorySession},
	{Code: CodeSessionResumeAmbiguous, Category: CategorySession},
	{Code: CodeSkillRegistryReady, Category: CategoryExtension},
	{Code: CodeSkillNotFound, Category: CategoryExtension},
	{Code: CodeSocketPathUnwritable, Category: CategoryDaemon},
	{Code: CodeTaskRunAlreadyTerminal, Category: CategoryTask},
	{Code: CodeTaskRunCrashed, Category: CategoryTask},
	{Code: CodeTaskRunNotRecoverable, Category: CategoryTask},
	{Code: CodeTaskRunNotReleasable, Category: CategoryTask},
	{Code: CodeTaskRunOrphan, Category: CategoryTask},
	{Code: CodeTaskRunStaleLease, Category: CategoryTask},
	{Code: CodeTaskRunStillActive, Category: CategoryTask},
	{Code: CodeTaskRunStranded, Category: CategoryTask},
	{Code: CodeTaskRunStuck, Category: CategoryTask},
	{Code: CodeUnknownActorFormat, Category: CategoryDaemon},
	{Code: CodeUnknownComponent, Category: CategoryDaemon},
	{Code: CodeVaultRefUnresolved, Category: CategoryVault},
}

var (
	diagnosticSeveritySet  = setFromValues(SeverityOK, SeverityInfo, SeverityWarn, SeverityError, SeverityCritical)
	diagnosticFreshnessSet = setFromValues(FreshnessLive, FreshnessOffline, FreshnessStale)
	diagnosticCategorySet  = setFromValues(
		CategoryProvider,
		CategoryDaemon,
		CategoryConfig,
		CategoryVault,
		CategoryMCP,
		CategoryExtension,
		CategorySession,
		CategoryTask,
		CategoryHome,
		CategorySecrets,
		CategoryMigrations,
	)
	diagnosticCodeCategoryMap = categoryMapFromCodeSpecs(allDiagnosticCodeSpecs())
)

func setFromValues(values ...string) map[string]struct{} {
	out := make(map[string]struct{}, len(values))
	for _, value := range values {
		out[value] = struct{}{}
	}
	return out
}

func categoryMapFromCodeSpecs(specs []DiagnosticCodeSpec) map[string]string {
	out := make(map[string]string, len(specs))
	for _, spec := range specs {
		out[spec.Code] = spec.Category
	}
	return out
}

// DiagnosticCodeSpecs returns the sorted canonical diagnostic code registry.
func DiagnosticCodeSpecs() []DiagnosticCodeSpec {
	specs := allDiagnosticCodeSpecs()
	slices.SortFunc(specs, func(a, b DiagnosticCodeSpec) int {
		return cmp.Compare(a.Code, b.Code)
	})
	return specs
}

// DiagnosticCodes returns all registered deterministic diagnostic codes.
func DiagnosticCodes() []string {
	specs := allDiagnosticCodeSpecs()
	codes := make([]string, 0, len(specs))
	for _, spec := range specs {
		codes = append(codes, spec.Code)
	}
	slices.Sort(codes)
	return codes
}

// IsDiagnosticCode reports whether code belongs to the canonical registry.
func IsDiagnosticCode(code string) bool {
	_, ok := DiagnosticCodeCategory(code)
	return ok
}

// DiagnosticCodeCategory returns the canonical category for code.
func DiagnosticCodeCategory(code string) (string, bool) {
	category, ok := diagnosticCodeCategoryMap[strings.TrimSpace(code)]
	return category, ok
}

// IsDiagnosticSeverity reports whether severity belongs to the closed set.
func IsDiagnosticSeverity(severity string) bool {
	_, ok := diagnosticSeveritySet[strings.TrimSpace(severity)]
	return ok
}

// IsDiagnosticFreshness reports whether freshness belongs to the closed set.
func IsDiagnosticFreshness(freshness string) bool {
	_, ok := diagnosticFreshnessSet[strings.TrimSpace(freshness)]
	return ok
}

// IsDiagnosticCategory reports whether category belongs to the closed set.
func IsDiagnosticCategory(category string) bool {
	_, ok := diagnosticCategorySet[strings.TrimSpace(category)]
	return ok
}

// ValidateDiagnosticItem checks the public contract without mutating it.
func ValidateDiagnosticItem(item DiagnosticItem) error {
	var errs []error
	if strings.TrimSpace(item.ID) == "" {
		errs = append(errs, errors.New("id is required"))
	}
	if category, ok := DiagnosticCodeCategory(item.Code); !ok {
		errs = append(errs, fmt.Errorf("unknown diagnostic code %q", item.Code))
	} else if strings.TrimSpace(item.Category) != category {
		errs = append(errs, fmt.Errorf(
			"diagnostic code %q category = %q, want %q",
			item.Code,
			item.Category,
			category,
		))
	}
	if !IsDiagnosticSeverity(item.Severity) {
		errs = append(errs, fmt.Errorf("unknown diagnostic severity %q", item.Severity))
	}
	if !IsDiagnosticCategory(item.Category) {
		errs = append(errs, fmt.Errorf("unknown diagnostic category %q", item.Category))
	}
	if !IsDiagnosticFreshness(item.DataFreshness) {
		errs = append(errs, fmt.Errorf("unknown diagnostic freshness %q", item.DataFreshness))
	}
	if strings.TrimSpace(item.Title) == "" {
		errs = append(errs, errors.New("title is required"))
	}
	if strings.TrimSpace(item.Message) == "" {
		errs = append(errs, errors.New("message is required"))
	}
	return errors.Join(errs...)
}

// ValidateDiagnosticRegistry checks duplicate codes and unknown categories.
func ValidateDiagnosticRegistry() error {
	specs := allDiagnosticCodeSpecs()
	seen := make(map[string]struct{}, len(specs))
	var errs []error
	for _, spec := range specs {
		code := strings.TrimSpace(spec.Code)
		switch code {
		case "":
			errs = append(errs, errors.New("diagnostic code is empty"))
		default:
			if _, exists := seen[code]; exists {
				errs = append(errs, fmt.Errorf("duplicate diagnostic code %q", code))
			}
		}
		seen[code] = struct{}{}
		if !IsDiagnosticCategory(spec.Category) {
			errs = append(errs, fmt.Errorf("diagnostic code %q has unknown category %q", code, spec.Category))
		}
	}
	return errors.Join(errs...)
}
