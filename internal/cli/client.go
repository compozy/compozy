package cli

import (
	"context"
	"encoding/json"
	"io"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	clientErrorKey   = "error"
	clientMessageKey = "message"
	clientResultKey  = "result"
	cliOutcomeKey    = "outcome"
	cliStatusFailed  = "failed"
)

const (
	baseURL                        = "http://unix"
	defaultUnixSocketClientTimeout = compozyconfig.DefaultClientRequestTimeout
	defaultUserAgentName           = "compozy-cli"
)

// DaemonClient is the CLI transport surface for talking to the CompozyOS daemon over UDS.
type DaemonClient interface {
	PermissionRollup(context.Context, PermissionRollupQuery) (contract.PermissionRollupResponse, error)
	Status(ctx context.Context) (StatusRecord, error)
	ObserveOverview(ctx context.Context, query ObserveOverviewQuery) (contract.ObserveOverviewResponse, error)
	Doctor(ctx context.Context, query DoctorQuery) (DoctorRecord, error)
	DaemonStatus(ctx context.Context) (DaemonStatus, error)
	GetDrainStatus(ctx context.Context) (DrainStatusRecord, error)
	Drain(ctx context.Context, owner string) (DrainStatusRecord, error)
	Undrain(ctx context.Context, owner string) (DrainStatusRecord, error)
	TriggerSettingsRestart(ctx context.Context) (SettingsRestartActionRecord, error)
	GetSettingsRestartStatus(ctx context.Context, operationID string) (SettingsRestartStatusRecord, error)
	CreateSupportBundle(ctx context.Context, request CreateSupportBundleRequest) (SupportBundleOperationRecord, error)
	GetSupportBundle(ctx context.Context, operationID string) (SupportBundleOperationRecord, error)
	DownloadSupportBundle(ctx context.Context, operationID string, dst io.Writer) error
	GetSettingsUpdate(ctx context.Context) (SettingsUpdateRecord, error)
	UpdateSettingsSkills(ctx context.Context, request UpdateSettingsSkillsRequest) (SettingsMutationRecord, error)
	UpdateSettingsAttention(
		ctx context.Context,
		request UpdateSettingsAttentionRequest,
	) (SettingsMutationRecord, error)
	UpdateSettingsShell(
		ctx context.Context,
		request UpdateSettingsShellRequest,
	) (SettingsMutationRecord, error)
	UpdateSettingsProviderUsage(
		ctx context.Context,
		request UpdateSettingsProviderUsageRequest,
		collectionProfile string,
	) (SettingsMutationRecord, error)
	UpdateSettingsProviderAdapters(
		ctx context.Context,
		request UpdateSettingsProviderAdaptersRequest,
	) (SettingsMutationRecord, error)
	ReloadSettings(ctx context.Context) (SettingsMutationRecord, error)
	ListSettingsApplyRecords(ctx context.Context, query SettingsApplyHistoryQuery) (SettingsApplyHistoryRecord, error)
	GetOnboardingStatus(ctx context.Context) (contract.OnboardingStatusResponse, error)
	CompleteOnboarding(ctx context.Context) (contract.OnboardingStatusResponse, error)
	ResetOnboarding(ctx context.Context) (contract.OnboardingStatusResponse, error)
	ListProviders(ctx context.Context) (contract.ProviderListResponse, error)
	ProbeProviderAuth(ctx context.Context, providerID string) (contract.ProviderAuthProbeResponse, error)
	ProviderModelClient
	ListVaultSecrets(ctx context.Context, query VaultListQuery) ([]VaultRecord, error)
	GetVaultSecret(ctx context.Context, ref string) (VaultRecord, error)
	PutVaultSecret(ctx context.Context, request PutVaultSecretRequest) (VaultRecord, error)
	DeleteVaultSecret(ctx context.Context, ref string) error
	extensionClientAPI
	MarketplaceClient
	MCPSettingsClient
	sessionClientAPI
	CreateWorkspace(ctx context.Context, request WorkspaceCreateRequest) (WorkspaceRecord, error)
	ListWorkspaces(ctx context.Context) ([]WorkspaceRecord, error)
	ListArchivedWorkspaces(ctx context.Context) ([]WorkspaceRecord, error)
	SetWorkspaceArchived(ctx context.Context, ref string, archived bool) (WorkspaceRecord, error)
	workspaceLookupClient
	GetWorkspace(ctx context.Context, ref string) (WorkspaceDetailRecord, error)
	UpdateWorkspace(ctx context.Context, ref string, request WorkspaceUpdateRequest) (WorkspaceRecord, error)
	DeleteWorkspace(ctx context.Context, ref string) error
	worktreeClientAPI
	ListAgents(ctx context.Context, query AgentQuery) ([]AgentRecord, error)
	GetAgent(ctx context.Context, name string, query AgentQuery) (AgentRecord, error)
	CreateAgent(ctx context.Context, request contract.CreateAgentRequest) (AgentRecord, error)
	UpdateAgent(ctx context.Context, name string, request contract.UpdateAgentRequest) (AgentRecord, error)
	DeleteAgent(ctx context.Context, name string, workspace string) (contract.DeleteAgentResponse, error)
	DuplicateAgent(ctx context.Context, name string, request contract.DuplicateAgentRequest) (AgentRecord, error)
	RolesClient
	AgentMemory(ctx context.Context, name string, query AgentQuery, operation string, body any) (json.RawMessage, error)
	GetAgentSoul(ctx context.Context, name string, query AgentQuery) (AgentSoulRecord, error)
	ValidateAgentSoul(ctx context.Context, name string, request AgentSoulValidateRequest) (AgentSoulRecord, error)
	PutAgentSoul(ctx context.Context, name string, request AgentSoulPutRequest) (AgentSoulMutationRecord, error)
	DeleteAgentSoul(ctx context.Context, name string, request AgentSoulDeleteRequest) (AgentSoulMutationRecord, error)
	ListAgentSoulHistory(
		ctx context.Context,
		name string,
		request AgentSoulHistoryRequest,
	) (AgentSoulHistoryRecord, error)
	RollbackAgentSoul(
		ctx context.Context,
		name string,
		request AgentSoulRollbackRequest,
	) (AgentSoulMutationRecord, error)
	GetAgentHeartbeat(
		ctx context.Context,
		name string,
		query AgentQuery,
	) (AgentHeartbeatRecord, error)
	ValidateAgentHeartbeat(
		ctx context.Context,
		name string,
		request AgentHeartbeatValidateRequest,
	) (AgentHeartbeatRecord, error)
	PutAgentHeartbeat(
		ctx context.Context,
		name string,
		request AgentHeartbeatPutRequest,
	) (AgentHeartbeatMutationRecord, error)
	DeleteAgentHeartbeat(
		ctx context.Context,
		name string,
		request AgentHeartbeatDeleteRequest,
	) (AgentHeartbeatMutationRecord, error)
	ListAgentHeartbeatHistory(
		ctx context.Context,
		name string,
		request AgentHeartbeatHistoryRequest,
	) (AgentHeartbeatHistoryRecord, error)
	RollbackAgentHeartbeat(
		ctx context.Context,
		name string,
		request AgentHeartbeatRollbackRequest,
	) (AgentHeartbeatMutationRecord, error)
	GetAgentHeartbeatStatus(
		ctx context.Context,
		name string,
		request AgentHeartbeatStatusRequest,
	) (AgentHeartbeatStatusRecord, error)
	WakeAgentHeartbeat(
		ctx context.Context,
		name string,
		request AgentHeartbeatWakeRequest,
	) (AgentHeartbeatWakeDecisionRecord, error)
	ListResources(ctx context.Context, query ResourceListQuery) ([]ResourceRecord, error)
	GetResource(ctx context.Context, kind string, id string) (ResourceRecord, error)
	PutResource(ctx context.Context, kind string, id string, request ResourcePutRequest) (ResourceRecord, error)
	DeleteResource(ctx context.Context, kind string, id string, request ResourceDeleteRequest) error
	ListSkills(ctx context.Context, query SkillQuery) ([]SkillRecord, error)
	GetSkill(ctx context.Context, name string, query SkillQuery) (SkillRecord, error)
	GetSkillContent(ctx context.Context, name string, query SkillQuery) (string, error)
	GetSkillShadows(ctx context.Context, name string, query SkillQuery) (SkillShadowsRecord, error)
	EnableSkill(ctx context.Context, name string, query SkillQuery) (SkillActionRecord, error)
	DisableSkill(ctx context.Context, name string, query SkillQuery) (SkillActionRecord, error)
	ToolClient
	HookCatalog(ctx context.Context, query HookCatalogQuery) ([]HookCatalogRecord, error)
	HookRuns(ctx context.Context, workspaceRef string, query HookRunsQuery) ([]HookRunRecord, error)
	HookEvents(ctx context.Context, query HookEventsQuery) ([]HookEventRecord, error)
	ListLogs(ctx context.Context, query LogsListQuery) ([]LogEventRecord, error)
	StreamLogs(ctx context.Context, query LogsListQuery, lastEventID string, handler SSEHandler) error
	automationClientAPI
	SchedulerStatus(ctx context.Context) (SchedulerStatusRecord, error)
	PauseScheduler(ctx context.Context, request SchedulerPauseRequest) (SchedulerStatusRecord, error)
	ResumeScheduler(ctx context.Context, request SchedulerResumeRequest) (SchedulerStatusRecord, error)
	DrainScheduler(ctx context.Context, request SchedulerDrainRequest) (SchedulerDrainRecord, error)
	AgentMe(ctx context.Context, credentials agentidentity.Credentials) (AgentMeRecord, error)
	AgentContext(ctx context.Context, credentials agentidentity.Credentials) (AgentContextRecord, error)
	AgentNotify(
		ctx context.Context,
		request AgentNotifyRequest,
		credentials agentidentity.Credentials,
	) (AgentNotifyRecord, error)
	AgentSpawn(
		ctx context.Context,
		request AgentSpawnRequest,
		credentials agentidentity.Credentials,
	) (AgentSpawnRecord, error)
}
