package spec

import (
	"encoding/json/jsontext"
	"reflect"

	"github.com/compozy/compozy/internal/agentimport"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/importer"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/extensioninput"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/session"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/getkin/kin-openapi/openapi3"
)

const (
	schemaStabilityExperimental = "experimental"
	schemaStabilityExtensionKey = "x-stability"
)

var schemaCustomizers = map[reflect.Type]func(*openapi3.Schema){
	reflect.TypeFor[providerproxy.ConnectRequest](): func(schema *openapi3.Schema) {
		customizeClosedObjectSchema(schema)
		for _, field := range []string{"client_key", "management_key"} {
			schema.Properties[field].Value.WriteOnly = true
		}
	},
	reflect.TypeFor[providerproxy.Patch](): customizeClosedObjectSchema,
	reflect.TypeFor[providerproxy.Status](): func(schema *openapi3.Schema) {
		setStringEnum(
			schema.Properties["state"].Value,
			[]string{
				providerproxy.StateOff,
				providerproxy.StateChecking,
				providerproxy.StateConnected,
				providerproxy.StateUnreachable,
				providerproxy.StateClientKeyRefused,
				providerproxy.StateManagementKeyRefused,
				providerproxy.StateUpdateRequired,
			},
		)
	},
	reflect.TypeFor[providerproxy.RecheckStatus](): func(schema *openapi3.Schema) {
		setStringEnum(
			schema.Properties["reason"].Value,
			[]string{
				providerproxy.RecheckReasonEndpointUnavailable,
				providerproxy.RecheckReasonManagementKeyMissing,
				providerproxy.RecheckReasonManagementKeyRefused,
			},
		)
	},
	reflect.TypeFor[providerproxy.ProviderStatus](): func(schema *openapi3.Schema) {
		setStringEnum(
			schema.Properties["active_route"].Value,
			[]string{
				providerproxy.ActiveRouteProxy,
				providerproxy.RouteDirect,
				providerproxy.ActiveRouteCustomCommand,
			},
		)
		setStringEnum(
			schema.Properties["route"].Value,
			[]string{providerproxy.RouteAutomatic, providerproxy.RouteDirect},
		)
	},
	reflect.TypeFor[providerproxy.Pool](): func(schema *openapi3.Schema) {
		setStringEnum(
			schema.Properties["state"].Value,
			[]string{
				string(providerproxy.Open),
				string(providerproxy.Waiting),
				string(providerproxy.NoAccount),
				string(providerproxy.Unknown),
			},
		)
	},
	reflect.TypeFor[contract.SessionQuotaWaitPayload](): func(schema *openapi3.Schema) {
		setStringEnum(
			schema.Properties["state"].Value,
			[]string{
				string(session.QuotaWaitStateWaiting),
				string(session.QuotaWaitStateResumeOff),
				string(session.QuotaWaitStateContinuing),
				string(session.QuotaWaitStateAttemptsEnded),
			},
		)
	},
	reflect.TypeFor[contract.SuspiciousContentReleaseRequest](): func(schema *openapi3.Schema) {
		customizeClosedObjectSchema(schema)
		setStringEnum(schema.Properties["decision"].Value, []string{"release", "dismiss"})
	},
	reflect.TypeFor[contract.SuspiciousContentItem](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["state"].Value, []string{"held", "released", "dismissed"})
	},
	reflect.TypeFor[contract.SessionMessagePayload](): func(schema *openapi3.Schema) {
		schema.Properties["id"].Value.Pattern = "^rcpt_[0-9a-f]{32}$"
		setStringEnum(schema.Properties["kind"].Value, []string{"message", "answer", "file"})
	},
	reflect.TypeFor[contract.ClientPerformanceRequest](): clientPerformanceSchema,
	reflect.TypeFor[contract.ClientTimingSample]():       clientTimingSchema,
	reflect.TypeFor[contract.DesktopProcessSample]():     desktopProcessSchema,
	reflect.TypeFor[contract.ApproveSessionRequest](): func(schema *openapi3.Schema) {
		setStringEnum(
			schema.Properties["decision"].Value,
			[]string{"allow-once", "allow-session", "allow-always", "reject-once", "reject-always"},
		)
	},
	reflect.TypeFor[contract.StopSessionRequest](): func(schema *openapi3.Schema) {
		schema.Properties["wait"].Value.Nullable = false
	},
	reflect.TypeFor[browser.OpenRequest](): func(schema *openapi3.Schema) {
		schema.Properties["background"].Value.Description = "For an operator in the desktop app, " +
			"save the tab as dormant until the operator selects it. Other runtimes and callers ignore this field."
		schema.Properties["opener_tab_id"].Value.Description = "ID of the source tab. It must be open in the same Browser."
	},
	reflect.TypeFor[browser.ActResult](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["leave"].Value, []string{"continued", "repeat_action"})
	},
	reflect.TypeFor[browser.NavigateRequest](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["direction"].Value, []string{"", "back", "forward", "stop"})
	},
	reflect.TypeFor[browser.TabLoadError](): func(schema *openapi3.Schema) {
		code := schema.Properties["code"].Value
		setStringEnum(code, browser.NavigationErrorCodes())
		code.Description = "Both browser runtimes report the same network codes. " +
			"A headless page whose renderer stopped reports renderer_crashed. Reload it. " +
			"Other failures use load_failed."
	},
	reflect.TypeFor[browser.TabSnapshot](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["runtime_reason"].Value, browserRuntimeReasons)
		cause := schema.Properties["attach_cause"].Value
		setStringEnum(cause, []string{browser.AttachCauseOpen})
		cause.Description = "Only a new desktop tab that the operator opens reports open while the guest attaches."
	},
	reflect.TypeFor[browser.LoginImportSummary](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["state"].Value, importer.StateValues())
	},
	reflect.TypeFor[importer.LoginImportStatus](): func(schema *openapi3.Schema) {
		schema.Description = "An agent gets only supported, enabled and state."
		setStringEnum(schema.Properties["unsupported_reason"].Value, []string{
			string(browser.ErrorCodeUnsupportedPlatform), string(browser.ErrorCodeLoginImportUnprotected),
			string(browser.ErrorCodeLoginImportCustomBrowser), string(browser.ErrorCodeLoginImportUnsignedDaemon),
		})
	},
	reflect.TypeFor[importer.LoginImportRequest](): func(schema *openapi3.Schema) {
		sites := schema.Properties["sites"].Value
		sites.Nullable = true
		sites.Description = "Null imports every site. A list replaces the current login of these sites."
		schema.Properties["keep_in_sync"].Value.Description = "Null keeps the current choice."
	},
	reflect.TypeFor[browser.DownloadInfo](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["state"].Value, browserDownloadStates)
	},
	reflect.TypeFor[agentimport.PreviewItem](): func(schema *openapi3.Schema) {
		setStringEnum(
			schema.Properties[specKindKey].Value,
			[]string{
				agentimport.KindInstructions,
				agentimport.KindNote,
				agentimport.KindRoutine,
				agentimport.KindSkill,
				agentimport.KindHeartbeat,
				agentimport.KindExcluded,
			},
		)
		setStringEnum(schema.Properties["reason"].Value, []string{
			agentimport.ReasonIncluded,
			agentimport.ReasonSecret,
			agentimport.ReasonSuspicious,
			agentimport.ReasonCritical,
			agentimport.ReasonMemoryLimit,
			agentimport.ReasonUnsupportedSchedule,
			agentimport.ReasonScript,
			agentimport.ReasonChained,
			agentimport.ReasonBundled,
			agentimport.ReasonPermissions,
			agentimport.ReasonChannels,
			agentimport.ReasonCredentials,
			agentimport.ReasonHistory,
			agentimport.ReasonSettings,
			agentimport.ReasonUnsupported,
			agentimport.ReasonTooLarge,
			agentimport.ReasonExisting,
			agentimport.ReasonScheduleChanged,
		})
	},
	reflect.TypeFor[contract.AgentImportSources](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["unreadable"].Value.Items.Value, agentImportProducts)
	},
	reflect.TypeFor[agentimport.Candidate](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["product"].Value, agentImportProducts)
	},
	reflect.TypeFor[contract.AgentInstanceCheckRequest](): func(schema *openapi3.Schema) {
		customizeClosedObjectSchema(schema)
		setStringEnum(schema.Properties["mode"].Value, []string{"run", "dry_run", "read_preview"})
		schema.Properties["mode"].Value.Description = "The default is run. " +
			"Only read_preview accepts instruction and required_reads."
	},
	reflect.TypeFor[contract.AgentInstanceCheckResponse](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["state"].Value, []string{specRunningKey})
	},
	reflect.TypeFor[contract.AgentInstanceOccurrenceResponse](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["state"].Value, []string{specRunningKey, "finished"})
		customizeReadStatusSchema(schema)
	},
	reflect.TypeFor[contract.AgentInstanceReportPayload]():  customizeReadStatusSchema,
	reflect.TypeFor[contract.AgentInstanceCheckInPayload](): customizeReadStatusSchema,
	reflect.TypeFor[contract.TriageRemediation](): func(schema *openapi3.Schema) {
		setStringEnum(schema.Properties["code"].Value, []string{"triage_unsupported", "triage_config_unavailable"})
	},
	reflect.TypeFor[contract.AgentInstanceMonthlyBudgetInput](): customizeAgentInstanceDailyBudgetInputSchema,
	reflect.TypeFor[contract.AgentInstanceDailyBudgetInput]():   customizeAgentInstanceDailyBudgetInputSchema,
	reflect.TypeFor[contract.PromptOriginMeta]():                customizePromptOriginSchema,
	reflect.TypeFor[contract.PromptStreamChunk](): func(schema *openapi3.Schema) {
		schema.WithAnyAdditionalProperties()
	},
	reflect.TypeFor[contract.SessionCompactionContextAfterPayload](): func(schema *openapi3.Schema) {
		schema.Extensions = map[string]any{schemaStabilityExtensionKey: schemaStabilityExperimental}
		schema.Description = "Experimental: first occupancy observation after this compaction's first terminal snapshot " +
			"and before the next compaction's first terminal boundary; " +
			"counter-only events and later corrections do not change it. Omitted until observed."
	},
	reflect.TypeFor[contract.SessionContextClearedByPayload](): func(schema *openapi3.Schema) {
		schema.Extensions = map[string]any{schemaStabilityExtensionKey: schemaStabilityExperimental}
		schema.Description = "Experimental: compaction id and first terminal snapshot sequence that cleared occupancy. " +
			"Present only while context is unknown awaiting a later occupancy observation."
	},
	reflect.TypeFor[contract.ResolveToolApprovalRequest](): func(schema *openapi3.Schema) {
		customizeClosedObjectSchema(schema)
		schema.Properties["decision"] = &openapi3.SchemaRef{
			Value: openapi3.NewStringSchema().WithEnum("approved", "denied"),
		}
	},
	reflect.TypeFor[extensioninput.Value]():                customizeExtensionInputValueSchema,
	reflect.TypeFor[contract.InstallExtensionRequest]():    customizeExtensionInstallRequestSchema,
	reflect.TypeFor[contract.ExtensionDependencyConsent](): customizeExtensionDependencyConsentSchema,
	reflect.TypeFor[contract.UpdateExtensionRequest]():     customizeExtensionUpdateRequestSchema,
	reflect.TypeFor[contract.UpdateExtensionsRequest]():    customizeExtensionUpdateRequestSchema,
	reflect.TypeFor[binaryResponse](): func(schema *openapi3.Schema) {
		*schema = *openapi3.NewStringSchema()
		schema.Format = schemaFormatBinary
	},
	reflect.TypeFor[contract.TerminalSequence](): func(schema *openapi3.Schema) {
		*schema = *openapi3.NewStringSchema()
		schema.Pattern = terminalpkg.DecimalUint64Pattern
		maxLength := terminalpkg.DecimalUint64MaxLength
		schema.MaxLength = &maxLength
	},
	reflect.TypeFor[dsl.Graph]():        customizeLoopGraphSchema,
	reflect.TypeFor[dsl.Contract]():     customizeLoopContractSchema,
	reflect.TypeFor[dsl.StopWhenSpec](): customizeStopWhenSpecSchema,
	reflect.TypeFor[dsl.EffectSpec](): func(schema *openapi3.Schema) {
		*schema = *loopEffectSchema()
	},
	reflect.TypeFor[dsl.EvalErrorPolicy](): func(schema *openapi3.Schema) {
		*schema = *openapi3.NewStringSchema().WithEnum(
			string(dsl.EvalErrorFail),
			string(dsl.EvalErrorExit),
		)
	},
	reflect.TypeFor[contract.LoopEffectSpec](): func(schema *openapi3.Schema) {
		*schema = *loopEffectSchema()
	},
	reflect.TypeFor[contract.LoopRunEventPayload]():                  customizeLoopRunEventPayloadSchema,
	reflect.TypeFor[contract.LoopRunTerminal]():                      customizeLoopRunTerminalSchema,
	reflect.TypeFor[contract.LoopContract]():                         customizeLoopContractSchema,
	reflect.TypeFor[contract.LoopGenerationStartedRunEventPayload](): customizeLoopGenerationStartedRunEventPayloadSchema,
	reflect.TypeFor[contract.LoopGateVerdictRunEventPayload]():       customizeLoopGateVerdictRunEventPayloadSchema,
	reflect.TypeFor[contract.WindowManagerRevision](): func(schema *openapi3.Schema) {
		*schema = *openapi3.NewIntegerSchema().
			WithMin(0).
			WithMax(float64(contract.WindowManagerMaxSafeRevision))
	},
	reflect.TypeFor[contract.WindowManagerSnapshotFrame](): func(schema *openapi3.Schema) {
		customizeWindowManagerFrameSchema(schema, contract.WindowManagerFrameSnapshot)
	},
	reflect.TypeFor[contract.WindowManagerEventFrame](): func(schema *openapi3.Schema) {
		customizeWindowManagerFrameSchema(schema, contract.WindowManagerFrameEvent)
	},
	reflect.TypeFor[contract.WindowManagerClientFrame](): func(schema *openapi3.Schema) {
		customizeWindowManagerFrameSchema(schema, contract.WindowManagerFrameClient)
	},
	reflect.TypeFor[contract.WindowManagerErrorFrame](): func(schema *openapi3.Schema) {
		customizeWindowManagerFrameSchema(schema, contract.WindowManagerFrameError)
	},
	reflect.TypeFor[contract.WindowManagerHeartbeatFrame](): func(schema *openapi3.Schema) {
		customizeWindowManagerFrameSchema(schema, contract.WindowManagerFrameHeartbeat)
	},
	reflect.TypeFor[contract.WindowManagerLayoutNode]():                customizeClosedObjectSchema,
	reflect.TypeFor[contract.UpdateSettingsWindowManagerRequest]():     customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsWindowManagerResponse]():          customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsWindowManagerConfigPayload]():     customizeSettingsWindowManagerConfigSchema,
	reflect.TypeFor[contract.SettingsWindowManagerGapsPayload]():       customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsWindowManagerCommandPayload]():    customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsWindowManagerDefaultPayload]():    customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsWindowManagerDiagnosticPayload](): customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsWindowManagerMutationError]():     customizeClosedObjectSchema,
	reflect.TypeFor[contract.UpdateSettingsCmdPaletteRequest]():        customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsCmdPaletteResponse]():             customizeClosedObjectSchema,
	reflect.TypeFor[windowmanager.ShortcutBinding](): func(schema *openapi3.Schema) {
		*schema = openapi3.Schema{Nullable: schema.Nullable, OneOf: openapi3.SchemaRefs{
			{Value: openapi3.NewStringSchema()},
			{Value: openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema())},
		}}
	},
	reflect.TypeFor[windowmanager.WorkspaceConfig]():           customizeWindowManagerConfigSchema,
	reflect.TypeFor[contract.WindowManagerMigrationRequest]():  customizeWindowManagerMigrationRequestSchema,
	reflect.TypeFor[windowmanager.MigrationStatus]():           customizeWindowManagerMigrationStatusSchema,
	reflect.TypeFor[contract.UpdateSettingsAttentionRequest](): customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsAttentionResponse]():      customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsAttentionPayload]():       customizeClosedObjectSchema,
	reflect.TypeFor[contract.UpdateSettingsShellRequest]():     customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsShellResponse]():          customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsShellPayload]():           customizeClosedObjectSchema,
	reflect.TypeFor[contract.OptionalStringList](): func(schema *openapi3.Schema) {
		*schema = *openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema())
		schema.Nullable = true
	},
	reflect.TypeFor[contract.UpdateSettingsSkillsRequest]():    customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsSkillsOverridePayload]():  customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsShellSessionsPayload]():   customizeClosedObjectSchema,
	reflect.TypeFor[contract.SettingsShellAppearancePayload](): customizeSettingsShellAppearanceSchema,
	reflect.TypeFor[contract.SettingsUpdateApplyRequest]():     customizeSettingsUpdateApplyRequestSchema,
	reflect.TypeFor[contract.SettingsUpdateApplyResponse]():    customizeSettingsUpdateApplyResponseSchema,
	reflect.TypeFor[contract.SettingsMCPAuthExchangeRequest](): customizeSettingsMCPAuthExchangeRequestSchema,
	reflect.TypeFor[contract.AttachSessionRequest]():           customizeAttachSessionRequestSchema,
	reflect.TypeFor[contract.AgentMCPServerInput]():            customizeAgentMCPServerInputSchema,
	reflect.TypeFor[contract.AgentPayload]():                   customizeAgentAppearanceSchema,
	reflect.TypeFor[contract.SessionAgentChoice]():             customizeAgentAppearanceSchema,
	reflect.TypeFor[contract.MobileAgentOption]():              customizeAgentAppearanceSchema,
	reflect.TypeFor[contract.AgentInstancePayload]():           customizeAgentAppearanceSchema,
	reflect.TypeFor[contract.CreateAgentPayload]():             customizeCreateAgentPayloadSchema,
	reflect.TypeFor[contract.DuplicateAgentRequest]():          customizeDuplicateAgentRequestSchema,
	reflect.TypeFor[contract.DuplicateAgentOverrides]():        customizeDuplicateAgentOverridesSchema,
	reflect.TypeFor[contract.AgentSpawnRequest]():              customizeAgentSpawnRequestSchema,
	reflect.TypeFor[contract.AgentNotifyRequest]():             customizeAgentNotifyRequestSchema,
	reflect.TypeFor[contract.CreateSessionRequest]():           customizeCreateSessionRequestSchema,
	reflect.TypeFor[contract.CreateWorkspaceRequest]():         customizeWorkspaceAgentNameSchema,
	reflect.TypeFor[contract.UpdateWorkspaceRequest]():         customizeWorkspaceAgentNameSchema,
	reflect.TypeFor[contract.CreateJobRequest]():               customizeJobAgentNameSchema,
	reflect.TypeFor[contract.CreateTriggerRequest]():           customizeTriggerAgentNameSchema,
	reflect.TypeFor[contract.SettingsDefaultsPayload]():        customizeSettingsDefaultsSchema,
	reflect.TypeFor[contract.SettingsRoleConfigPayload]():      customizeSettingsRoleSchema,
	reflect.TypeFor[contract.SettingsGeneralConfigPayload]():   customizeSettingsGeneralConfigSchema,
	reflect.TypeFor[contract.ForkSessionWorktreeRequest]():     customizeClosedObjectSchema,
	reflect.TypeFor[contract.NewSessionWorktreeRequest]():      customizeClosedObjectSchema,
	reflect.TypeFor[contract.SchedulerDrainRequest]():          customizeSchedulerDrainRequestSchema,

	reflect.TypeFor[contract.SettingsObservabilityConfigPayload]():     customizeSettingsObservabilityConfigSchema,
	reflect.TypeFor[contract.SettingsObservabilityTranscriptPayload](): customizeSettingsObservabilityTranscriptSchema,
	reflect.TypeFor[jsontext.Value](): func(schema *openapi3.Schema) {
		*schema = *openapi3.NewObjectSchema()
	},
	rawMessageType: func(schema *openapi3.Schema) {
		*schema = *openapi3.NewSchema()
	},
}

func customizeClosedObjectSchema(schema *openapi3.Schema) {
	if schema != nil {
		schema.WithoutAdditionalProperties()
	}
}

func customizeSettingsShellAppearanceSchema(schema *openapi3.Schema) {
	customizeClosedObjectSchema(schema)
	if schema == nil {
		return
	}
	maxLength := uint64(compozyconfig.ShellFontFamilyMaxLen)
	for _, property := range []string{"ui_font", "mono_font"} {
		if ref := schema.Properties[property]; ref != nil && ref.Value != nil {
			ref.Value.MaxLength = &maxLength
		}
	}
}

func customizeSchedulerDrainRequestSchema(schema *openapi3.Schema) {
	if schema == nil || schema.Properties == nil {
		return
	}
	timeoutSeconds := schema.Properties["timeout_seconds"]
	if timeoutSeconds == nil || timeoutSeconds.Value == nil {
		return
	}
	timeoutSeconds.Value.
		WithMin(0).
		WithMax(float64(contract.SchedulerDrainTimeoutMaxSeconds))
}

func customizeReadStatusSchema(schema *openapi3.Schema) {
	setStringEnum(schema.Properties["read_status"].Value, []string{"ok", "incomplete_read", "skipped", "failed"})
}

var agentImportProducts = []string{"hermes", "openclaw", "openbot"}
