package core_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	automationmodel "github.com/compozy/compozy/internal/automation/model"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/extensionmcp"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

type stubSettingsService struct {
	settingspkg.ProjectDeclarationService
	CheckMCPServerFn     func(context.Context, settingspkg.MCPAuthTargetRequest) (settingspkg.MCPServerItem, error)
	SetMCPApprovalFn     func(context.Context, settingspkg.MCPAuthTargetRequest, string, bool) (store.MCPApproval, error)
	GetSectionFn         func(context.Context, settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error)
	UpdateSectionFn      func(context.Context, settingspkg.SectionUpdateRequest) (settingspkg.MutationResult, error)
	ApplySectionFn       func(context.Context, settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error)
	ListCollectionFn     func(context.Context, settingspkg.CollectionRequest) (settingspkg.CollectionEnvelope, error)
	PutCollectionItemFn  func(context.Context, settingspkg.CollectionItemPutRequest) (settingspkg.MutationResult, error)
	ApplyCollectionFn    func(context.Context, settingspkg.CollectionItemPutRequest) (settingspkg.ApplyResult, error)
	ApplyModelCurationFn func(context.Context, settingspkg.ProviderModelCurationRequest) (settingspkg.ProviderModelCurationResult, error)
	GetMCPAuthStatusFn   func(context.Context, settingspkg.MCPAuthTargetRequest) (mcpauth.Status, error)
	BeginMCPAuthFn       func(context.Context, settingspkg.MCPAuthBeginRequest) (mcpauth.BeginResult, error)
	ExchangeMCPAuthFn    func(context.Context, settingspkg.MCPAuthExchangeRequest) (mcpauth.Status, error)
	CompleteMCPAuthFn    func(context.Context, string) (mcpauth.Status, error)
	LogoutMCPAuthFn      func(context.Context, settingspkg.MCPAuthTargetRequest) (mcpauth.Status, error)
	DeleteItemFn         func(context.Context, settingspkg.CollectionItemDeleteRequest) (settingspkg.MutationResult, error)
	ApplyDeleteFn        func(context.Context, settingspkg.CollectionItemDeleteRequest) (settingspkg.ApplyResult, error)
	ReloadFn             func(context.Context) (settingspkg.ApplyResult, error)
	SetProviderEnabledFn func(context.Context, string, bool) (settingspkg.ProviderItem, settingspkg.ApplyResult, error)
	ListApplyRecordsFn   func(context.Context, settingspkg.ApplyRecordFilter) ([]settingspkg.ApplyRecord, error)
	PendingRestartFn     func(context.Context) (bool, error)

	LastGetSectionRequest     settingspkg.SectionRequest
	LastUpdateSectionRequest  settingspkg.SectionUpdateRequest
	LastListCollectionRequest settingspkg.CollectionRequest
	LastPutCollectionRequest  settingspkg.CollectionItemPutRequest
	LastModelCurationRequest  settingspkg.ProviderModelCurationRequest
	LastMCPAuthStatus         settingspkg.MCPAuthTargetRequest
	LastMCPAuthBegin          settingspkg.MCPAuthBeginRequest
	LastMCPAuthExchange       settingspkg.MCPAuthExchangeRequest
	LastMCPAuthCallback       string
	LastMCPAuthLogout         settingspkg.MCPAuthTargetRequest
	LastDeleteRequest         settingspkg.CollectionItemDeleteRequest
	LastApplyRecordFilter     settingspkg.ApplyRecordFilter

	GetSectionCalls         int
	UpdateSectionCalls      int
	ApplySectionCalls       int
	ListCollectionCalls     int
	PutCollectionItemCalls  int
	ApplyCollectionCalls    int
	ApplyModelCurationCalls int
	GetMCPAuthStatusCalls   int
	BeginMCPAuthCalls       int
	ExchangeMCPAuthCalls    int
	CompleteMCPAuthCalls    int
	LogoutMCPAuthCalls      int
	DeleteItemCalls         int
	ApplyDeleteCalls        int
	ReloadCalls             int
	ListApplyRecordsCalls   int
}

func (s *stubSettingsService) GetSection(
	ctx context.Context,
	req settingspkg.SectionRequest,
) (settingspkg.SectionEnvelope, error) {
	s.GetSectionCalls++
	s.LastGetSectionRequest = req
	if s.GetSectionFn != nil {
		return s.GetSectionFn(ctx, req)
	}
	if req.Section == settingspkg.SectionSkills {
		return settingspkg.SectionEnvelope{
			Section: req.Section, Scope: req.Scope, WorkspaceID: req.WorkspaceID,
			ProfileName: req.ProfileName, AgentName: req.AgentName,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser, settingspkg.ScopeProfile,
				settingspkg.ScopeWorkspace, settingspkg.ScopeAgent},
			Skills: &settingspkg.SkillsSection{Config: compozyconfig.SkillsConfig{}},
		}, nil
	}
	return settingspkg.SectionEnvelope{}, nil
}

func (s *stubSettingsService) UpdateSection(
	ctx context.Context,
	req settingspkg.SectionUpdateRequest,
) (settingspkg.MutationResult, error) {
	s.UpdateSectionCalls++
	s.LastUpdateSectionRequest = req
	if s.UpdateSectionFn != nil {
		return s.UpdateSectionFn(ctx, req)
	}
	return settingspkg.MutationResult{}, nil
}

func (s *stubSettingsService) ApplySection(
	ctx context.Context,
	req settingspkg.SectionUpdateRequest,
) (settingspkg.ApplyResult, error) {
	s.ApplySectionCalls++
	s.LastUpdateSectionRequest = req
	if s.ApplySectionFn != nil {
		return s.ApplySectionFn(ctx, req)
	}
	if s.UpdateSectionFn != nil {
		result, err := s.UpdateSectionFn(ctx, req)
		if err != nil {
			return settingspkg.ApplyResult{}, err
		}
		return applyResultFromMutation(result), nil
	}
	return defaultApplyResult(req.Section), nil
}

func (s *stubSettingsService) ListCollection(
	ctx context.Context,
	req settingspkg.CollectionRequest,
) (settingspkg.CollectionEnvelope, error) {
	s.ListCollectionCalls++
	s.LastListCollectionRequest = req
	if s.ListCollectionFn != nil {
		return s.ListCollectionFn(ctx, req)
	}
	return settingspkg.CollectionEnvelope{}, nil
}

func (s *stubSettingsService) PutCollectionItem(
	ctx context.Context,
	req settingspkg.CollectionItemPutRequest,
) (settingspkg.MutationResult, error) {
	s.PutCollectionItemCalls++
	s.LastPutCollectionRequest = req
	if s.PutCollectionItemFn != nil {
		return s.PutCollectionItemFn(ctx, req)
	}
	return settingspkg.MutationResult{}, nil
}

func (s *stubSettingsService) ApplyCollectionItem(
	ctx context.Context,
	req settingspkg.CollectionItemPutRequest,
) (settingspkg.ApplyResult, error) {
	s.ApplyCollectionCalls++
	s.LastPutCollectionRequest = req
	if s.ApplyCollectionFn != nil {
		return s.ApplyCollectionFn(ctx, req)
	}
	if s.PutCollectionItemFn != nil {
		result, err := s.PutCollectionItemFn(ctx, req)
		if err != nil {
			return settingspkg.ApplyResult{}, err
		}
		return applyResultFromMutation(result), nil
	}
	return defaultApplyResult(settingspkg.SectionName(req.Collection)), nil
}

func (s *stubSettingsService) ApplyProviderModelCuration(
	ctx context.Context,
	req settingspkg.ProviderModelCurationRequest,
) (settingspkg.ProviderModelCurationResult, error) {
	s.ApplyModelCurationCalls++
	s.LastModelCurationRequest = req
	if s.ApplyModelCurationFn != nil {
		return s.ApplyModelCurationFn(ctx, req)
	}
	return settingspkg.ProviderModelCurationResult{}, nil
}

func (s *stubSettingsService) GetMCPAuthStatus(
	ctx context.Context,
	req settingspkg.MCPAuthTargetRequest,
) (mcpauth.Status, error) {
	s.GetMCPAuthStatusCalls++
	s.LastMCPAuthStatus = req
	if s.GetMCPAuthStatusFn != nil {
		return s.GetMCPAuthStatusFn(ctx, req)
	}
	return mcpauth.Status{}, nil
}

func (s *stubSettingsService) BeginMCPAuth(
	ctx context.Context,
	req settingspkg.MCPAuthBeginRequest,
) (mcpauth.BeginResult, error) {
	s.BeginMCPAuthCalls++
	s.LastMCPAuthBegin = req
	if s.BeginMCPAuthFn != nil {
		return s.BeginMCPAuthFn(ctx, req)
	}
	return mcpauth.BeginResult{}, nil
}

func (s *stubSettingsService) ExchangeMCPAuth(
	ctx context.Context,
	req settingspkg.MCPAuthExchangeRequest,
) (mcpauth.Status, error) {
	s.ExchangeMCPAuthCalls++
	s.LastMCPAuthExchange = req
	if s.ExchangeMCPAuthFn != nil {
		return s.ExchangeMCPAuthFn(ctx, req)
	}
	return mcpauth.Status{}, nil
}

func (s *stubSettingsService) CompleteMCPAuthCallback(
	ctx context.Context,
	callbackURL string,
) (mcpauth.Status, error) {
	s.CompleteMCPAuthCalls++
	s.LastMCPAuthCallback = callbackURL
	if s.CompleteMCPAuthFn != nil {
		return s.CompleteMCPAuthFn(ctx, callbackURL)
	}
	return mcpauth.Status{}, nil
}

func (s *stubSettingsService) LogoutMCPAuth(
	ctx context.Context,
	req settingspkg.MCPAuthTargetRequest,
) (mcpauth.Status, error) {
	s.LogoutMCPAuthCalls++
	s.LastMCPAuthLogout = req
	if s.LogoutMCPAuthFn != nil {
		return s.LogoutMCPAuthFn(ctx, req)
	}
	return mcpauth.Status{}, nil
}

func (s *stubSettingsService) DeleteCollectionItem(
	ctx context.Context,
	req settingspkg.CollectionItemDeleteRequest,
) (settingspkg.MutationResult, error) {
	s.DeleteItemCalls++
	s.LastDeleteRequest = req
	if s.DeleteItemFn != nil {
		return s.DeleteItemFn(ctx, req)
	}
	return settingspkg.MutationResult{}, nil
}

func (s *stubSettingsService) ApplyCollectionDelete(
	ctx context.Context,
	req settingspkg.CollectionItemDeleteRequest,
) (settingspkg.ApplyResult, error) {
	s.ApplyDeleteCalls++
	s.LastDeleteRequest = req
	if s.ApplyDeleteFn != nil {
		return s.ApplyDeleteFn(ctx, req)
	}
	if s.DeleteItemFn != nil {
		result, err := s.DeleteItemFn(ctx, req)
		if err != nil {
			return settingspkg.ApplyResult{}, err
		}
		return applyResultFromMutation(result), nil
	}
	return defaultApplyResult(settingspkg.SectionName(req.Collection)), nil
}

func (s *stubSettingsService) SetProviderEnabled(
	ctx context.Context,
	name string,
	enabled bool,
) (settingspkg.ProviderItem, settingspkg.ApplyResult, error) {
	if s.SetProviderEnabledFn == nil {
		return settingspkg.ProviderItem{Name: name, Enabled: enabled}, defaultApplyResult(""), nil
	}
	return s.SetProviderEnabledFn(ctx, name, enabled)
}

func (s *stubSettingsService) Reload(ctx context.Context) (settingspkg.ApplyResult, error) {
	s.ReloadCalls++
	if s.ReloadFn != nil {
		return s.ReloadFn(ctx)
	}
	return defaultApplyResult(""), nil
}

func (s *stubSettingsService) ListApplyRecords(
	ctx context.Context,
	filter settingspkg.ApplyRecordFilter,
) ([]settingspkg.ApplyRecord, error) {
	s.ListApplyRecordsCalls++
	s.LastApplyRecordFilter = filter
	if s.ListApplyRecordsFn != nil {
		return s.ListApplyRecordsFn(ctx, filter)
	}
	return nil, nil
}

func (s *stubSettingsService) HasPendingConfigRestart(ctx context.Context) (bool, error) {
	if s.PendingRestartFn != nil {
		return s.PendingRestartFn(ctx)
	}
	return false, nil
}

func defaultApplyResult(section settingspkg.SectionName) settingspkg.ApplyResult {
	return settingspkg.ApplyResult{
		Section:    section,
		Scope:      settingspkg.ScopeUser,
		Applied:    true,
		NextAction: "none",
		Record: settingspkg.ApplyRecord{
			ID:         "cfgapp-test",
			ActiveHash: "sha256:test",
			Generation: 1,
			DiffClass:  "live",
			Status:     "applied",
			Lifecycle:  "live",
			NextAction: "none",
			CreatedAt:  time.Unix(1, 0).UTC(),
			UpdatedAt:  time.Unix(1, 0).UTC(),
		},
	}
}

func applyResultFromMutation(result settingspkg.MutationResult) settingspkg.ApplyResult {
	configLifecycle := result.Lifecycle
	if configLifecycle == "" {
		configLifecycle = lifecycle.Live
		if result.RestartRequired {
			configLifecycle = lifecycle.RestartRequired
		}
	}
	diffClass := result.DiffClass
	if diffClass == "" {
		diffClass = lifecycle.DiffClass(configLifecycle)
	}
	status := lifecycle.StatusApplied
	if !result.Applied {
		status = lifecycle.StatusBlocked
	}
	nextAction := lifecycle.NextActionForLifecycle(configLifecycle, status)
	return settingspkg.ApplyResult{
		Section:         result.Section,
		Scope:           result.Scope,
		WriteTarget:     result.WriteTarget,
		WorkspaceID:     result.WorkspaceID,
		AgentName:       result.AgentName,
		Applied:         result.Applied,
		NextAction:      nextAction,
		RestartRequired: result.RestartRequired,
		RestartScope:    result.RestartScope,
		Warnings:        append([]string(nil), result.Warnings...),
		Record: settingspkg.ApplyRecord{
			ID:         "cfgapp-test",
			ActiveHash: "sha256:test",
			Generation: 1,
			DiffClass:  diffClass,
			Status:     status,
			Lifecycle:  configLifecycle,
			NextAction: nextAction,
			CreatedAt:  time.Unix(1, 0).UTC(),
			UpdatedAt:  time.Unix(1, 0).UTC(),
		},
	}
}

type stubSettingsRestartController struct {
	RequestFn       func(context.Context) (core.SettingsRestartOperation, error)
	StatusFn        func(context.Context, string) (core.SettingsRestartOperation, error)
	LastOperationID string
	RequestCalls    int
	StatusCalls     int
}

func (s *stubSettingsRestartController) RequestRestart(
	ctx context.Context,
) (core.SettingsRestartOperation, error) {
	s.RequestCalls++
	if s.RequestFn != nil {
		return s.RequestFn(ctx)
	}
	return core.SettingsRestartOperation{}, nil
}

type stubSettingsUpdateController struct {
	CheckFn     func(context.Context) (compozyupdate.MultiState, error)
	GetFn       func(context.Context) (compozyupdate.MultiState, error)
	ApplyFn     func(context.Context, []compozyupdate.Target) (core.SettingsUpdateApply, error)
	CancelFn    func(context.Context) (core.SettingsUpdateCancel, error)
	RestartInfo *contract.RuntimeRestartPayload
	GetCalls    int
	ApplyCalls  int
	CancelCalls int
}

func (s *stubSettingsUpdateController) RuntimeRestartStatus(context.Context) *contract.RuntimeRestartPayload {
	return s.RestartInfo
}

func (s *stubSettingsUpdateController) CheckUpdate(ctx context.Context) (compozyupdate.MultiState, error) {
	if s.CheckFn != nil {
		return s.CheckFn(ctx)
	}
	return compozyupdate.MultiState{}, nil
}

func (s *stubSettingsUpdateController) GetUpdate(ctx context.Context) (compozyupdate.MultiState, error) {
	s.GetCalls++
	if s.GetFn != nil {
		return s.GetFn(ctx)
	}
	return compozyupdate.MultiState{}, nil
}

func (s *stubSettingsUpdateController) ApplyUpdate(
	ctx context.Context,
	targets []compozyupdate.Target,
) (core.SettingsUpdateApply, error) {
	s.ApplyCalls++
	if s.ApplyFn != nil {
		return s.ApplyFn(ctx, targets)
	}
	return core.SettingsUpdateApply{}, nil
}

func (s *stubSettingsUpdateController) CancelUpdate(ctx context.Context) (core.SettingsUpdateCancel, error) {
	s.CancelCalls++
	if s.CancelFn != nil {
		return s.CancelFn(ctx)
	}
	return core.SettingsUpdateCancel{}, nil
}

func (s *stubSettingsRestartController) GetRestartOperation(
	ctx context.Context,
	operationID string,
) (core.SettingsRestartOperation, error) {
	s.StatusCalls++
	s.LastOperationID = operationID
	if s.StatusFn != nil {
		return s.StatusFn(ctx, operationID)
	}
	return core.SettingsRestartOperation{}, nil
}

type settingsHandlerFixture struct {
	Handlers   *core.BaseHandlers
	Engine     *gin.Engine
	HomePaths  compozyconfig.HomePaths
	StreamDone chan struct{}
	Service    *stubSettingsService
	Restart    *stubSettingsRestartController
	Update     *stubSettingsUpdateController
}

func newSettingsHandlerFixture(
	t *testing.T,
	transport string,
	settingsService *stubSettingsService,
	restartController *stubSettingsRestartController,
) settingsHandlerFixture {
	t.Helper()

	gin.SetMode(gin.TestMode)
	homePaths := testutil.NewTestHomePaths(t)
	cfg := compozyconfig.DefaultWithHome(homePaths)
	cfg.HTTP.Host = "127.0.0.1"
	cfg.HTTP.Port = 2123
	cfg.Daemon.Socket = "/tmp/settings-api-core.sock"
	streamDone := make(chan struct{})

	if settingsService == nil {
		settingsService = &stubSettingsService{}
	}
	if restartController == nil {
		restartController = &stubSettingsRestartController{}
	}
	updateController := &stubSettingsUpdateController{}

	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
		TransportName:      transport,
		MaskInternalErrors: false,
		Settings:           settingsService,
		SettingsRestart:    restartController,
		SettingsUpdate:     updateController,
		HomePaths:          homePaths,
		Config:             cfg,
		Logger:             testutil.DiscardLogger(),
		Now: func() time.Time {
			return time.Date(2026, 4, 17, 18, 45, 0, 0, time.UTC)
		},
		PollInterval: 5 * time.Millisecond,
		StreamDone:   streamDone,
	})

	engine := gin.New()
	engine.Use(gin.Recovery())
	registerSettingsRoutes(engine, handlers)

	return settingsHandlerFixture{
		Handlers:   handlers,
		Engine:     engine,
		HomePaths:  homePaths,
		StreamDone: streamDone,
		Service:    settingsService,
		Restart:    restartController,
		Update:     updateController,
	}
}

func registerSettingsRoutes(engine *gin.Engine, handlers *core.BaseHandlers) {
	settings := engine.Group("/api/settings")
	settings.GET("/project-declarations", handlers.ListProjectDeclarations)
	settings.PUT("/project-declarations/:id/approval", handlers.ChangeProjectDeclarationApproval)
	settings.DELETE("/project-declarations/:id/approval", handlers.ChangeProjectDeclarationApproval)
	settings.PUT("/mcp-servers/:name/approval", handlers.PutSettingsMCPApproval)
	settings.DELETE("/mcp-servers/:name/approval", handlers.DeleteSettingsMCPApproval)
	settings.GET("/shell", handlers.GetSettingsShell)
	settings.PATCH("/shell", handlers.UpdateSettingsShell)
	settings.GET("/apply", handlers.ListSettingsApplyRecords)
	settings.POST("/reload", handlers.ReloadSettings)
	settings.GET("/general", handlers.GetSettingsGeneral)
	settings.GET("/update", handlers.GetSettingsUpdate)
	settings.POST("/update/check", handlers.CheckSettingsUpdate)
	settings.POST("/update/apply", handlers.ApplySettingsUpdate)
	settings.POST("/update/cancel", handlers.CancelSettingsUpdate)
	settings.PATCH("/general", handlers.UpdateSettingsGeneral)
	settings.GET("/persona", handlers.GetSettingsPersona)
	settings.PATCH("/persona", handlers.UpdateSettingsPersona)
	settings.GET("/marketplace", handlers.GetSettingsMarketplace)
	settings.PATCH("/marketplace", handlers.UpdateSettingsMarketplace)
	settings.GET("/roles", handlers.GetSettingsRoles)
	settings.PATCH("/roles", handlers.UpdateSettingsRoles)
	settings.GET("/skills", handlers.GetSettingsSkills)
	settings.PATCH("/skills", handlers.UpdateSettingsSkills)
	settings.GET("/always-on", handlers.GetSettingsAlwaysOn)
	settings.GET("/automation", handlers.GetSettingsAutomation)
	settings.PATCH("/always-on", handlers.UpdateSettingsAlwaysOn)
	settings.PATCH("/automation", handlers.UpdateSettingsAutomation)

	settings.GET("/window-manager", handlers.GetSettingsWindowManager)
	settings.PATCH("/window-manager", handlers.UpdateSettingsWindowManager)
	settings.GET("/cmd-palette", handlers.GetSettingsCmdPalette)
	settings.PATCH("/cmd-palette", handlers.UpdateSettingsCmdPalette)
	settings.GET("/attention", handlers.GetSettingsAttention)
	settings.PATCH("/attention", handlers.UpdateSettingsAttention)
	settings.GET("/observability", handlers.GetSettingsObservability)
	settings.PATCH("/observability", handlers.UpdateSettingsObservability)
	settings.GET("/hooks-extensions", handlers.GetSettingsHooksExtensions)
	settings.PATCH("/hooks-extensions", handlers.UpdateSettingsHooksExtensions)
	settings.GET("/providers", handlers.ListSettingsProviders)
	settings.GET("/providers/:name", handlers.GetSettingsProvider)
	settings.PUT("/providers/:name", handlers.PutSettingsProvider)
	settings.DELETE("/providers/:name", handlers.DeleteSettingsProvider)
	settings.PATCH("/providers/:name/enabled", handlers.SetSettingsProviderEnabled)
	settings.GET("/mcp-servers", handlers.ListSettingsMCPServers)
	settings.GET("/mcp-servers/:name", handlers.GetSettingsMCPServer)
	settings.GET("/mcp-servers/:name/auth/status", handlers.GetSettingsMCPAuthStatus)
	settings.POST("/mcp-servers/:name/auth/begin", handlers.BeginSettingsMCPAuth)
	settings.POST("/mcp-servers/:name/auth/exchange", handlers.ExchangeSettingsMCPAuth)
	settings.POST("/mcp-servers/:name/auth/logout", handlers.LogoutSettingsMCPAuth)
	settings.PUT("/mcp-servers/:name", handlers.PutSettingsMCPServer)
	settings.DELETE("/mcp-servers/:name", handlers.DeleteSettingsMCPServer)

	settings.GET("/hooks", handlers.ListSettingsHooks)
	settings.PUT("/hooks/:name", handlers.PutSettingsHook)
	settings.DELETE("/hooks/:name", handlers.DeleteSettingsHook)
	settings.POST("/actions/restart", handlers.TriggerSettingsRestart)
	settings.GET("/actions/restart/:operation_id", handlers.GetSettingsRestartStatus)
	settings.GET("/observability/log-tail", handlers.StreamSettingsObservabilityLogTail)
	engine.GET("/api/mcp/oauth/callback", handlers.CompleteSettingsMCPAuthCallback)
}

func TestSettingsMCPAuthHandlersKeepSecretsOutOfResponses(t *testing.T) {
	t.Parallel()
	t.Run("Should return one checked item using the exact auth target selectors", func(t *testing.T) {
		t.Parallel()
		calls := 0
		svc := &stubSettingsService{
			CheckMCPServerFn: func(_ context.Context, req settingspkg.MCPAuthTargetRequest) (settingspkg.MCPServerItem, error) {
				calls++
				if req.Name != "docs" || req.Owner != "extension:docs" || req.Scope != settingspkg.ScopeProfile ||
					req.ProfileName != "work" ||
					req.WorkspaceID != "ws-one" {
					t.Fatalf("target = %+v", req)
				}
				return settingspkg.MCPServerItem{
					Name:             "docs",
					Owner:            req.Owner,
					DefinitionSource: "/project/mcp.json",
					RuntimeStatus: &settingspkg.MCPServerRuntimeStatus{
						State:     settingspkg.MCPServerRuntimeStateReady,
						ToolCount: 2,
					},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "http", svc, nil)
		fixture.Engine.POST("/api/settings/mcp-servers/:name/check", fixture.Handlers.CheckSettingsMCPServer)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/api/settings/mcp-servers/docs/check?scope=profile&workspace_id=ws-one&profile=work&owner=extension:docs",
			nil,
		)
		var item contract.SettingsMCPServerItemPayload
		if err := json.Unmarshal(response.Body.Bytes(), &item); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || item.DefinitionSource != "/project/mcp.json" ||
			item.RuntimeStatus == nil ||
			item.RuntimeStatus.ToolCount != 2 {
			t.Fatalf("response = %d %+v", response.Code, item)
		}
		response = performRequest(t, fixture.Engine, http.MethodPost, "/api/settings/mcp-servers/docs/check", nil)
		if response.Code != http.StatusBadRequest || calls != 1 || !strings.Contains(response.Body.String(), "scope") {
			t.Fatalf("missing scope = %d %s, calls=%d", response.Code, response.Body.String(), calls)
		}
	})

	t.Run("Should keep OAuth secrets out of handler responses", func(t *testing.T) {
		t.Parallel()

		expiresAt := time.Date(2026, 7, 13, 16, 5, 0, 0, time.UTC)
		service := &stubSettingsService{
			GetMCPAuthStatusFn: func(
				_ context.Context,
				req settingspkg.MCPAuthTargetRequest,
			) (mcpauth.Status, error) {
				if req.Name != "linear" {
					t.Fatalf("GetMCPAuthStatus target = %#v, want linear", req)
				}
				if req.Owner == "extension:linear" {
					status := confirmedWorkspaceMCPAuthStatus(expiresAt)
					status.Owner = req.Owner
					return status, nil
				}
				if req.Scope == settingspkg.ScopeProfile {
					if req.ProfileName != "marketing" || req.WorkspaceID != "" {
						t.Fatalf("GetMCPAuthStatus profile target = %#v", req)
					}
					status := confirmedWorkspaceMCPAuthStatus(expiresAt)
					status.Scope = mcpauth.ScopeProfile
					status.WorkspaceID = "marketing"
					return status, nil
				}
				if req.Scope == settingspkg.ScopeWorkspace && req.WorkspaceID == "workspace-b" {
					// workspace-b inherits the user declaration's credential.
					status := confirmedWorkspaceMCPAuthStatus(expiresAt)
					status.Scope, status.WorkspaceID, status.Inherited = mcpauth.ScopeUser, "", true
					return status, nil
				}
				if req.Scope != settingspkg.ScopeWorkspace || req.WorkspaceID != "workspace-a" {
					t.Fatalf("GetMCPAuthStatus workspace target = %#v", req)
				}
				return confirmedWorkspaceMCPAuthStatus(expiresAt), nil
			},
			BeginMCPAuthFn: func(
				_ context.Context,
				req settingspkg.MCPAuthBeginRequest,
			) (mcpauth.BeginResult, error) {
				if req.Scope != settingspkg.ScopeWorkspace || req.WorkspaceID != "workspace-a" || req.Name != "linear" {
					t.Fatalf("BeginMCPAuth request = %#v", req)
				}
				if req.CallbackURL != "http://127.0.0.1:2123/api/mcp/oauth/callback" {
					t.Fatalf("BeginMCPAuth callback URL = %q", req.CallbackURL)
				}
				return mcpauth.BeginResult{
					AuthorizationURL: "https://auth.example/authorize?state=public-state",
					State:            "public-state",
					ExpiresAt:        expiresAt,
					CallbackURL:      req.CallbackURL,
					ManualSupported:  true,
				}, nil
			},
			ExchangeMCPAuthFn: func(
				_ context.Context,
				req settingspkg.MCPAuthExchangeRequest,
			) (mcpauth.Status, error) {
				if req.Scope != settingspkg.ScopeWorkspace || req.WorkspaceID != "workspace-a" || req.Name != "linear" {
					t.Fatalf("ExchangeMCPAuth target = %#v", req.MCPAuthTargetRequest)
				}
				if req.RedirectURL != "http://127.0.0.1:2123/api/mcp/oauth/callback?code=sensitive-one-time-code&state=public-state" {
					t.Fatalf("ExchangeMCPAuth input classification is incorrect")
				}
				return confirmedWorkspaceMCPAuthStatus(expiresAt), nil
			},
			LogoutMCPAuthFn: func(
				_ context.Context,
				req settingspkg.MCPAuthTargetRequest,
			) (mcpauth.Status, error) {
				if req.Scope != settingspkg.ScopeWorkspace || req.WorkspaceID != "workspace-a" || req.Name != "linear" {
					t.Fatalf("LogoutMCPAuth target = %#v", req)
				}
				status := confirmedWorkspaceMCPAuthStatus(expiresAt)
				status.Status = mcpauth.StatusNeedsLogin
				status.TokenPresent = false
				return status, nil
			},
			CompleteMCPAuthFn: func(_ context.Context, callbackURL string) (mcpauth.Status, error) {
				if !strings.Contains(callbackURL, "code=sensitive-callback-code") ||
					!strings.Contains(callbackURL, "state=public-state") {
					t.Fatalf("CompleteMCPAuthCallback URL = %q", callbackURL)
				}
				return confirmedWorkspaceMCPAuthStatus(expiresAt), nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		targetPath := "/api/settings/mcp-servers/linear/auth/"
		query := "?scope=workspace&workspace_id=workspace-a"

		statusResponse := performRequest(t, fixture.Engine, http.MethodGet, targetPath+"status"+query, nil)
		if statusResponse.Code != http.StatusOK {
			t.Fatalf(
				"status response = %d, want %d; body=%s",
				statusResponse.Code,
				http.StatusOK,
				statusResponse.Body.String(),
			)
		}
		var statusPayload contract.SettingsMCPAuthStatusPayload
		decodeJSON(t, statusResponse.Body.Bytes(), &statusPayload)
		// Invariant: redacted status exposes the normalized definition owner.
		// Owner: HTTP/UDS contract mapping; canonical suite: settings_test.go.
		if statusPayload.Scope != "workspace" || statusPayload.WorkspaceID != "workspace-a" ||
			statusPayload.ServerName != "linear" || statusPayload.Owner != "manual" || !statusPayload.TokenPresent {
			t.Fatalf("status payload = %#v, want redacted workspace auth state", statusPayload)
		}
		if service.ListCollectionCalls != 0 {
			t.Fatalf("GetSettingsMCPAuthStatus triggered collection listing %d times", service.ListCollectionCalls)
		}
		// Invariant: an inherited credential is labeled on the wire; an owned one omits the marker.
		if strings.Contains(statusResponse.Body.String(), `"inherited"`) {
			t.Fatalf("owned status body = %s, want no inherited marker", statusResponse.Body.String())
		}
		inheritedResponse := performRequest(t, fixture.Engine, http.MethodGet,
			targetPath+"status?scope=workspace&workspace_id=workspace-b", nil)
		if inheritedResponse.Code != http.StatusOK ||
			!strings.Contains(inheritedResponse.Body.String(), `"inherited":true`) {
			t.Fatalf("inherited status = %d %s, want inherited true", inheritedResponse.Code,
				inheritedResponse.Body.String())
		}
		ownedResponse := performRequest(t, fixture.Engine, http.MethodGet,
			targetPath+"status"+query+"&owner=extension%3Alinear", nil)
		if ownedResponse.Code != http.StatusOK {
			t.Fatalf("owner-qualified status failed: %s", ownedResponse.Body.String())
		}
		var ownedPayload contract.SettingsMCPAuthStatusPayload
		decodeJSON(t, ownedResponse.Body.Bytes(), &ownedPayload)
		if ownedPayload.Owner != "extension:linear" {
			t.Fatalf("request/response lost its extension owner: %#v", ownedPayload)
		}

		profileStatusResponse := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/api/settings/mcp-servers/linear/auth/status?scope=profile&profile=marketing",
			nil,
		)
		if profileStatusResponse.Code != http.StatusOK {
			t.Fatalf(
				"profile status response = %d, want %d; body=%s",
				profileStatusResponse.Code,
				http.StatusOK,
				profileStatusResponse.Body.String(),
			)
		}
		var profileStatusPayload contract.SettingsMCPAuthStatusPayload
		decodeJSON(t, profileStatusResponse.Body.Bytes(), &profileStatusPayload)
		if profileStatusPayload.Scope != "profile" || profileStatusPayload.Profile != "marketing" ||
			profileStatusPayload.WorkspaceID != "" {
			t.Fatalf("profile status payload = %#v, want profile owner without workspace id", profileStatusPayload)
		}

		begin := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			targetPath+"begin"+query,
			[]byte(`{"mode":"automatic"}`),
		)
		if begin.Code != http.StatusOK {
			t.Fatalf("begin status = %d, want %d; body=%s", begin.Code, http.StatusOK, begin.Body.String())
		}
		var beginPayload contract.SettingsMCPAuthBeginResponse
		decodeJSON(t, begin.Body.Bytes(), &beginPayload)
		if beginPayload.State != "public-state" || !beginPayload.ManualSupported ||
			!beginPayload.ExpiresAt.Equal(expiresAt) {
			t.Fatalf("begin payload = %#v", beginPayload)
		}

		exchangeBody := []byte(
			`{"redirect_url":"http://127.0.0.1:2123/api/mcp/oauth/callback` +
				`?code=sensitive-one-time-code&state=public-state"}`,
		)
		exchange := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			targetPath+"exchange"+query,
			exchangeBody,
		)
		if exchange.Code != http.StatusOK {
			t.Fatalf("exchange status = %d, want %d; body=%s", exchange.Code, http.StatusOK, exchange.Body.String())
		}
		if strings.Contains(exchange.Body.String(), "sensitive-one-time-code") {
			t.Fatalf("exchange response leaked authorization code: %s", exchange.Body.String())
		}
		var exchangePayload contract.SettingsMCPAuthStatusPayload
		decodeJSON(t, exchange.Body.Bytes(), &exchangePayload)
		if exchangePayload.Scope != "workspace" || exchangePayload.WorkspaceID != "workspace-a" ||
			!exchangePayload.TokenPresent {
			t.Fatalf("exchange payload = %#v", exchangePayload)
		}

		logout := performRequest(t, fixture.Engine, http.MethodPost, targetPath+"logout"+query, nil)
		if logout.Code != http.StatusOK {
			t.Fatalf("logout status = %d, want %d; body=%s", logout.Code, http.StatusOK, logout.Body.String())
		}
		var logoutPayload contract.SettingsMCPAuthStatusPayload
		decodeJSON(t, logout.Body.Bytes(), &logoutPayload)
		if logoutPayload.ServerName != "linear" ||
			logoutPayload.Scope != "workspace" ||
			logoutPayload.WorkspaceID != "workspace-a" ||
			logoutPayload.Status != string(mcpauth.StatusNeedsLogin) ||
			logoutPayload.TokenPresent {
			t.Fatalf("logout payload = %#v, want redacted needs-login workspace status", logoutPayload)
		}
		if strings.Contains(logout.Body.String(), "sensitive") {
			t.Fatalf("logout response leaked secret material: %s", logout.Body.String())
		}

		callback := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/api/mcp/oauth/callback?code=sensitive-callback-code&state=public-state",
			nil,
		)
		if callback.Code != http.StatusOK {
			t.Fatalf("callback status = %d, want %d; body=%s", callback.Code, http.StatusOK, callback.Body.String())
		}
		if strings.Contains(callback.Body.String(), "sensitive-callback-code") ||
			strings.Contains(callback.Body.String(), "public-state") {
			t.Fatalf("callback response leaked inbound OAuth material: %s", callback.Body.String())
		}
		if contentType := callback.Header().Get("Content-Type"); contentType != "text/html; charset=utf-8" {
			t.Fatalf("callback Content-Type = %q, want HTML", contentType)
		}
		policy := callback.Header().Get("Content-Security-Policy")
		if !strings.HasPrefix(policy, "default-src 'none'") {
			t.Fatalf("callback Content-Security-Policy = %q, want locked-down policy", policy)
		}
		for _, expected := range []string{
			"<title>linear is connected · CompozyOS</title>",
			`<h1 class="cb__title">linear is connected</h1>`,
			"You can close this tab.",
		} {
			if !strings.Contains(callback.Body.String(), expected) {
				t.Fatalf("callback success body missing %q", expected)
			}
		}
		service.CompleteMCPAuthFn = func(context.Context, string) (mcpauth.Status, error) {
			return mcpauth.Status{}, errors.New("provider rejected sensitive-failure-code")
		}
		var logs bytes.Buffer
		fixture.Handlers.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
		failedCallback := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/api/mcp/oauth/callback?code=sensitive-failure-code&state=public-state",
			nil,
		)
		if failedCallback.Code != http.StatusBadRequest {
			t.Fatalf(
				"failed callback status = %d, want %d; body=%s",
				failedCallback.Code,
				http.StatusBadRequest,
				failedCallback.Body.String(),
			)
		}
		if strings.Contains(failedCallback.Body.String(), "sensitive-failure-code") ||
			strings.Contains(failedCallback.Body.String(), "provider rejected") {
			t.Fatalf("callback failure reflected secret or internal error: %s", failedCallback.Body.String())
		}
		for _, expected := range []string{
			"<title>Sign-in didn’t finish · CompozyOS</title>",
			"reason: unclassified\nserver: unknown\nhttp_status: 400",
		} {
			if !strings.Contains(failedCallback.Body.String(), expected) {
				t.Fatalf("callback failure body missing %q", expected)
			}
		}
		if !strings.Contains(logs.String(), "MCP OAuth callback failed") {
			t.Fatalf("callback failure was not logged: %s", logs.String())
		}
		for _, secret := range []string{"sensitive-failure-code", "provider rejected", "public-state"} {
			if strings.Contains(logs.String(), secret) {
				t.Fatalf("callback failure log leaked %q: %s", secret, logs.String())
			}
		}
	})
}

func TestSettingsMCPAuthCallbackRendersOutcomePages(t *testing.T) {
	t.Parallel()

	linearTarget := mcpauth.Target{ServerName: "linear", Scope: mcpauth.ScopeWorkspace, WorkspaceID: "workspace-a"}
	afterTarget := func(err error) error {
		return &settingspkg.MCPAuthCallbackError{Target: linearTarget, Err: err}
	}
	tests := []struct {
		name       string
		query      string
		err        error
		wantStatus int
		want       []string
		absent     []string
	}{
		{
			name:       "Should name the server when the provider declined access",
			query:      "error=access_denied&state=public-state",
			err:        afterTarget(errors.New("mcp auth: OAuth callback reported an error")),
			wantStatus: http.StatusBadRequest,
			want:       []string{"linear didn’t grant access", `<p class="cb__code">access_denied</p>`},
			absent:     []string{"Technical details"},
		},
		{
			name:       "Should not reflect a provider error outside the OAuth error registry",
			query:      "error=%3Cscript%3Ealert(1)%3C/script%3E&state=public-state",
			err:        errors.New("mcp auth: OAuth callback reported an error"),
			wantStatus: http.StatusBadRequest,
			want:       []string{"Access wasn’t granted", `<p class="cb__code">provider_error</p>`},
			absent:     []string{"alert(1)"},
		},
		{
			name:       "Should not reflect an unregistered provider error that looks like an OAuth code",
			query:      "code=sensitive-callback-code&state=public-state&error=sensitive-callback-code",
			err:        fmt.Errorf("%w: %w", settingspkg.ErrValidation, mcpauth.ErrLoginSessionNotFound),
			wantStatus: http.StatusBadRequest,
			want:       []string{"Access wasn’t granted", `<p class="cb__code">provider_error</p>`},
		},
		{
			name:       "Should explain an expired sign-in link",
			query:      "code=sensitive-callback-code&state=public-state",
			err:        fmt.Errorf("%w: %w", settingspkg.ErrValidation, mcpauth.ErrLoginSessionExpired),
			wantStatus: http.StatusBadRequest,
			want: []string{
				"This sign-in link has expired",
				"Sign-in links last 5 minutes",
				"login_session_expired",
			},
		},
		{
			name:       "Should treat an already used sign-in link as expired",
			query:      "code=sensitive-callback-code&state=public-state",
			err:        fmt.Errorf("%w: %w", settingspkg.ErrValidation, mcpauth.ErrLoginSessionNotFound),
			wantStatus: http.StatusBadRequest,
			want:       []string{"This sign-in link has expired", "login_session_not_found"},
		},
		{
			name:       "Should explain a server definition that changed during sign-in",
			query:      "code=sensitive-callback-code&state=public-state",
			err:        afterTarget(fmt.Errorf("%w: %w", settingspkg.ErrValidation, mcpauth.ErrLoginSessionStale)),
			wantStatus: http.StatusBadRequest,
			want:       []string{"linear changed while you signed in", "login_session_stale"},
		},
		{
			name:       "Should report an unavailable runtime with HTTP 503",
			query:      "code=sensitive-callback-code&state=public-state",
			err:        fmt.Errorf("%w: MCP auth runtime is unavailable", settingspkg.ErrUnavailable),
			wantStatus: http.StatusServiceUnavailable,
			want:       []string{"CompozyOS couldn’t finish signing in", "settings_unavailable"},
		},
		{
			name:       "Should summarize an unclassified failure without its error text",
			query:      "code=sensitive-callback-code&state=public-state",
			err:        afterTarget(errors.New("token endpoint echoed sensitive-callback-code")),
			wantStatus: http.StatusBadRequest,
			want: []string{
				"Sign-in didn’t finish",
				"Technical details",
				"reason: unclassified\nserver: linear\nhttp_status: 400",
				"Copy details",
			},
			absent: []string{"token endpoint echoed"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			service := &stubSettingsService{
				CompleteMCPAuthFn: func(context.Context, string) (mcpauth.Status, error) {
					return mcpauth.Status{}, tt.err
				},
			}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			var logs bytes.Buffer
			fixture.Handlers.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
			response := performRequest(t, fixture.Engine, http.MethodGet, "/api/mcp/oauth/callback?"+tt.query, nil)
			if response.Code != tt.wantStatus {
				t.Fatalf("callback status = %d, want %d", response.Code, tt.wantStatus)
			}
			if policy := response.Header().
				Get("Content-Security-Policy"); !strings.Contains(
				policy,
				"script-src 'sha256-",
			) {
				t.Fatalf("callback Content-Security-Policy = %q, want hashed script source", policy)
			}
			body := response.Body.String()
			for _, expected := range tt.want {
				if !strings.Contains(body, expected) {
					t.Fatalf("callback body missing %q", expected)
				}
			}
			for _, unexpected := range append(tt.absent, "sensitive-callback-code", "public-state") {
				if strings.Contains(body, unexpected) {
					t.Fatalf("callback body reflected %q", unexpected)
				}
				if strings.Contains(logs.String(), unexpected) {
					t.Fatalf("callback log recorded %q: %s", unexpected, logs.String())
				}
			}
		})
	}

	t.Run("Should describe where a connected server applies and how it renews", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{
			CompleteMCPAuthFn: func(context.Context, string) (mcpauth.Status, error) {
				return mcpauth.Status{
					ServerName:   "linear",
					Scope:        mcpauth.ScopeUser,
					RemoteURL:    "https://mcp.linear.app/sse",
					Status:       mcpauth.StatusAuthenticated,
					TokenPresent: true,
					Refreshable:  true,
					Scopes:       []string{"read", "issues:create"},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(t, fixture.Engine, http.MethodGet, "/api/mcp/oauth/callback?code=c&state=s", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("callback status = %d, want %d", response.Code, http.StatusOK)
		}
		for _, expected := range []string{
			`<span class="cb__fact-mono">mcp.linear.app</span>`,
			"<dd>All projects</dd>",
			`<span class="cb__scope">issues:create</span>`,
			"<dd>Renews on its own</dd>",
			`href="compozyos://open/settings/mcp"`,
		} {
			if !strings.Contains(response.Body.String(), expected) {
				t.Fatalf("connected body missing %q", expected)
			}
		}
	})
}

func TestSettingsMCPAuthHandlersUseConfiguredRedirectURI(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		host         string
		mode         contract.SettingsMCPAuthBeginMode
		wantStatus   int
		wantCallback string
		wantCalls    int
		wantError    string
	}{
		{
			name:         "Should advertise the configured IPv6 loopback redirect URI",
			host:         "::1",
			mode:         contract.SettingsMCPAuthBeginModeAutomatic,
			wantStatus:   http.StatusOK,
			wantCallback: "http://[::1]:2123/api/mcp/oauth/callback",
			wantCalls:    1,
		},
		{
			name:         "Should use the configured redirect URI independently of the public listener",
			host:         "0.0.0.0",
			mode:         contract.SettingsMCPAuthBeginModeAutomatic,
			wantStatus:   http.StatusOK,
			wantCallback: "http://127.0.0.1:2123/api/mcp/oauth/callback",
			wantCalls:    1,
		},
		{
			name:         "Should allow manual authorization with the configured redirect URI",
			host:         "0.0.0.0",
			mode:         contract.SettingsMCPAuthBeginModeManual,
			wantStatus:   http.StatusOK,
			wantCallback: "http://127.0.0.1:2123/api/mcp/oauth/callback",
			wantCalls:    1,
		},
		{
			name:       "Should reject manual authorization without a configured redirect URI",
			host:       "0.0.0.0",
			mode:       contract.SettingsMCPAuthBeginModeManual,
			wantStatus: http.StatusServiceUnavailable,
			wantError:  "MCP OAuth redirect_uri is required",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubSettingsService{
				BeginMCPAuthFn: func(
					_ context.Context,
					req settingspkg.MCPAuthBeginRequest,
				) (mcpauth.BeginResult, error) {
					if req.CallbackURL != tc.wantCallback {
						t.Fatalf("BeginMCPAuth callback URL = %q, want %q", req.CallbackURL, tc.wantCallback)
					}
					return mcpauth.BeginResult{
						AuthorizationURL: "https://auth.example/authorize",
						State:            "state",
						ExpiresAt:        time.Date(2026, 7, 16, 21, 0, 0, 0, time.UTC),
						CallbackURL:      req.CallbackURL,
						ManualSupported:  true,
					}, nil
				},
			}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			fixture.Handlers.Config.HTTP.Host = tc.host
			fixture.Handlers.Config.MCP.OAuth.RedirectURI = tc.wantCallback

			response := performRequest(
				t,
				fixture.Engine,
				http.MethodPost,
				"/api/settings/mcp-servers/linear/auth/begin?scope=user",
				[]byte(`{"mode":"`+string(tc.mode)+`"}`),
			)
			if response.Code != tc.wantStatus {
				t.Fatalf("begin status = %d, want %d; body=%s", response.Code, tc.wantStatus, response.Body.String())
			}
			if tc.wantError != "" && !strings.Contains(response.Body.String(), tc.wantError) {
				t.Fatalf("begin error body = %s, want %q", response.Body.String(), tc.wantError)
			}
			if service.BeginMCPAuthCalls != tc.wantCalls {
				t.Fatalf("BeginMCPAuthCalls = %d, want %d", service.BeginMCPAuthCalls, tc.wantCalls)
			}
		})
	}
}

func TestSettingsMCPAuthHandlersRejectInvalidTargetsAndBodies(t *testing.T) {
	t.Parallel()

	service := &stubSettingsService{}
	fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
	tests := []struct {
		name string
		path string
		body []byte
	}{
		{
			name: "Should require an explicit scope",
			path: "/api/settings/mcp-servers/linear/auth/begin",
			body: []byte(`{"mode":"automatic"}`),
		},
		{
			name: "Should require a supported begin mode",
			path: "/api/settings/mcp-servers/linear/auth/begin?scope=user",
			body: []byte(`{"mode":"unspecified"}`),
		},
		{
			name: "Should reject the legacy code exchange field without echoing its value",
			path: "/api/settings/mcp-servers/linear/auth/exchange?scope=user",
			body: []byte(`{"code":"sensitive-code"}`),
		},
		{
			name: "Should reject unknown exchange fields without echoing their value",
			path: "/api/settings/mcp-servers/linear/auth/exchange?scope=user",
			body: []byte(
				`{"redirect_url":"http://127.0.0.1:2123/api/mcp/oauth/callback?code=sensitive-code","verifier":"sensitive-verifier"}`,
			),
		},
		{
			name: "Should reject scope escalation without explicit approval",
			path: "/api/settings/mcp-servers/linear/auth/begin?scope=user",
			body: []byte(`{"mode":"automatic","approved_scopes":["tools.write"]}`),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			response := performRequest(t, fixture.Engine, http.MethodPost, tc.path, tc.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusBadRequest, response.Body.String())
			}
			if strings.Contains(response.Body.String(), "sensitive-code") ||
				strings.Contains(response.Body.String(), "sensitive-verifier") {
				t.Fatalf("validation response leaked inbound material: %s", response.Body.String())
			}
		})
	}
	if service.BeginMCPAuthCalls != 0 || service.ExchangeMCPAuthCalls != 0 {
		t.Fatalf(
			"invalid requests reached service: begin=%d exchange=%d",
			service.BeginMCPAuthCalls,
			service.ExchangeMCPAuthCalls,
		)
	}
}

func confirmedWorkspaceMCPAuthStatus(expiresAt time.Time) mcpauth.Status {
	return mcpauth.Status{
		ServerName:   "linear",
		Scope:        mcpauth.ScopeWorkspace,
		WorkspaceID:  "workspace-a",
		Status:       mcpauth.StatusAuthenticated,
		TokenPresent: true,
		ExpiresAt:    &expiresAt,
	}
}

func TestStatusForSettingsError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "nil", err: nil, want: http.StatusOK},
		{
			name: "validation sentinel",
			err:  core.NewSettingsValidationError(errors.New("bad payload")),
			want: http.StatusBadRequest,
		},
		{
			name: "not found sentinel",
			err:  core.NewSettingsNotFoundError(errors.New("missing")),
			want: http.StatusNotFound,
		},
		{
			name: "conflict sentinel",
			err:  core.NewSettingsConflictError(errors.New("conflict")),
			want: http.StatusConflict,
		},
		{
			name: "forbidden sentinel",
			err:  core.NewSettingsForbiddenError(errors.New("forbidden")),
			want: http.StatusForbidden,
		},
		{name: "workspace missing", err: workspacepkg.ErrWorkspaceNotFound, want: http.StatusNotFound},
		{
			name: "settings conflict sentinel",
			err: fmt.Errorf(
				"%w: %s",
				settingspkg.ErrConflict,
				`settings: section "general" does not support workspace scope`,
			),
			want: http.StatusConflict,
		},
		{
			name: "settings validation sentinel",
			err: fmt.Errorf(
				"%w: %s",
				settingspkg.ErrValidation,
				"settings: decode automation settings request: bad json",
			),
			want: http.StatusBadRequest,
		},
		{
			name: "Should map settings unavailability to 503",
			err:  settingspkg.ErrUnavailable,
			want: http.StatusServiceUnavailable,
		},
		{
			name: "settings forbidden sentinel",
			err:  fmt.Errorf("%w: %s", settingspkg.ErrForbidden, "settings mutations are forbidden for this transport"),
			want: http.StatusForbidden,
		},
		{
			name: "Should map model catalog unavailability to 503",
			err:  fmt.Errorf("settings projection: %w", modelcatalog.ErrAllSourcesFailed),
			want: http.StatusServiceUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := core.StatusForSettingsError(tc.err); got != tc.want {
				t.Fatalf("StatusForSettingsError(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}

func TestGetSettingsUpdateReturnsCurrentSnapshot(t *testing.T) {
	t.Run("Should return the current update snapshot", func(t *testing.T) {
		t.Parallel()

		fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
		fixture.Update.GetFn = func(context.Context) (compozyupdate.MultiState, error) {
			return compozyupdate.MultiState{
				Aggregate: compozyupdate.StatusAvailable,
				Runtime: compozyupdate.RuntimeTrackState{
					Status:         compozyupdate.StatusAvailable,
					InstallMethod:  "direct-binary",
					CurrentVersion: "v1.0.0",
					LatestVersion:  "v1.1.0",
					Recommendation: "Run `compozy update`.",
					ReleaseURL:     "https://github.com/compozy/compozy/releases/tag/v1.1.0",
					Message:        "CompozyOS runtime v1.1.0 is available.",
				},
			}, nil
		}

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/update", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("GET /api/settings/update status = %d, want 200", resp.Code)
		}

		var payload contract.SettingsUpdateResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(update response) error = %v", err)
		}
		if payload.Aggregate != contract.SettingsUpdateStatusAvailable ||
			payload.Runtime.InstallMethod != "direct-binary" {
			t.Fatalf("update payload = %#v, want available direct-binary", payload)
		}
		if fixture.Update.GetCalls != 1 {
			t.Fatalf("GetCalls = %d, want 1", fixture.Update.GetCalls)
		}
		if strings.Contains(resp.Body.String(), "runtime_restart") {
			t.Fatalf("update payload = %s, want no restart guidance", resp.Body.String())
		}
	})

	t.Run("Should report a displaced executable on the read and on the check", func(t *testing.T) {
		t.Parallel()

		fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
		want := contract.RuntimeRestartPayload{ReplacementAvailable: true, InstalledVersion: "1.2.3"}
		fixture.Update.RestartInfo = &want
		for method, path := range map[string]string{
			http.MethodGet:  "/api/settings/update",
			http.MethodPost: "/api/settings/update/check",
		} {
			resp := performRequest(t, fixture.Engine, method, path, nil)
			var payload contract.SettingsUpdateResponse
			if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
				t.Fatalf("%s %s error = %v", method, path, err)
			}
			if payload.RuntimeRestart == nil || *payload.RuntimeRestart != want {
				t.Fatalf("%s %s runtime_restart = %#v, want %#v", method, path, payload.RuntimeRestart, want)
			}
		}
	})

	t.Run("Should publish unknown when the install method is unavailable", func(t *testing.T) {
		t.Parallel()

		fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
		fixture.Update.GetFn = func(context.Context) (compozyupdate.MultiState, error) {
			return compozyupdate.MultiState{
				Aggregate: compozyupdate.StatusUpToDate,
				Runtime: compozyupdate.RuntimeTrackState{
					Status: compozyupdate.StatusUpToDate,
				},
			}, nil
		}

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/update", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("GET /api/settings/update status = %d, want 200", resp.Code)
		}

		var payload contract.SettingsUpdateResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(update response) error = %v", err)
		}
		if payload.Runtime.InstallMethod != contract.SettingsUpdateInstallUnknown {
			t.Fatalf(
				"payload.Runtime.InstallMethod = %q, want %q",
				payload.Runtime.InstallMethod,
				contract.SettingsUpdateInstallUnknown,
			)
		}
	})
}

func TestSettingsUpdateMutationsReturnStructuredOutcomes(t *testing.T) {
	t.Run("Should refresh discovery and return the last successful check time", func(t *testing.T) {
		t.Parallel()
		fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
		checkedAt := time.Date(2026, 10, 18, 14, 18, 0, 0, time.UTC)
		fixture.Update.CheckFn = func(context.Context) (compozyupdate.MultiState, error) {
			return compozyupdate.MultiState{Aggregate: compozyupdate.StatusAvailable,
				Runtime: compozyupdate.RuntimeTrackState{Status: compozyupdate.StatusAvailable,
					LatestVersion: "v1.2.0", CheckedAt: &checkedAt}}, nil
		}
		resp := performRequest(t, fixture.Engine, http.MethodPost, "/api/settings/update/check", nil)
		var payload contract.SettingsUpdateResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if resp.Code != http.StatusOK || payload.Runtime.CheckedAt == nil ||
			!payload.Runtime.CheckedAt.Equal(checkedAt) || payload.Runtime.LatestVersion != "v1.2.0" {
			t.Fatalf("check status %d, payload %#v", resp.Code, payload)
		}
	})
	t.Run("Should return an accepted runtime operation", func(t *testing.T) {
		t.Parallel()

		fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
		fixture.Update.ApplyFn = func(_ context.Context, targets []compozyupdate.Target) (core.SettingsUpdateApply, error) {
			if !slices.Equal(targets, []compozyupdate.Target{compozyupdate.TargetRuntime}) {
				t.Fatalf("ApplyUpdate() targets = %v, want [runtime]", targets)
			}
			return core.SettingsUpdateApply{
				Targets: targets, Status: compozyupdate.ApplyStatusAccepted,
				OperationID: "operation-1", Message: "Update accepted.",
			}, nil
		}

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/api/settings/update/apply",
			[]byte(`{"targets":["runtime"]}`),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("POST apply status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		var payload contract.SettingsUpdateApplyResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(apply response) error = %v", err)
		}
		if payload.Status != contract.SettingsUpdateApplyAccepted ||
			!slices.Equal(payload.Targets, []contract.SettingsUpdateTarget{contract.SettingsUpdateTargetRuntime}) ||
			payload.OperationID != "operation-1" ||
			fixture.Update.ApplyCalls != 1 {
			t.Fatalf("apply response = %#v calls=%d, want accepted runtime", payload, fixture.Update.ApplyCalls)
		}
	})

	t.Run("Should return an accepted operation for runtime then app", func(t *testing.T) {
		t.Parallel()

		fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
		fixture.Update.ApplyFn = func(_ context.Context, targets []compozyupdate.Target) (core.SettingsUpdateApply, error) {
			if !slices.Equal(targets, []compozyupdate.Target{compozyupdate.TargetRuntime, compozyupdate.TargetApp}) {
				t.Fatalf("ApplyUpdate() targets = %v, want [runtime app]", targets)
			}
			return core.SettingsUpdateApply{
				Targets: targets, Status: compozyupdate.ApplyStatusAccepted,
				OperationID: "operation-both", Message: "Update accepted.",
			}, nil
		}

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/api/settings/update/apply",
			[]byte(`{"targets":["runtime","app"]}`),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("POST apply status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		var payload contract.SettingsUpdateApplyResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(apply response) error = %v", err)
		}
		if payload.Status != contract.SettingsUpdateApplyAccepted ||
			!slices.Equal(payload.Targets, []contract.SettingsUpdateTarget{
				contract.SettingsUpdateTargetRuntime,
				contract.SettingsUpdateTargetApp,
			}) || payload.OperationID != "operation-both" || fixture.Update.ApplyCalls != 1 {
			t.Fatalf("apply response = %#v calls=%d, want accepted runtime/app", payload, fixture.Update.ApplyCalls)
		}
	})

	for _, test := range []struct {
		name string
		body string
		want string
	}{
		{name: "Should reject an empty target set before invoking the controller", body: `{"targets":[]}`, want: "settings: update targets must contain at least one target"},
		{name: "Should reject an unknown target before invoking the controller", body: `{"targets":["everything"]}`, want: `settings: update target "everything" is invalid`},
		{name: "Should reject a target with surrounding whitespace before invoking the controller", body: `{"targets":[" runtime "]}`, want: `settings: update target " runtime " is invalid`},
		{name: "Should reject the removed singular target body before invoking the controller", body: `{"target":"runtime"}`, want: "settings: update targets must contain at least one target"},
		{name: "Should reject duplicate targets before invoking the controller", body: `{"targets":["runtime","runtime"]}`, want: `settings: update targets must not contain duplicate "runtime"`},
		{name: "Should reject app before runtime before invoking the controller", body: `{"targets":["app","runtime"]}`, want: "settings: runtime must be the first update target"},
		{name: "Should reject more than two targets before invoking the controller", body: `{"targets":["runtime","app","runtime"]}`, want: "settings: update targets must contain at most two targets"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
			resp := performRequest(
				t,
				fixture.Engine,
				http.MethodPost,
				"/api/settings/update/apply",
				[]byte(test.body),
			)
			if resp.Code != http.StatusBadRequest || fixture.Update.ApplyCalls != 0 {
				t.Fatalf(
					"POST invalid apply status=%d calls=%d body=%s",
					resp.Code,
					fixture.Update.ApplyCalls,
					resp.Body.String(),
				)
			}
			var payload contract.ErrorPayload
			if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
				t.Fatalf("json.Unmarshal(error response) error = %v", err)
			}
			if payload.Error != test.want {
				t.Fatalf("invalid target error = %#v, want stable validation message", payload)
			}
		})
	}

	t.Run("Should return a blocked cancel with its live holder", func(t *testing.T) {
		t.Parallel()

		fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
		fixture.Update.CancelFn = func(context.Context) (core.SettingsUpdateCancel, error) {
			return core.SettingsUpdateCancel{
				Status: compozyupdate.StatusBlocked, OperationID: "operation-2",
				Message: "The update operation has a live executor and was not canceled.",
				Holder:  &compozyupdate.Holder{PID: 4242, Surface: compozyupdate.ActorCLI},
			}, nil
		}

		resp := performRequest(t, fixture.Engine, http.MethodPost, "/api/settings/update/cancel", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("POST cancel status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		var payload contract.SettingsUpdateCancelResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(cancel response) error = %v", err)
		}
		if payload.Status != contract.SettingsUpdateStatusBlocked || payload.OperationID != "operation-2" ||
			payload.Holder == nil || payload.Holder.PID != 4242 || fixture.Update.CancelCalls != 1 {
			t.Fatalf("cancel response = %#v calls=%d, want blocked holder", payload, fixture.Update.CancelCalls)
		}
	})
}

func TestSettingsSectionAndCollectionConversions(t *testing.T) {
	t.Parallel()

	startedAt := time.Date(2026, 4, 17, 18, 0, 0, 0, time.UTC)
	nextFire := time.Date(2026, 4, 17, 19, 0, 0, 0, time.UTC)
	lastSyncedAt := time.Date(2026, 4, 17, 18, 30, 0, 0, time.UTC)
	readOnly := true

	sectionEnvelopes := []settingspkg.SectionEnvelope{
		{
			Section:         settingspkg.SectionGeneral,
			Scope:           settingspkg.ScopeUser,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
			General: &settingspkg.GeneralSection{
				Runtime: settingspkg.DaemonRuntimeStatus{
					Available:      true,
					Status:         "running",
					PID:            4100,
					StartedAt:      startedAt,
					UptimeSeconds:  900,
					Socket:         "/tmp/compozy.sock",
					HTTPHost:       "127.0.0.1",
					HTTPPort:       2123,
					ActiveSessions: 2,
					ActiveAgents:   1,
					TotalSessions:  3,
					Version:        "test-version",
				},
				ConfigPaths: settingspkg.ConfigPaths{
					HomeDir:          "/tmp/home",
					GlobalConfig:     "/tmp/home/config.toml",
					GlobalMCPSidecar: "/tmp/home/mcp.json",
					LogFile:          "/tmp/home/compozy.log",
					DaemonInfo:       "/tmp/home/daemon.json",
				},
				Settings: settingspkg.GeneralSettings{
					ProviderFallbackOnLimit: new(false),
					ProviderFallbackMinWait: new(6 * time.Minute),
					NativeAppsOperatorQuiet: new(4 * time.Second),
					NativeAppsActionTimeout: new(15 * time.Second),
					Limits:                  compozyconfig.LimitsConfig{MaxConcurrentAgents: 2},
					Permissions: compozyconfig.PermissionsConfig{
						Mode: compozyconfig.PermissionModeApproveReads,
					},
					SessionTimeout:   30 * time.Minute,
					IdleReleaseAfter: new(45 * time.Minute),
					HTTP:             compozyconfig.HTTPConfig{Host: "127.0.0.1", Port: 2123},
					Daemon:           compozyconfig.DaemonConfig{Socket: "/tmp/compozy.sock"},
					Desktop:          &compozyconfig.DesktopConfig{EditorCommand: "zed {path}"},
				},
				Actions: settingspkg.GeneralActions{
					Restart: settingspkg.ActionMetadata{
						Name:      "restart",
						Available: true,
						Behavior:  settingspkg.MutationBehaviorActionTrigger,
					},
				},
			},
		},
		{
			Section:     settingspkg.SectionPersona,
			Scope:       settingspkg.ScopeProfile,
			ProfileName: "marketing",
			AvailableScopes: []settingspkg.ScopeKind{
				settingspkg.ScopeUser,
				settingspkg.ScopeProfile,
				settingspkg.ScopeWorkspace,
			},
			Persona: &settingspkg.PersonaSection{
				Config: compozyconfig.DefaultsConfig{
					Agent: "coder", Provider: "openai", Model: "gpt-5.6-terra", ReasoningEffort: "high",
				},
			},
		},
		{
			Section:         settingspkg.SectionSkills,
			Scope:           settingspkg.ScopeUser,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
			Skills: &settingspkg.SkillsSection{
				Config: compozyconfig.SkillsConfig{
					Enabled:      true,
					PollInterval: time.Minute,
				},
				DiscoveredCount:  5,
				DisabledCount:    1,
				RuntimeAvailable: true,
				Links: []settingspkg.OperationalLink{{
					Label: "skills",
					Path:  "/marketplace/skills",
				}},
			},
		},
		{
			Section:         settingspkg.SectionAutomation,
			Scope:           settingspkg.ScopeUser,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
			Automation: &settingspkg.AutomationSection{
				Config: settingspkg.AutomationSettings{
					PrechecksEnabled:          new(false),
					PrechecksTimeout:          new("5s"),
					PrechecksMaxConcurrent:    new(2),
					PrechecksMinInterval:      new("30s"),
					PrechecksFailureThreshold: new(7),
					Enabled:                   true,
					Timezone:                  "UTC",
					MaxConcurrentJobs:         2,
					DefaultFireLimit:          automationmodel.FireLimitConfig{Max: 5, Window: "1m"},
				},
				Runtime: settingspkg.AutomationRuntimeStatus{
					HostTimezone:     "America/Sao_Paulo",
					Available:        true,
					Running:          true,
					SchedulerRunning: true,
					JobTotal:         3,
					JobEnabled:       2,
					TriggerTotal:     4,
					TriggerEnabled:   3,
					NextFire:         &nextFire,
					LastSyncedAt:     &lastSyncedAt,
				},
				Links: []settingspkg.OperationalLink{{Label: "automation", Path: "/automation"}},
			},
		},
		{
			Section:         settingspkg.SectionWindowManager,
			Scope:           settingspkg.ScopeUser,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
			WindowManager: &settingspkg.WindowManagerSection{
				Config: compozyconfig.WindowManagerConfig{
					NewWindowPolicy:     compozyconfig.WindowNewPolicyBesideFocus,
					SmallViewportPolicy: compozyconfig.WindowSmallViewportReject,
					FocusPolicy:         compozyconfig.WindowFocusDirectional,
					FocusWrap:           true,
					FocusFollowsPointer: true,
					SwapModifier:        "meta",
					HistoryLimit:        77,
					NavStackLimit:       66,
					ClosedEntryLimit:    18,
					DesktopTransition:   compozyconfig.WindowDesktopTransitionCrossfade,
					Gaps: compozyconfig.WindowManagerGapsConfig{
						Inner: 12, Top: 18, Right: 14, Bottom: 16, Left: 20,
					},
					Shortcuts: map[string]windowmanager.ShortcutBinding{"desktop.switch.next": {"Meta+ArrowRight"}},
					GlobalShortcuts: map[string]string{
						windowmanager.DefaultGlobalSummonCommandID: windowmanager.DefaultGlobalSummonChord,
					},
				},
			},
		},
		{
			Section:         settingspkg.SectionCmdPalette,
			Scope:           settingspkg.ScopeWorkspace,
			WorkspaceID:     "ws-test",
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser, settingspkg.ScopeWorkspace},
			CmdPalette: &settingspkg.CmdPaletteSection{
				FallbackAgentEnabled: true,
				Personalization:      true,
			},
		},
		{
			Section:         settingspkg.SectionAttention,
			Scope:           settingspkg.ScopeUser,
			ProfileName:     compozyconfig.DefaultProfileDirName,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser, settingspkg.ScopeProfile},
			Attention:       &settingspkg.AttentionSection{},
		},
		{
			Section:         settingspkg.SectionObservability,
			Scope:           settingspkg.ScopeUser,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
			Observability: &settingspkg.ObservabilitySection{
				Config: compozyconfig.ObservabilityConfig{
					Enabled:        true,
					RetentionDays:  7,
					MaxGlobalBytes: 2048,
					Transcripts: compozyconfig.ObservabilityTranscriptConfig{
						Enabled:            true,
						SegmentBytes:       4096,
						MaxBytesPerSession: 8192,
					},
				},
				Runtime: settingspkg.ObservabilityRuntimeStatus{
					Available:          true,
					Status:             "ok",
					GlobalDBSizeBytes:  10,
					SessionDBSizeBytes: 20,
					ActiveSessions:     2,
					ActiveAgents:       1,
					UptimeSeconds:      600,
				},
				LogTailSupport: settingspkg.CapabilityStatus{Available: true},
			},
		},
		{
			Section:         settingspkg.SectionHooksExtensions,
			Scope:           settingspkg.ScopeUser,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
			HooksExtensions: &settingspkg.HooksExtensionsSection{
				Hooks: []settingspkg.HookItem{{
					Name: "capture-tool-call",
					Declaration: hookspkg.HookDecl{
						Name:         "capture-tool-call",
						Event:        hookspkg.HookToolPreCall,
						Mode:         hookspkg.HookModeAsync,
						ExecutorKind: hookspkg.HookExecutorSubprocess,
						Command:      "/bin/capture",
						Matcher: hookspkg.HookMatcher{
							ToolID: "compozy__read",
						},
					},
					SourceMetadata: settingspkg.SourceMetadata{
						EffectiveSource: settingspkg.SourceRef{
							Kind:  settingspkg.SourceKindGlobalConfig,
							Scope: settingspkg.ScopeUser,
						},
						AvailableTargets: []settingspkg.WriteTargetKind{settingspkg.WriteTargetGlobalConfig},
					},
				}},
				Extensions: compozyconfig.ExtensionsConfig{
					Trust: compozyconfig.ExtensionsTrustConfig{AllowUnverified: true},
					Sources: compozyconfig.ExtensionsSourcesConfig{
						GitHub: compozyconfig.ExtensionsGitHubSourceConfig{
							Enabled: true,
							BaseURL: "https://extensions.example",
						},
						Git: compozyconfig.ExtensionsGitSourceConfig{Enabled: true},
					},
					Dev: compozyconfig.ExtensionsDevConfig{WatchInterval: 2 * time.Second},
					Resources: compozyconfig.ExtensionsResourcesConfig{
						AllowedKinds: []resources.ResourceKind{resources.ResourceKind("tool")},
						MaxScope:     resources.ResourceScopeKindWorkspace,
						SnapshotRateLimit: compozyconfig.ExtensionsResourceRateLimitConfig{
							Requests: 10,
							Window:   time.Minute,
							Queue:    2,
						},
						OperatorWriteRateLimit: compozyconfig.ExtensionsResourceRateLimitConfig{
							Requests: 20,
							Window:   time.Minute,
							Queue:    4,
						},
					},
				},
				Installed: []settingspkg.InstalledExtension{{
					Name:          "ext-a",
					Version:       "1.0.0",
					Enabled:       true,
					State:         "active",
					Health:        "ok",
					HealthMessage: "healthy",
					Palette: &settingspkg.InstalledExtensionPalette{
						Commands: []settingspkg.InstalledExtensionPaletteCommand{{
							ID: "ext-a.jump", Title: "Jump",
						}},
						Views: []settingspkg.InstalledExtensionPaletteView{{
							ID: "ext-a.recent", Title: "Recent", Available: true,
						}},
					},
				}},
				TransportParity: settingspkg.TransportParityStatus{
					Known:          true,
					SettingsHTTP:   true,
					SettingsUDS:    true,
					ExtensionsHTTP: true,
					ExtensionsUDS:  true,
				},
			},
		},
	}

	for _, envelope := range sectionEnvelopes {
		t.Run("Should section/"+string(envelope.Section), func(t *testing.T) {
			t.Parallel()
			response, err := core.SettingsSectionResponseFromEnvelope(envelope)
			if err != nil {
				t.Fatalf("SettingsSectionResponseFromEnvelope(%s) error = %v", envelope.Section, err)
			}
			switch envelope.Section {
			case settingspkg.SectionGeneral:
				payload, ok := response.(contract.SettingsGeneralResponse)
				if !ok {
					t.Fatalf("general response = %T, want SettingsGeneralResponse", response)
				}
				c := payload.Config
				if c.ProviderFallbackOnLimit == nil || *c.ProviderFallbackOnLimit ||
					c.ProviderFallbackMinWait == nil || *c.ProviderFallbackMinWait != "6m0s" ||
					c.NativeAppsOperatorQuiet == nil || *c.NativeAppsOperatorQuiet != "4s" ||
					c.NativeAppsActionTimeout == nil || *c.NativeAppsActionTimeout != "15s" {
					t.Fatalf("general controls = %+v", c)
				}
				if payload.Config.IdleReleaseAfter != "45m0s" || payload.Config.SessionTimeout != "30m0s" {
					t.Fatalf(
						"general config idle_release_after=%q session_timeout=%q, want 45m0s and the deprecated 30m0s",
						payload.Config.IdleReleaseAfter, payload.Config.SessionTimeout,
					)
				}
				if payload.Config.Desktop == nil || payload.Config.Desktop.EditorCommand != "zed {path}" {
					t.Fatalf("general config desktop = %#v, want editor_command zed {path}", payload.Config.Desktop)
				}
				return
			case settingspkg.SectionAutomation:
				payload, ok := response.(contract.SettingsAutomationResponse)
				if !ok {
					t.Fatalf("automation response = %T, want SettingsAutomationResponse", response)
				}
				c := payload.Config
				if c.PrechecksEnabled == nil || *c.PrechecksEnabled ||
					c.PrechecksTimeout == nil || *c.PrechecksTimeout != "5s" ||
					c.PrechecksMaxConcurrent == nil || *c.PrechecksMaxConcurrent != 2 ||
					c.PrechecksMinInterval == nil || *c.PrechecksMinInterval != "30s" ||
					c.PrechecksFailureThreshold == nil || *c.PrechecksFailureThreshold != 7 {
					t.Fatalf("precheck controls = %+v", c)
				}
				if payload.Runtime.HostTimezone != "America/Sao_Paulo" || payload.Config.Timezone != "UTC" {
					t.Fatalf("automation response = %#v, want distinct host and schedule zones", payload)
				}
				return
			case settingspkg.SectionAttention:
				payload, ok := response.(contract.SettingsAttentionResponse)
				if !ok {
					t.Fatalf("attention response = %T, want SettingsAttentionResponse", response)
				}
				if payload.Config.MutedWorkspaces == nil {
					t.Fatal("attention muted workspaces = nil, want an empty JSON array")
				}
				data, err := json.Marshal(payload)
				if err != nil {
					t.Fatalf("json.Marshal(attention response) error = %v", err)
				}
				if !bytes.Contains(data, []byte(`"muted_workspaces":[]`)) {
					t.Fatalf("attention response JSON = %s, want muted_workspaces as []", data)
				}
				return
			case settingspkg.SectionHooksExtensions:
				payload, ok := response.(contract.SettingsHooksExtensionsResponse)
				if !ok {
					t.Fatalf("hooks-extensions response = %T, want SettingsHooksExtensionsResponse", response)
				}
				if len(payload.Installed) != 1 || payload.Installed[0].Palette == nil {
					t.Fatalf("installed palette = %#v, want one extension palette", payload.Installed)
				}
				palette := payload.Installed[0].Palette
				if len(palette.Commands) != 1 || palette.Commands[0].ID != "ext-a.jump" ||
					palette.Commands[0].Bindings == nil || len(palette.Commands[0].Bindings) != 0 {
					t.Fatalf("palette commands = %#v, want non-null empty bindings", palette.Commands)
				}
				if len(palette.Views) != 1 || palette.Views[0].ID != "ext-a.recent" {
					t.Fatalf("palette views = %#v, want ext-a.recent", palette.Views)
				}
				data, err := json.Marshal(palette)
				if err != nil {
					t.Fatalf("json.Marshal(palette) error = %v", err)
				}
				if !bytes.Contains(data, []byte(`"bindings":[]`)) {
					t.Fatalf("palette JSON = %s, want bindings as []", data)
				}
				return
			case settingspkg.SectionWindowManager:
			case settingspkg.SectionCmdPalette:
				payload, ok := response.(contract.SettingsCmdPaletteResponse)
				if !ok {
					t.Fatalf("cmd-palette response = %T, want SettingsCmdPaletteResponse", response)
				}
				if !payload.Personalization || !payload.FallbackAgentEnabled ||
					payload.WorkspaceID != "ws-test" ||
					payload.Scope != contract.SettingsLayeredScopeWorkspace {
					t.Fatalf("cmd-palette response = %#v, want workspace personalization", payload)
				}
				return
			case settingspkg.SectionPersona:
				payload, ok := response.(contract.SettingsPersonaResponse)
				if !ok {
					t.Fatalf("persona response = %T, want SettingsPersonaResponse", response)
				}
				if payload.Profile != "marketing" || payload.Scope != contract.SettingsLayeredScopeProfile ||
					payload.Config != (contract.SettingsDefaultsPayload{
						Agent: "coder", Provider: "openai", Model: "gpt-5.6-terra", ReasoningEffort: "high",
					}) {
					t.Fatalf("persona response = %#v, want marketing persona settings", payload)
				}
				return
			default:
				return
			}
			payload, ok := response.(contract.SettingsWindowManagerResponse)
			if !ok {
				t.Fatalf("window-manager response = %T, want SettingsWindowManagerResponse", response)
			}
			want := contract.SettingsWindowManagerConfigPayload{
				NewWindowPolicy:     contract.SettingsWindowNewPolicyBesideFocus,
				SmallViewportPolicy: contract.SettingsWindowSmallViewportPolicyReject,
				FocusPolicy:         contract.SettingsWindowFocusPolicyDirectional,
				FocusWrap:           true,
				FocusFollowsPointer: true,
				SwapModifier:        contract.SettingsWindowDragModifierMeta,
				HistoryLimit:        77,
				NavStackLimit:       66,
				ClosedEntryLimit:    18,
				DesktopTransition:   contract.SettingsWindowDesktopTransitionCrossfade,
				Gaps: contract.SettingsWindowManagerGapsPayload{
					Inner: 12, Top: 18, Right: 14, Bottom: 16, Left: 20,
				},
				Shortcuts: map[string]windowmanager.ShortcutBinding{"desktop.switch.next": {"Meta+ArrowRight"}},
				GlobalShortcuts: map[string]string{
					windowmanager.DefaultGlobalSummonCommandID: windowmanager.DefaultGlobalSummonChord,
				},
			}
			if !reflect.DeepEqual(payload.Config, want) {
				t.Fatalf("window-manager response config = %#v, want complete conversion", payload.Config)
			}
			if !reflect.DeepEqual(
				payload.Defaults["palette.open"],
				windowmanager.ShortcutBinding{"meta+KeyK", "meta+shift+KeyP"},
			) {
				t.Fatalf("window-manager defaults = %#v, want daemon keymap", payload.Defaults)
			}
			if !reflect.DeepEqual(
				payload.EffectiveShortcuts["desktop.switch.next"],
				windowmanager.ShortcutBinding{"meta+ArrowRight"},
			) {
				t.Fatalf("window-manager effective keymap = %#v, want canonical override", payload.EffectiveShortcuts)
			}
		})
	}

	collectionEnvelopes := []settingspkg.CollectionEnvelope{
		{
			Collection:      settingspkg.CollectionProviders,
			Scope:           settingspkg.ScopeUser,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
			Providers: []settingspkg.ProviderItem{
				{
					Name: "openai",
					Settings: settingspkg.ProviderSettings{
						Command: "codex",
						Models: compozyconfig.ProviderModelsConfig{
							Default: "gpt-5.4",
						},
						CredentialSlots: []compozyconfig.ProviderCredentialSlot{
							{
								Name:      "api_key",
								TargetEnv: "OPENAI_API_KEY",
								SecretRef: "env:OPENAI_API_KEY",
								Kind:      "api_key",
								Required:  true,
							},
						},
					},
					Default:          true,
					CommandAvailable: true,
					Credentials: []settingspkg.ProviderCredentialStatus{
						{
							Name:      "api_key",
							TargetEnv: "OPENAI_API_KEY",
							SecretRef: "env:OPENAI_API_KEY",
							Kind:      "api_key",
							Required:  true,
							Present:   true,
							Source:    "env",
						},
					},
					SourceMetadata: settingspkg.SourceMetadata{
						EffectiveSource: settingspkg.SourceRef{
							Kind:  settingspkg.SourceKindGlobalConfig,
							Scope: settingspkg.ScopeUser,
						},
						AvailableTargets: []settingspkg.WriteTargetKind{
							settingspkg.WriteTargetGlobalConfig,
						},
					},
					Fallback: &settingspkg.ProviderFallback{
						Source: settingspkg.SourceRef{
							Kind:  settingspkg.SourceKindBuiltinProvider,
							Scope: settingspkg.ScopeUser,
						},
						Settings: settingspkg.ProviderSettings{
							Command: "codex",
							Models: compozyconfig.ProviderModelsConfig{
								Default: "gpt-5.4",
							},
						},
					},
				},
			},
		},
		{
			Collection:      settingspkg.CollectionMCPServers,
			Scope:           settingspkg.ScopeWorkspace,
			WorkspaceID:     "ws-1",
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser, settingspkg.ScopeWorkspace},
			MCPServers: []settingspkg.MCPServerItem{{
				Name:        "memory",
				Command:     "memoryd",
				Args:        []string{"serve"},
				EnvKeys:     []string{"TOKEN"},
				Scope:       settingspkg.ScopeWorkspace,
				WorkspaceID: "ws-1",
				SourceMetadata: settingspkg.SourceMetadata{
					EffectiveSource: settingspkg.SourceRef{
						Kind:        settingspkg.SourceKindWorkspaceMCPSidecar,
						Scope:       settingspkg.ScopeWorkspace,
						WorkspaceID: "ws-1",
					},
					AvailableTargets: []settingspkg.WriteTargetKind{settingspkg.WriteTargetWorkspaceMCPSidecar},
				},
			}},
		},
		{
			Collection:      settingspkg.CollectionHooks,
			Scope:           settingspkg.ScopeUser,
			AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
			Hooks: []settingspkg.HookItem{{
				Name: "capture",
				Declaration: hookspkg.HookDecl{
					Name:         "capture",
					Event:        hookspkg.HookToolPreCall,
					Mode:         hookspkg.HookModeAsync,
					ExecutorKind: hookspkg.HookExecutorSubprocess,
					Command:      "/bin/capture",
					Matcher: hookspkg.HookMatcher{
						ToolID:           "compozy__read",
						ToolReadOnly:     &readOnly,
						MessageRole:      "assistant",
						MessageDeltaType: "text",
					},
				},
				SourceMetadata: settingspkg.SourceMetadata{
					EffectiveSource: settingspkg.SourceRef{
						Kind:  settingspkg.SourceKindGlobalConfig,
						Scope: settingspkg.ScopeUser,
					},
					AvailableTargets: []settingspkg.WriteTargetKind{
						settingspkg.WriteTargetGlobalConfig,
					},
				},
			}},
		},
	}

	for _, envelope := range collectionEnvelopes {
		t.Run("Should collection/"+string(envelope.Collection), func(t *testing.T) {
			t.Parallel()
			if _, err := core.SettingsCollectionResponseFromEnvelope(envelope); err != nil {
				t.Fatalf("SettingsCollectionResponseFromEnvelope(%s) error = %v", envelope.Collection, err)
			}
		})
	}
}

func TestUpdateSettingsGeneralRejectsInvalidPayload(t *testing.T) {
	t.Parallel()

	fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
	body := mustJSON(t, map[string]any{
		"config": map[string]any{
			"defaults": map[string]any{
				"agent": "coder",
			},
			"limits": map[string]any{
				"max_concurrent_agents": 2,
			},
			"permissions": map[string]any{
				"mode": "approve-reads",
			},
			"session_timeout": "not-a-duration",
			"http": map[string]any{
				"host": "127.0.0.1",
				"port": 2123,
			},
			"daemon": map[string]any{
				"socket": "/tmp/compozy.sock",
			},
			"redact": map[string]any{
				"enabled": true,
			},
		},
	})

	resp := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/general", body)
	if got, want := resp.Code, http.StatusBadRequest; got != want {
		t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
	}
	if fixture.Service.UpdateSectionCalls != 0 {
		t.Fatalf("UpdateSectionCalls = %d, want 0", fixture.Service.UpdateSectionCalls)
	}

	var payload contract.ErrorPayload
	decodeJSON(t, resp.Body.Bytes(), &payload)
	if !strings.Contains(payload.Error, "general.config.session_timeout") {
		t.Fatalf("payload.Error = %q, want section-specific context", payload.Error)
	}
}

func TestUpdateSettingsGeneralIdleReleaseAfter(t *testing.T) {
	t.Parallel()

	generalBody := func(sessionTimeout string, idleReleaseAfter *string) []byte {
		config := map[string]any{
			"limits":          map[string]any{"max_concurrent_agents": 2},
			"permissions":     map[string]any{"mode": "approve-reads"},
			"session_timeout": sessionTimeout,
			"http":            map[string]any{"host": "127.0.0.1", "port": 2123},
			"daemon":          map[string]any{"socket": "/tmp/compozy.sock"},
			"redact":          map[string]any{"enabled": true},
		}
		if idleReleaseAfter != nil {
			config["idle_release_after"] = *idleReleaseAfter
		}
		return mustJSON(t, map[string]any{
			"expected_revision": "sha256:test",
			"config":            config,
		})
	}

	for _, tc := range []struct {
		name                  string
		linked, shell, denied bool
	}{
		{name: "Should forward desktop values from a linked computer for comparison", linked: true},
		{name: "Should return 403 for a desktop change from a linked computer", linked: true, denied: true},
		{name: "Should return 403 for a desktop change from a managed shell", shell: true, denied: true},
		{name: "Should authorize the local operator to change desktop values"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			service := &stubSettingsService{
				ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
					if req.CanChangeNativeApps != (!tc.linked && !tc.shell) ||
						req.General.NativeAppsOperatorQuiet == nil {
						t.Fatalf("wrong desktop authority or missing value: %+v", req)
					}
					if tc.denied {
						return settingspkg.ApplyResult{}, settingspkg.ErrNativeAppsForbidden
					}
					return defaultApplyResult(req.Section), nil
				},
			}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			var body contract.UpdateSettingsGeneralRequest
			decodeJSON(t, generalBody("0s", nil), &body)
			body.Config.NativeAppsOperatorQuiet = new("3s")
			if tc.denied || !tc.linked {
				body.Config.NativeAppsOperatorQuiet = new("7s")
			}
			body.Config.Terminal = validSettingsTerminalPayload()
			ctx := t.Context()
			if tc.linked {
				ctx = session.WithToolActor(
					ctx,
					tools.Scope{RemoteCaller: &tools.RemoteCaller{ComputerID: "linked", SessionID: "sender"}},
				)
			}
			req := httptest.NewRequestWithContext(
				ctx,
				http.MethodPatch,
				"/api/settings/general",
				bytes.NewReader(mustJSON(t, body)),
			)
			req.Header.Set("Content-Type", "application/json")
			if tc.shell {
				req.Header.Set(agentidentity.HeaderShellSession, "session")
			}
			resp := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(resp, req)
			if service.ApplySectionCalls != 1 {
				t.Fatalf("expected one settings transaction, got %d", service.ApplySectionCalls)
			}
			if tc.denied {
				if resp.Code != http.StatusForbidden ||
					!strings.Contains(resp.Body.String(), "native_app_not_allowed") {
					t.Fatalf("denied response = %d, body = %s", resp.Code, resp.Body.String())
				}
				return
			}
			var receipt contract.SettingsApplyResponse
			decodeJSON(t, resp.Body.Bytes(), &receipt)
			if resp.Code != http.StatusOK || !receipt.Applied {
				t.Fatalf("save response = %d, body = %s", resp.Code, resp.Body.String())
			}
		})
	}

	t.Run("Should forward idle_release_after including the disabled value", func(t *testing.T) {
		t.Parallel()

		for raw, want := range map[string]time.Duration{"45m": 45 * time.Minute, "0s": 0} {
			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			resp := performRequest(
				t,
				fixture.Engine,
				http.MethodPatch,
				"/api/settings/general",
				generalBody("0s", &raw),
			)
			if resp.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", resp.Code, resp.Body.String())
			}
			got := service.LastUpdateSectionRequest.General
			if got == nil || got.IdleReleaseAfter == nil || *got.IdleReleaseAfter != want {
				t.Fatalf("idle_release_after %q forwarded as %#v, want %s", raw, got, want)
			}
			if warning := resp.Header().Get("Warning"); warning != "" {
				t.Fatalf("Warning = %q, want none without a deprecated session_timeout value", warning)
			}
		}
	})

	t.Run("Should keep the current value when idle_release_after is omitted", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		resp := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/general", generalBody("0s", nil))
		if resp.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		if got := service.LastUpdateSectionRequest.General; got == nil || got.IdleReleaseAfter != nil {
			t.Fatalf("General = %#v, want nil IdleReleaseAfter for an omitted field", got)
		}
	})

	t.Run("Should accept and warn on the deprecated session_timeout", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		resp := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/general", generalBody("30m", nil))
		if resp.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		if got := service.LastUpdateSectionRequest.General; got == nil || got.SessionTimeout != 30*time.Minute {
			t.Fatalf("General = %#v, want the deprecated session_timeout forwarded unchanged", got)
		}
		warning := resp.Header().Get("Warning")
		if !strings.Contains(warning, "session_timeout is deprecated") ||
			!strings.Contains(warning, "idle_release_after") ||
			!strings.Contains(warning, "v0.10.0") {
			t.Fatalf("Warning = %q, want deprecation naming the replacement and removal release", warning)
		}
	})

	for _, raw := range []string{"soon", "-1m", "", "   "} {
		t.Run(fmt.Sprintf("Should reject idle_release_after %q", raw), func(t *testing.T) {
			t.Parallel()

			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			resp := performRequest(
				t,
				fixture.Engine,
				http.MethodPatch,
				"/api/settings/general",
				generalBody("0s", &raw),
			)
			if resp.Code != http.StatusBadRequest || service.UpdateSectionCalls != 0 {
				t.Fatalf("idle_release_after %q: status = %d calls = %d, want 400 and no update",
					raw, resp.Code, service.UpdateSectionCalls)
			}
			var payload contract.ErrorPayload
			decodeJSON(t, resp.Body.Bytes(), &payload)
			if !strings.Contains(payload.Error, "general.config.idle_release_after") {
				t.Fatalf("payload.Error = %q, want idle_release_after context", payload.Error)
			}
		})
	}
}

func TestUpdateSettingsGeneralDesktopEditorCommand(t *testing.T) {
	t.Parallel()

	generalBody := func(desktop map[string]any) []byte {
		config := map[string]any{
			"limits":          map[string]any{"max_concurrent_agents": 2},
			"permissions":     map[string]any{"mode": "approve-reads"},
			"session_timeout": "0s",
			"http":            map[string]any{"host": "127.0.0.1", "port": 2123},
			"daemon":          map[string]any{"socket": "/tmp/compozy.sock"},
			"redact":          map[string]any{"enabled": true},
		}
		if desktop != nil {
			config["desktop"] = desktop
		}
		return mustJSON(t, map[string]any{
			"expected_revision": "sha256:test",
			"config":            config,
		})
	}

	t.Run("Should forward a valid editor command [IT-001]", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		body := generalBody(map[string]any{"editor_command": " zed {path}:{line} "})
		resp := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/general", body)
		if resp.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		got := service.LastUpdateSectionRequest.General
		if got == nil || got.Desktop == nil || got.Desktop.EditorCommand != "zed {path}:{line}" {
			t.Fatalf("General = %#v, want trimmed desktop editor command", got)
		}
		if got.Desktop.CloseBehavior != "" || got.Daemon.KeepAwake != "" {
			t.Fatalf("PATCH added defaults for omitted host preferences: %q, %q",
				got.Desktop.CloseBehavior, got.Daemon.KeepAwake)
		}
	})

	t.Run("Should keep the current value when desktop is omitted [IT-001]", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		resp := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/general", generalBody(nil))
		if resp.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		if got := service.LastUpdateSectionRequest.General; got == nil || got.Desktop != nil {
			t.Fatalf("General = %#v, want nil Desktop for an omitted block", got)
		}
	})

	t.Run("Should reject a desktop block without editor_command [IT-001]", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/general",
			generalBody(map[string]any{}),
		)
		if resp.Code != http.StatusBadRequest || service.UpdateSectionCalls != 0 {
			t.Fatalf("status = %d calls = %d, want 400 and no update", resp.Code, service.UpdateSectionCalls)
		}
		var payload contract.ErrorPayload
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if !strings.Contains(payload.Error, "desktop.editor_command is required") {
			t.Fatalf("payload.Error = %q, want desktop.editor_command required error", payload.Error)
		}
	})

	t.Run("Should forward an explicit empty command as a clear [IT-001]", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		body := generalBody(map[string]any{"editor_command": ""})
		resp := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/general", body)
		if resp.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		got := service.LastUpdateSectionRequest.General
		if got == nil || got.Desktop == nil || got.Desktop.EditorCommand != "" {
			t.Fatalf("General = %#v, want an empty desktop editor command", got)
		}
	})

	t.Run("Should reject an invalid template with its config path [IT-001]", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		body := generalBody(map[string]any{"editor_command": "code {file}"})
		resp := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/general", body)
		if resp.Code != http.StatusBadRequest || service.UpdateSectionCalls != 0 {
			t.Fatalf("status = %d calls = %d, want 400 and no update", resp.Code, service.UpdateSectionCalls)
		}
		var payload contract.ErrorPayload
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if !strings.Contains(payload.Error, "desktop.editor_command") ||
			!strings.Contains(payload.Error, "unknown placeholder {file}") {
			t.Fatalf("payload.Error = %q, want desktop.editor_command placeholder error", payload.Error)
		}
	})
}

func TestUpdateSettingsGeneralRequiresRedactionGatePresence(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		redact  any
		wantErr string
	}{
		{
			name:    "Should reject an omitted redact section",
			wantErr: "general.config.redact is required",
		},
		{
			name:    "Should reject an omitted enabled field",
			redact:  map[string]any{},
			wantErr: "general.config.redact.enabled is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			config := map[string]any{
				"defaults":        map[string]any{"agent": "coder"},
				"limits":          map[string]any{"max_concurrent_agents": 2},
				"permissions":     map[string]any{"mode": "approve-reads"},
				"session_timeout": "30m",
				"http":            map[string]any{"host": "127.0.0.1", "port": 2123},
				"daemon":          map[string]any{"socket": "/tmp/compozy.sock"},
			}
			if tt.redact != nil {
				config["redact"] = tt.redact
			}
			body := mustJSON(t, map[string]any{"config": config})

			resp := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/general", body)
			if got, want := resp.Code, http.StatusBadRequest; got != want {
				t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
			}
			if service.UpdateSectionCalls != 0 {
				t.Fatalf("UpdateSectionCalls = %d, want 0", service.UpdateSectionCalls)
			}
			var payload contract.ErrorPayload
			decodeJSON(t, resp.Body.Bytes(), &payload)
			if !strings.Contains(payload.Error, tt.wantErr) {
				t.Fatalf("payload.Error = %q, want substring %q", payload.Error, tt.wantErr)
			}
		})
	}
}

func TestUpdateSettingsSectionHandlersRejectInvalidPayloads(t *testing.T) {
	t.Parallel()

	// Invariant: absent Marketplace config must not reach the mutation boundary.
	// Owner: shared Settings request parser; canonical suite: settings_test.go.
	for _, body := range []string{`{}`, `{"config":null}`} {
		t.Run("Should reject absent Marketplace config "+body, func(t *testing.T) {
			t.Parallel()
			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			response := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/marketplace", []byte(body))
			var payload contract.ErrorPayload
			decodeJSON(t, response.Body.Bytes(), &payload)
			if response.Code != http.StatusBadRequest ||
				!strings.Contains(payload.Error, "marketplace.config is required") ||
				service.ApplySectionCalls != 0 {
				t.Fatalf(
					"absent config response=%d %#v; mutations=%d",
					response.Code,
					payload,
					service.ApplySectionCalls,
				)
			}
		})
	}

	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "general", path: "/api/settings/general", want: "general.config is required"},
		{name: "Should require roles config", path: "/api/settings/roles", want: "roles.config is required"},
		{name: "skills", path: "/api/settings/skills", want: "skills.config is required"},
		{name: "automation", path: "/api/settings/automation", want: "automation.config is required"},

		{
			name: "Should require window-manager config",
			path: "/api/settings/window-manager",
			want: "window-manager config, shortcuts, or aliases are required",
		},
		{
			name: "Should require a command-palette control",
			path: "/api/settings/cmd-palette",
			want: "cmd-palette fallback_agent_enabled or personalization is required",
		},
		{name: "observability", path: "/api/settings/observability", want: "observability.config is required"},
		{name: "hooks extensions", path: "/api/settings/hooks-extensions", want: "hooks-extensions.config is required"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

			resp := performRequest(t, fixture.Engine, http.MethodPatch, tc.path, []byte(`{}`))
			if got, want := resp.Code, http.StatusBadRequest; got != want {
				t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
			}
			if service.UpdateSectionCalls != 0 {
				t.Fatalf("UpdateSectionCalls = %d, want 0", service.UpdateSectionCalls)
			}

			var payload contract.ErrorPayload
			decodeJSON(t, resp.Body.Bytes(), &payload)
			if !strings.Contains(payload.Error, tc.want) {
				t.Fatalf("payload.Error = %q, want substring %q", payload.Error, tc.want)
			}
		})
	}

	t.Run("Should reject retired Marketplace MCP policy before mutation", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core", service, nil)
		response := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/skills",
			[]byte(`{"config":{"allowed_marketplace_mcp":["clawhub:@team/old"]}}`))
		var payload contract.ErrorPayload
		decodeJSON(t, response.Body.Bytes(), &payload)
		if response.Code != http.StatusBadRequest || service.UpdateSectionCalls != 0 ||
			!strings.Contains(
				payload.Error,
				"unknown field",
			) || !strings.Contains(payload.Error, "allowed_marketplace_mcp") {
			t.Fatalf(
				"retired policy response=%d %+v, mutations=%d",
				response.Code,
				payload,
				service.UpdateSectionCalls,
			)
		}
	})

	t.Run("Should reject invalid window-manager gaps before mutation", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		config := validSettingsWindowManagerConfigPayload()
		config.Gaps.Inner = -1

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/window-manager",
			mustJSON(t, contract.UpdateSettingsWindowManagerRequest{Config: &config}),
		)
		if got, want := resp.Code, http.StatusBadRequest; got != want {
			t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
		}
		if service.UpdateSectionCalls != 0 {
			t.Fatalf("UpdateSectionCalls = %d, want 0", service.UpdateSectionCalls)
		}
		var payload contract.ErrorPayload
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if !strings.Contains(payload.Error, "window_manager.gaps.inner") {
			t.Fatalf("payload.Error = %q, want gap validation path", payload.Error)
		}
	})

	t.Run("Should return a structured window-manager shortcut conflict [IT-013 PATCH]", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{ApplySectionFn: func(
			context.Context,
			settingspkg.SectionUpdateRequest,
		) (settingspkg.ApplyResult, error) {
			return settingspkg.ApplyResult{}, fmt.Errorf(
				"wrapped: %w",
				&windowmanager.ShortcutConflictError{
					Owner: "session.new", Command: "window.focus.left", Chord: "meta+KeyN",
				},
			)
		}}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		shortcuts := map[string]windowmanager.ShortcutBinding{
			"window.focus.left": {"meta+KeyN"},
		}

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/window-manager",
			mustJSON(t, contract.UpdateSettingsWindowManagerRequest{Shortcuts: &shortcuts}),
		)
		if got, want := resp.Code, http.StatusConflict; got != want {
			t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
		}
		if service.ApplySectionCalls != 1 {
			t.Fatalf("ApplySectionCalls = %d, want 1", service.ApplySectionCalls)
		}
		var payload contract.SettingsWindowManagerMutationError
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Error != "shortcut_conflict" || payload.Owner != "session.new" || payload.Chord != "meta+KeyN" {
			t.Fatalf("payload = %#v, want structured session.new conflict", payload)
		}
	})

	t.Run("Should return a structured window-manager alias conflict", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{ApplySectionFn: func(
			context.Context,
			settingspkg.SectionUpdateRequest,
		) (settingspkg.ApplyResult, error) {
			return settingspkg.ApplyResult{}, fmt.Errorf(
				"wrapped: %w",
				&settingspkg.AliasConflictError{
					Alias: "focus-left", Owner: "session.new", Command: "window.focus.left",
				},
			)
		}}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		aliases := map[string]string{"window.focus.left": "focus-left"}

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/window-manager",
			mustJSON(t, contract.UpdateSettingsWindowManagerRequest{Aliases: &aliases}),
		)
		if got, want := resp.Code, http.StatusConflict; got != want {
			t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
		}
		var payload contract.SettingsWindowManagerMutationError
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Error != "alias_conflict" || payload.Owner != "session.new" || payload.Alias != "focus-left" {
			t.Fatalf("payload = %#v, want structured session.new alias conflict", payload)
		}
	})

	t.Run("Should return the public alias grammar for invalid aliases", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{ApplySectionFn: func(
			context.Context,
			settingspkg.SectionUpdateRequest,
		) (settingspkg.ApplyResult, error) {
			return settingspkg.ApplyResult{}, fmt.Errorf(
				"wrapped: %w",
				&settingspkg.InvalidAliasError{CommandID: "window.focus.left"},
			)
		}}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		aliases := map[string]string{"window.focus.left": "focus left"}

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/window-manager",
			mustJSON(t, contract.UpdateSettingsWindowManagerRequest{Aliases: &aliases}),
		)
		if got, want := resp.Code, http.StatusUnprocessableEntity; got != want {
			t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
		}
		var payload contract.SettingsWindowManagerMutationError
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Error != "invalid_alias" || payload.Message != "aliases are 1-32 chars, no whitespace" {
			t.Fatalf("payload = %#v, want public alias grammar", payload)
		}
	})
}

func TestUpdateSettingsSkillsSourcePolicyShapes(t *testing.T) {
	t.Parallel()

	t.Run("Should decode every workspace list override state through the shared handler", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name       string
			body       string
			wantSource settingspkg.OptionalStringList
			wantCustom settingspkg.OptionalStringList
		}{
			{
				name:       "absent",
				body:       `{"override":{"sources":["agents"]}}`,
				wantSource: settingspkg.OptionalStringList{Present: true, Value: []string{"agents"}},
			},
			{
				name:       "null",
				body:       `{"override":{"custom_sources":null}}`,
				wantCustom: settingspkg.OptionalStringList{Present: true, Null: true},
			},
			{
				name:       "empty",
				body:       `{"override":{"custom_sources":[]}}`,
				wantCustom: settingspkg.OptionalStringList{Present: true, Value: []string{}},
			},
			{
				name:       "non-empty",
				body:       `{"override":{"sources":["agents","claude"],"custom_sources":["./team-skills"]}}`,
				wantSource: settingspkg.OptionalStringList{Present: true, Value: []string{"agents", "claude"}},
				wantCustom: settingspkg.OptionalStringList{Present: true, Value: []string{"./team-skills"}},
			},
		}
		for _, testCase := range tests {
			t.Run("Should decode "+testCase.name, func(t *testing.T) {
				t.Parallel()

				service := &stubSettingsService{}
				fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
				response := performRequest(
					t, fixture.Engine, http.MethodPatch,
					"/api/settings/skills?scope=workspace&workspace_id=ws-alpha",
					[]byte(testCase.body),
				)
				if response.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
				}
				override := service.LastUpdateSectionRequest.SkillSourcesOverride
				if override == nil || !reflect.DeepEqual(override.Sources, testCase.wantSource) ||
					!reflect.DeepEqual(override.CustomSources, testCase.wantCustom) {
					t.Fatalf(
						"workspace override = %#v, want sources=%#v custom=%#v",
						override,
						testCase.wantSource,
						testCase.wantCustom,
					)
				}
			})
		}
	})

	t.Run("Should decode the same list override states at exact-profile scope", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name       string
			body       string
			wantSource settingspkg.OptionalStringList
			wantCustom settingspkg.OptionalStringList
		}{
			{
				name:       "absent",
				body:       `{"override":{"sources":["agents"]}}`,
				wantSource: settingspkg.OptionalStringList{Present: true, Value: []string{"agents"}},
			},
			{
				name:       "null",
				body:       `{"override":{"sources":null}}`,
				wantSource: settingspkg.OptionalStringList{Present: true, Null: true},
			},
			{
				name:       "empty",
				body:       `{"override":{"custom_sources":[]}}`,
				wantCustom: settingspkg.OptionalStringList{Present: true, Value: []string{}},
			},
		}
		for _, testCase := range tests {
			t.Run("Should decode "+testCase.name, func(t *testing.T) {
				t.Parallel()

				service := &stubSettingsService{}
				fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
				response := performRequest(
					t, fixture.Engine, http.MethodPatch,
					"/api/settings/skills?scope=profile&profile=helix",
					[]byte(testCase.body),
				)
				if response.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
				}
				override := service.LastUpdateSectionRequest.SkillSourcesOverride
				if override == nil || !reflect.DeepEqual(override.Sources, testCase.wantSource) ||
					!reflect.DeepEqual(override.CustomSources, testCase.wantCustom) {
					t.Fatalf(
						"profile override = %#v, want sources=%#v custom=%#v",
						override,
						testCase.wantSource,
						testCase.wantCustom,
					)
				}
				if service.LastUpdateSectionRequest.ProfileName != "helix" {
					t.Fatalf("profile name = %q, want helix", service.LastUpdateSectionRequest.ProfileName)
				}
			})
		}
	})

	t.Run("Should still accept a full config body at exact-profile scope", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		body := mustJSON(t, contract.UpdateSettingsSkillsRequest{
			Config: contract.SettingsSkillsConfigPayload{
				Enabled: true, Sources: []string{"agents"}, CustomSources: []string{}, PollInterval: "1m",
			},
		})
		response := performRequest(
			t, fixture.Engine, http.MethodPatch, "/api/settings/skills?scope=profile&profile=helix", body,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		if service.LastUpdateSectionRequest.SkillSourcesOverride != nil {
			t.Fatalf(
				"override = %#v, want nil for a config body",
				service.LastUpdateSectionRequest.SkillSourcesOverride,
			)
		}
		if service.LastUpdateSectionRequest.Skills == nil {
			t.Fatal("skills config = nil, want the decoded config payload")
		}
	})

	t.Run("Should reject a forbidden override field at exact-profile scope", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(
			t, fixture.Engine, http.MethodPatch,
			"/api/settings/skills?scope=profile&profile=helix",
			[]byte(`{"override":{"poll_interval":"5s"}}`),
		)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
		}
		var payload contract.SkillSourceValidationErrorResponse
		decodeJSON(t, response.Body.Bytes(), &payload)
		if payload.Error.Code != "workspace_scope_field_forbidden" || payload.Error.Field != "poll_interval" {
			t.Fatalf("profile policy error = %#v", payload)
		}
		if service.ApplySectionCalls != 0 {
			t.Fatalf("ApplySectionCalls = %d, want 0", service.ApplySectionCalls)
		}
	})

	t.Run("Should reject forbidden workspace fields with the portable policy error", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(
			t, fixture.Engine, http.MethodPatch,
			"/api/settings/skills?scope=workspace&workspace_id=ws-alpha",
			[]byte(`{"override":{"sources":["agents"]},"config":{"marketplace":{"registry":"clawhub"}}}`),
		)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
		}
		var payload contract.SkillSourceValidationErrorResponse
		decodeJSON(t, response.Body.Bytes(), &payload)
		if payload.Error.Code != "workspace_scope_field_forbidden" || payload.Error.Field != "marketplace" {
			t.Fatalf("workspace policy error = %#v", payload)
		}
		if service.ApplySectionCalls != 0 {
			t.Fatalf("ApplySectionCalls = %d, want 0", service.ApplySectionCalls)
		}
	})

	t.Run("Should return the exact unknown-source metadata before applying", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		body := mustJSON(t, contract.UpdateSettingsSkillsRequest{
			Config: contract.SettingsSkillsConfigPayload{
				Enabled: true, Sources: []string{"agnets"}, CustomSources: []string{}, PollInterval: "1m",
			},
		})
		response := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/skills", body)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
		}
		var payload contract.SkillSourceValidationErrorResponse
		decodeJSON(t, response.Body.Bytes(), &payload)
		if payload.Error.Code != "unknown_skill_source" || payload.Error.Suggestion != "agents" ||
			!slices.Equal(payload.Error.Valid, []string{"agents", "claude"}) {
			t.Fatalf("unknown source payload = %#v", payload)
		}
		if service.ApplySectionCalls != 0 {
			t.Fatalf("ApplySectionCalls = %d, want 0", service.ApplySectionCalls)
		}
	})

	t.Run("Should keep the full config shape outside workspace scope", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		body := mustJSON(t, contract.UpdateSettingsSkillsRequest{
			Config: contract.SettingsSkillsConfigPayload{
				Enabled:       true,
				Sources:       []string{"agents", "claude"},
				CustomSources: []string{"/team/skills"},
				PollInterval:  "1m",
			},
		})
		response := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/skills?scope=user", body)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		request := service.LastUpdateSectionRequest
		if request.Skills == nil || request.SkillSourcesOverride != nil ||
			!slices.Equal(request.Skills.Sources, []string{"agents", "claude"}) ||
			!slices.Equal(request.Skills.CustomSources, []string{"/team/skills"}) {
			t.Fatalf("user skills request = %#v, want full config shape", request)
		}
	})

	t.Run("Should reject a non-list override", func(t *testing.T) {
		t.Parallel()

		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core", service, nil)
		response := performRequest(
			t, fixture.Engine, http.MethodPatch,
			"/api/settings/skills?scope=workspace&workspace_id=ws-alpha",
			[]byte(`{"override":{"sources":"agents"}}`),
		)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
		}
	})
}

func TestUpdateSettingsSectionHandlersDelegateValidPayloads(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve explicit empty Marketplace config reset semantics", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{
			ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				if req.Marketplace == nil || *req.Marketplace != (compozyconfig.MarketplaceCatalogConfig{}) {
					t.Fatalf("explicit config lost its presence: %#v", req.Marketplace)
				}
				return settingspkg.ApplyResult{Section: req.Section, Scope: req.Scope, Applied: true}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/marketplace",
			[]byte(`{"config":{}}`),
		)
		var payload contract.SettingsApplyResponse
		decodeJSON(t, response.Body.Bytes(), &payload)
		if response.Code != http.StatusOK || !payload.Applied || service.ApplySectionCalls != 1 {
			t.Fatalf("explicit config response=%d %#v; mutations=%d", response.Code, payload, service.ApplySectionCalls)
		}
	})

	t.Run("Should echo the window-manager section with its failed apply receipt", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{
			ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				if !req.WindowManagerPreserveShortcuts || req.WindowManager.Gaps.Inner != 0 {
					t.Fatalf("request lost preservation or zero gap: %#v", req)
				}
				return settingspkg.ApplyResult{
					Section: settingspkg.SectionWindowManager, Scope: settingspkg.ScopeUser,
					Record:     settingspkg.ApplyRecord{ID: "apply-layout", Generation: 7, Lifecycle: lifecycle.Live},
					NextAction: lifecycle.NextActionRetry, Warnings: []string{"Runtime unavailable"},
				}, nil
			},
			GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section:         req.Section,
					Scope:           settingspkg.ScopeUser,
					AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser, settingspkg.ScopeWorkspace},
					WindowManager: &settingspkg.WindowManagerSection{
						Config: compozyconfig.DefaultWindowManagerConfig(),
					},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core", service, nil)
		config := validSettingsWindowManagerConfigPayload()
		config.Gaps.Inner = 0
		response := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/window-manager",
			mustJSON(t, contract.UpdateSettingsWindowManagerRequest{Config: &config, PreserveShortcuts: true}))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", response.Code, response.Body.String())
		}
		var result contract.SettingsWindowManagerMutationResponse
		decodeJSON(t, response.Body.Bytes(), &result)
		if result.Section != contract.SettingsSectionName(settingspkg.SectionWindowManager) ||
			result.Config.HistoryLimit == 0 ||
			result.Apply.Applied ||
			result.Apply.ApplyRecordID != "apply-layout" ||
			result.Apply.NextAction != contract.SettingsApplyNextActionRetry ||
			len(result.Apply.Warnings) != 1 {
			t.Fatalf("mutation response lost section or receipt: %#v", result)
		}
	})

	t.Run("Should expose layout markers only to clients that can read them", func(t *testing.T) {
		t.Parallel()
		const path = "/api/settings/window-manager"
		const media = "application/json; shortcuts=layout-v1"
		const undo = "layout.undo"
		for _, accept := range []string{"application/json", media} {
			t.Run(accept, func(t *testing.T) {
				t.Parallel()
				stored := windowmanager.ShortcutBinding{"layout:meta+KeyZ", "control+alt+KeyU"}
				plain := windowmanager.ShortcutBinding{"meta+KeyZ", "control+alt+KeyU"}
				want := plain
				if accept == media {
					want = stored
				}
				service := &stubSettingsService{
					GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
						config := compozyconfig.DefaultWindowManagerConfig()
						config.Shortcuts[undo] = stored
						return settingspkg.SectionEnvelope{
							Section: req.Section, Scope: settingspkg.ScopeUser,
							WindowManager: &settingspkg.WindowManagerSection{Config: config},
						}, nil
					},
					ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
						if req.WindowManagerPlainShortcuts != (accept != media) ||
							req.WindowManagerShortcuts == nil || !slices.Equal((*req.WindowManagerShortcuts)[undo], want) {
							t.Fatalf("wrong window manager update: %#v", req)
						}
						return settingspkg.ApplyResult{Section: req.Section, Scope: req.Scope, Applied: true}, nil
					},
				}
				fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
				var body []byte
				for _, method := range []string{http.MethodGet, http.MethodPatch} {
					response := testutil.PerformRequestWithHeaders(
						t,
						fixture.Engine,
						method,
						path,
						body,
						map[string]string{"Accept": accept},
					)
					var result contract.SettingsWindowManagerResponse
					decodeJSON(t, response.Body.Bytes(), &result)
					if response.Code != http.StatusOK || !slices.Equal(result.Config.Shortcuts[undo], want) ||
						!slices.Equal(result.EffectiveShortcuts[undo], plain) ||
						(response.Header().Get("Content-Type") == media) != (accept == media) {
						t.Fatalf("%s %s = %d, %s", method, accept, response.Code, response.Body.String())
					}
					body = mustJSON(t, contract.UpdateSettingsWindowManagerRequest{Shortcuts: &result.Config.Shortcuts})
				}
			})
		}
	})

	emptyMutedWorkspaces := []string{}

	tests := []struct {
		name   string
		path   string
		body   any
		assert func(t *testing.T, req settingspkg.SectionUpdateRequest)
	}{
		{
			name: "general",
			path: "/api/settings/general",
			body: contract.UpdateSettingsGeneralRequest{
				Config: contract.SettingsGeneralConfigPayload{
					ProviderFallbackOnLimit: new(false),
					ProviderFallbackMinWait: new("2m"),
					NativeAppsOperatorQuiet: new("7s"),
					NativeAppsActionTimeout: new("1m"),
					Limits:                  contract.SettingsLimitsPayload{MaxConcurrentAgents: 2},
					Permissions: contract.SettingsPermissionsPayload{
						Mode: contract.SettingsPermissionModeApproveReads,
					},
					SessionTimeout: "30m",
					HTTP:           contract.SettingsHTTPPayload{Host: "127.0.0.1", Port: 2123},
					Daemon:         contract.SettingsDaemonPayload{Socket: "/tmp/compozy.sock"},
					Terminal:       validSettingsTerminalPayload(),
				},
			},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.General == nil || req.General.Limits.MaxConcurrentAgents != 2 {
					t.Fatalf("req.General = %#v, want populated general settings", req.General)
				}
				g := req.General
				if g.ProviderFallbackOnLimit == nil || *g.ProviderFallbackOnLimit ||
					g.ProviderFallbackMinWait == nil || *g.ProviderFallbackMinWait != 2*time.Minute ||
					g.NativeAppsOperatorQuiet == nil || *g.NativeAppsOperatorQuiet != 7*time.Second ||
					g.NativeAppsActionTimeout == nil || *g.NativeAppsActionTimeout != time.Minute {
					t.Fatalf("general controls = %+v", g)
				}
			},
		},
		{
			name: "Should forward a profile-scoped persona request",
			path: "/api/settings/persona?scope=profile&profile=marketing",
			body: contract.UpdateSettingsPersonaRequest{Config: contract.SettingsDefaultsPayload{
				Agent: "coder", Provider: "openai", Model: " gpt-5.6-terra ", ReasoningEffort: "high",
			}},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.Persona == nil || req.Persona.Agent != "coder" || req.ProfileName != "marketing" ||
					req.Persona.Model != "gpt-5.6-terra" || req.Persona.ReasoningEffort != "high" {
					t.Fatalf("req = %#v, want profile persona payload", req)
				}
			},
		},
		{
			name: "roles",
			path: "/api/settings/roles",
			body: contract.UpdateSettingsRolesRequest{
				Config: validSettingsRolesConfigPayload(),
			},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.Roles == nil ||
					req.Roles.ActionReview == nil || req.Roles.ActionReview.Model != "review-model" ||
					req.Roles.ActionReview.ReasoningEffort != "high" || !req.Roles.ActionReview.Enabled ||
					req.Roles.Background == nil || req.Roles.Background.Enabled || req.Roles.Background.Provider != "codex" ||
					len(req.Roles.AutoTitle.FallbackChain) != 1 ||
					req.Roles.AutoTitle.FallbackChain[0].Model != "gpt-5-mini" {
					t.Fatalf("req.Roles = %#v, want complete role settings", req.Roles)
				}
			},
		},
		{
			name: "skills",
			path: "/api/settings/skills",
			body: contract.UpdateSettingsSkillsRequest{
				Config: contract.SettingsSkillsConfigPayload{
					Enabled:      true,
					PollInterval: "1m",
				},
			},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.Skills == nil || req.Skills.PollInterval != time.Minute {
					t.Fatalf("req.Skills = %#v, want populated skills config", req.Skills)
				}
			},
		},
		{
			name: "automation",
			path: "/api/settings/automation",
			body: contract.UpdateSettingsAutomationRequest{
				Config: contract.SettingsAutomationConfigPayload{
					PrechecksEnabled:       new(false),
					PrechecksMaxConcurrent: new(11),
					Enabled:                true,
					Timezone:               "UTC",
					MaxConcurrentJobs:      2,
					DefaultFireLimit:       automationmodel.FireLimitConfig{Max: 5, Window: "1m"},
				},
			},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.Automation == nil || req.Automation.DefaultFireLimit.Max != 5 {
					t.Fatalf("req.Automation = %#v, want populated automation config", req.Automation)
				}
				a := req.Automation
				if a.PrechecksEnabled == nil || *a.PrechecksEnabled || a.PrechecksMaxConcurrent == nil ||
					*a.PrechecksMaxConcurrent != 11 || a.PrechecksMinInterval != nil || a.PrechecksTimeout != nil ||
					a.PrechecksFailureThreshold != nil {
					t.Fatalf("precheck patch = %+v", a)
				}
			},
		},

		{
			name: "Should delegate window-manager config",
			path: "/api/settings/window-manager",
			body: contract.UpdateSettingsWindowManagerRequest{
				Config: new(validSettingsWindowManagerConfigPayload()),
			},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.WindowManager == nil ||
					req.WindowManager.HistoryLimit != 77 ||
					req.WindowManager.NavStackLimit != 66 ||
					req.WindowManager.ClosedEntryLimit != 18 ||
					req.WindowManager.Gaps.Inner != 12 ||
					!reflect.DeepEqual(
						req.WindowManager.Shortcuts["desktop.switch.next"],
						windowmanager.ShortcutBinding{"Meta+ArrowRight"},
					) {
					t.Fatalf("req.WindowManager = %#v, want complete window-manager config", req.WindowManager)
				}
			},
		},
		{
			name: "Should delegate partial command-palette controls",
			path: "/api/settings/cmd-palette",
			body: contract.UpdateSettingsCmdPaletteRequest{
				FallbackAgentEnabled: new(false),
			},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.CmdPalette == nil || req.CmdPalette.FallbackAgentEnabled == nil ||
					*req.CmdPalette.FallbackAgentEnabled || req.CmdPalette.Personalization != nil {
					t.Fatalf("req.CmdPalette = %#v, want fallback false only", req.CmdPalette)
				}
			},
		},
		{
			name: "Should preserve profile attention mutes when omitted",
			path: "/api/settings/attention?scope=profile&profile=marketing",
			body: contract.UpdateSettingsAttentionRequest{Config: contract.UpdateSettingsAttentionPayload{
				Toasts: true,
				Sound:  true,
			}},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.Attention == nil || req.Scope != settingspkg.ScopeProfile ||
					req.ProfileName != "marketing" || req.ReplaceAttentionWorkspaceMutes {
					t.Fatalf("req = %#v, want profile attention update preserving mutes", req)
				}
			},
		},
		{
			name: "Should replace profile attention mutes with an explicit empty list",
			path: "/api/settings/attention?scope=profile&profile=marketing",
			body: contract.UpdateSettingsAttentionRequest{Config: contract.UpdateSettingsAttentionPayload{
				Toasts:          true,
				Sound:           true,
				MutedWorkspaces: &emptyMutedWorkspaces,
			}},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.Attention == nil || !req.ReplaceAttentionWorkspaceMutes ||
					req.Attention.MutedWorkspaces == nil || len(req.Attention.MutedWorkspaces) != 0 {
					t.Fatalf("req = %#v, want explicit empty attention mute replacement", req)
				}
			},
		},
		{
			name: "observability",
			path: "/api/settings/observability",
			body: contract.UpdateSettingsObservabilityRequest{
				Config: contract.SettingsObservabilityConfigPayload{
					Enabled:        true,
					RetentionDays:  7,
					MaxGlobalBytes: 4096,
					Transcripts: contract.SettingsObservabilityTranscriptPayload{
						Enabled:            true,
						SegmentBytes:       2048,
						MaxBytesPerSession: 8192,
					},
				},
			},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.Observability == nil || req.Observability.RetentionDays != 7 {
					t.Fatalf("req.Observability = %#v, want populated observability config", req.Observability)
				}
			},
		},
		{
			name: "hooks extensions",
			path: "/api/settings/hooks-extensions",
			body: contract.UpdateSettingsHooksExtensionsRequest{
				Config: contract.SettingsExtensionsConfigPayload{
					Trust: contract.SettingsExtensionTrustPayload{AllowUnverified: true},
					Sources: contract.SettingsExtensionSourcesPayload{
						GitHub: contract.SettingsExtensionGitHubSourcePayload{
							Enabled: true,
							BaseURL: "https://extensions.example",
						},
						Git: contract.SettingsExtensionGitSourcePayload{Enabled: true},
					},
					Dev: contract.SettingsExtensionDevPayload{WatchInterval: "2s"},
					Resources: contract.SettingsExtensionResourcesPayload{
						AllowedKinds: []string{"tool"},
						MaxScope:     resources.ResourceScopeKindWorkspace,
						SnapshotRateLimit: contract.SettingsExtensionRateLimitPayload{
							Requests: 10,
							Window:   "1m",
							Queue:    2,
						},
						OperatorWriteRateLimit: contract.SettingsExtensionRateLimitPayload{
							Requests: 20,
							Window:   "1m",
							Queue:    4,
						},
					},
				},
			},
			assert: func(t *testing.T, req settingspkg.SectionUpdateRequest) {
				t.Helper()
				if req.HooksExtensions == nil ||
					req.HooksExtensions.Resources.MaxScope != resources.ResourceScopeKindWorkspace ||
					!req.HooksExtensions.Trust.AllowUnverified {
					t.Fatalf("req.HooksExtensions = %#v, want populated extensions config", req.HooksExtensions)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubSettingsService{
				UpdateSectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.MutationResult, error) {
					return settingspkg.MutationResult{
						Section:  req.Section,
						Scope:    req.Scope,
						Behavior: settingspkg.MutationBehaviorAppliedNow,
						Applied:  true,
					}, nil
				},
				GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
					switch req.Section {
					case settingspkg.SectionWindowManager:
						return settingspkg.SectionEnvelope{
							Section: req.Section,
							Scope:   settingspkg.ScopeUser,
							AvailableScopes: []settingspkg.ScopeKind{
								settingspkg.ScopeUser,
								settingspkg.ScopeWorkspace,
							},
							WindowManager: &settingspkg.WindowManagerSection{
								Config: compozyconfig.DefaultWindowManagerConfig(),
							},
						}, nil
					case settingspkg.SectionCmdPalette:
						return settingspkg.SectionEnvelope{
							Section: req.Section,
							Scope:   settingspkg.ScopeUser,
							AvailableScopes: []settingspkg.ScopeKind{
								settingspkg.ScopeUser,
								settingspkg.ScopeWorkspace,
							},
							CmdPalette: &settingspkg.CmdPaletteSection{
								FallbackAgentEnabled: false,
								Personalization:      false,
							},
						}, nil
					case settingspkg.SectionSkills:
						return settingspkg.SectionEnvelope{
							Section: req.Section,
							Scope:   req.Scope,
							AvailableScopes: []settingspkg.ScopeKind{
								settingspkg.ScopeUser,
								settingspkg.ScopeProfile,
								settingspkg.ScopeWorkspace,
								settingspkg.ScopeAgent,
							},
							Skills: &settingspkg.SkillsSection{Config: compozyconfig.SkillsConfig{}},
						}, nil
					default:
						return settingspkg.SectionEnvelope{}, nil
					}
				},
			}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

			resp := performRequest(t, fixture.Engine, http.MethodPatch, tc.path, mustJSON(t, tc.body))
			if got, want := resp.Code, http.StatusOK; got != want {
				t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
			}
			tc.assert(t, service.LastUpdateSectionRequest)
		})
	}
}

func validSettingsWindowManagerConfigPayload() contract.SettingsWindowManagerConfigPayload {
	return contract.SettingsWindowManagerConfigPayload{
		NewWindowPolicy:     contract.SettingsWindowNewPolicyBesideFocus,
		SmallViewportPolicy: contract.SettingsWindowSmallViewportPolicyReject,
		FocusPolicy:         contract.SettingsWindowFocusPolicyDirectional,
		FocusWrap:           true,
		FocusFollowsPointer: true,
		SwapModifier:        contract.SettingsWindowDragModifierMeta,
		HistoryLimit:        77,
		NavStackLimit:       66,
		ClosedEntryLimit:    18,
		DesktopTransition:   contract.SettingsWindowDesktopTransitionCrossfade,
		Gaps: contract.SettingsWindowManagerGapsPayload{
			Inner:  12,
			Top:    18,
			Right:  14,
			Bottom: 16,
			Left:   20,
		},
		Shortcuts: map[string]windowmanager.ShortcutBinding{
			"desktop.switch.next": {"Meta+ArrowRight"},
			"window.focus.left":   {"Alt+ArrowLeft"},
		},
		GlobalShortcuts: map[string]string{
			windowmanager.DefaultGlobalSummonCommandID: windowmanager.DefaultGlobalSummonChord,
		},
	}
}

func validSettingsTerminalPayload() contract.SettingsTerminalPayload {
	terminal := compozyconfig.DefaultTerminalConfig()
	return contract.SettingsTerminalPayload{
		DefaultShell:           terminal.DefaultShell,
		ShellIntegration:       terminal.ShellIntegration,
		ScrollbackBytes:        terminal.ScrollbackBytes,
		DetachedTTL:            terminal.DetachedTTL.String(),
		ExitRetention:          terminal.ExitRetention.String(),
		Recording:              terminal.Recording,
		RecordingRetentionDays: terminal.RecordingRetentionDays,
		MaxPerWorkspace:        terminal.MaxPerWorkspace,
		MaxPerDaemon:           terminal.MaxPerDaemon,
		MaxSubscribers:         terminal.MaxSubscribers,
	}
}

func validSettingsRolesConfigPayload() contract.SettingsRolesConfigPayload {
	role := func(model string) contract.SettingsRoleConfigPayload {
		return contract.SettingsRoleConfigPayload{
			Enabled:         true,
			Provider:        "anthropic",
			Model:           model,
			ReasoningEffort: "high",
			FallbackChain: []contract.SettingsRoleFallbackPayload{{
				Provider: "openai", Model: "gpt-5-mini", ReasoningEffort: "medium",
			}},
		}
	}
	return contract.SettingsRolesConfigPayload{
		AutoTitle: role("claude-haiku"),
		ActionReview: &contract.SettingsBackgroundRolePayload{
			Enabled:         true,
			Model:           " review-model ",
			ReasoningEffort: "high",
		},
		Background: &contract.SettingsBackgroundRolePayload{Enabled: false, Provider: " codex "},
	}
}

func TestSettingsCollectionHandlersDelegateValidPayloads(t *testing.T) {
	t.Parallel()

	readOnly := true
	inputRate := 1.0
	outputRate := 2.0
	cacheReadRate := 0.5
	cacheWriteRate := 3.0
	reasoningRate := 4.0
	tests := []struct {
		name           string
		method         string
		path           string
		body           any
		assert         func(t *testing.T, service *stubSettingsService)
		assertResponse func(t *testing.T, resp *httptest.ResponseRecorder)
	}{
		{
			name:   "list providers",
			method: http.MethodGet,
			path:   "/api/settings/providers",
			assert: func(t *testing.T, service *stubSettingsService) {
				t.Helper()
				if service.LastListCollectionRequest.Collection != settingspkg.CollectionProviders {
					t.Fatalf("Collection = %q, want providers", service.LastListCollectionRequest.Collection)
				}
			},
			assertResponse: func(t *testing.T, resp *httptest.ResponseRecorder) {
				t.Helper()
				var payload contract.SettingsProvidersResponse
				testutil.DecodeJSONResponse(t, resp, &payload)
				if len(payload.Providers) != 1 || payload.Providers[0].Name != "openai" {
					t.Fatalf("providers payload = %#v, want openai provider", payload)
				}
				model := payload.Providers[0].Settings.Models.Curated[0]
				if model.CostInputPerMillion == nil || *model.CostInputPerMillion != inputRate ||
					model.CostOutputPerMillion == nil || *model.CostOutputPerMillion != outputRate ||
					model.CostCacheReadPerMillion == nil || *model.CostCacheReadPerMillion != cacheReadRate ||
					model.CostCacheWritePerMillion == nil || *model.CostCacheWritePerMillion != cacheWriteRate ||
					model.CostReasoningPerMillion == nil || *model.CostReasoningPerMillion != reasoningRate {
					t.Fatalf("providers payload five-rate pricing = %#v", model)
				}
			},
		},
		{
			name:   "list cached mcp servers",
			method: http.MethodGet,
			path:   "/api/settings/mcp-servers?scope=user&status=cached",
			assert: func(t *testing.T, service *stubSettingsService) {
				t.Helper()
				req := service.LastListCollectionRequest
				if !req.CachedRuntimeStatus || !req.RefreshRuntimeStatus {
					t.Fatalf("cached list request = %+v", req)
				}
			},
			assertResponse: assertSettingsMCPList,
		},
		{
			name:   "list mcp servers",
			method: http.MethodGet,
			path:   "/api/settings/mcp-servers?scope=workspace&workspace_id=ws-1",
			assert: func(t *testing.T, service *stubSettingsService) {
				t.Helper()
				if service.LastListCollectionRequest.CachedRuntimeStatus ||
					service.LastListCollectionRequest.RefreshRuntimeStatus ||
					service.LastListCollectionRequest.Collection != settingspkg.CollectionMCPServers ||
					service.LastListCollectionRequest.Scope != settingspkg.ScopeWorkspace ||
					service.LastListCollectionRequest.WorkspaceID != "ws-1" {
					t.Fatalf("LastListCollectionRequest = %#v", service.LastListCollectionRequest)
				}
			},
			assertResponse: assertSettingsMCPList,
		},

		{
			name:   "list hooks",
			method: http.MethodGet,
			path:   "/api/settings/hooks",
			assert: func(t *testing.T, service *stubSettingsService) {
				t.Helper()
				if service.LastListCollectionRequest.Collection != settingspkg.CollectionHooks {
					t.Fatalf("Collection = %q, want hooks", service.LastListCollectionRequest.Collection)
				}
			},
			assertResponse: func(t *testing.T, resp *httptest.ResponseRecorder) {
				t.Helper()
				var payload contract.SettingsHooksResponse
				testutil.DecodeJSONResponse(t, resp, &payload)
				if len(payload.Hooks) != 1 || payload.Hooks[0].Name != "capture" {
					t.Fatalf("hooks payload = %#v, want capture hook", payload)
				}
			},
		},
		{
			name:   "Should update only the provider compaction window",
			method: http.MethodPut,
			path:   "/api/settings/providers/claude",
			body: contract.PutSettingsProviderRequest{
				Settings: contract.SettingsProviderWritePayload{AutoCompactWindow: new(200000)},
			},
			assert: func(t *testing.T, service *stubSettingsService) {
				t.Helper()
				provider := service.LastPutCollectionRequest.Provider
				if provider == nil || provider.AutoCompactWindow == nil || *provider.AutoCompactWindow != 200000 {
					t.Fatalf("provider compaction update = %+v", provider)
				}
			},
			assertResponse: assertAppliedSettingsMutation,
		},
		{
			name:   "put provider",
			method: http.MethodPut,
			path:   "/api/settings/providers/openai",
			body: contract.PutSettingsProviderRequest{
				Settings: contract.SettingsProviderWritePayload{
					Command:      "codex",
					AuthLoginCmd: new("codex login --token raw-login-secret"),
					Models: &contract.SettingsProviderModelsPayload{
						Default: "gpt-5.4",
						Curated: []contract.SettingsProviderModelPayload{
							{
								ID:                       "gpt-5.4",
								DisplayName:              "GPT-5.4",
								SupportsReasoning:        new(true),
								ReasoningEfforts:         []contract.ReasoningEffort{"low", "high"},
								DefaultReasoningEffort:   "high",
								CostInputPerMillion:      new(1.0),
								CostOutputPerMillion:     new(2.0),
								CostCacheReadPerMillion:  new(0.5),
								CostCacheWritePerMillion: new(3.0),
								CostReasoningPerMillion:  new(4.0),
							},
							{ID: "gpt-5.4-mini", DisplayName: "GPT-5.4 Mini"},
						},
					},
					CredentialSlots: []contract.SettingsProviderCredentialSlotPayload{
						{
							Name:      "api_key",
							TargetEnv: "OPENAI_API_KEY",
							SecretRef: "env:OPENAI_API_KEY",
							Kind:      "api_key",
							Required:  true,
						},
					},
				},
				ModelCuration: &contract.ProviderModelCurationRequest{
					ModelID:                "gpt-5.4",
					DefaultReasoningEffort: new(modelcatalog.ReasoningEffortMax),
				},
			},
			assert: func(t *testing.T, service *stubSettingsService) {
				t.Helper()
				if service.LastPutCollectionRequest.Provider == nil ||
					service.LastPutCollectionRequest.Provider.Models.Default != "gpt-5.4" {
					t.Fatalf("LastPutCollectionRequest.Provider = %#v", service.LastPutCollectionRequest.Provider)
				}
				if got := service.LastPutCollectionRequest.Provider.AuthLoginCmd; got != "codex login --token raw-login-secret" ||
					!service.LastPutCollectionRequest.Provider.AuthLoginCmdSet {
					t.Fatalf(
						"Provider write-only login input = %q (set=%t)",
						got,
						service.LastPutCollectionRequest.Provider.AuthLoginCmdSet,
					)
				}
				if got := service.LastPutCollectionRequest.Provider.Models.Curated; len(got) != 2 ||
					got[0].ID != "gpt-5.4" ||
					got[1].ID != "gpt-5.4-mini" {
					t.Fatalf("Provider.Models.Curated = %#v", got)
				}
				model := service.LastPutCollectionRequest.Provider.Models.Curated[0]
				if model.SupportsReasoning == nil || !*model.SupportsReasoning {
					t.Fatalf(
						"Provider.Models.Curated[0].SupportsReasoning = %#v, want true",
						model.SupportsReasoning,
					)
				}
				if got, want := model.DefaultReasoningEffort, "high"; got != want {
					t.Fatalf("Provider.Models.Curated[0].DefaultReasoningEffort = %q, want %q", got, want)
				}
				if model.CostInputPerMillion == nil || *model.CostInputPerMillion != 1 ||
					model.CostOutputPerMillion == nil || *model.CostOutputPerMillion != 2 ||
					model.CostCacheReadPerMillion == nil || *model.CostCacheReadPerMillion != 0.5 ||
					model.CostCacheWritePerMillion == nil || *model.CostCacheWritePerMillion != 3 ||
					model.CostReasoningPerMillion == nil || *model.CostReasoningPerMillion != 4 {
					t.Fatalf("Provider.Models.Curated[0] five-rate pricing = %#v", model)
				}
				curation := service.LastPutCollectionRequest.ProviderModelCuration
				if curation == nil || curation.ProviderID != "openai" || curation.ModelID != "gpt-5.4" {
					t.Fatalf("ProviderModelCuration = %#v", curation)
				}
				if curation.DefaultReasoningEffort == nil ||
					*curation.DefaultReasoningEffort != modelcatalog.ReasoningEffortMax {
					t.Fatalf(
						"ProviderModelCuration.DefaultReasoningEffort = %v, want max",
						curation.DefaultReasoningEffort,
					)
				}
			},
			assertResponse: assertAppliedSettingsMutation,
		},

		{
			name:   "put hook",
			method: http.MethodPut,
			path:   "/api/settings/hooks/capture",
			body: contract.PutSettingsHookRequest{
				Declaration: contract.SettingsHookDeclarationPayload{
					Name:         "capture",
					Event:        hookspkg.HookToolPreCall,
					Mode:         hookspkg.HookModeAsync,
					ExecutorKind: hookspkg.HookExecutorSubprocess,
					Command:      "/bin/capture",
					Matcher: hookspkg.HookMatcher{
						ToolID:       "compozy__read",
						ToolReadOnly: &readOnly,
					},
				},
			},
			assert: func(t *testing.T, service *stubSettingsService) {
				t.Helper()
				if service.LastPutCollectionRequest.Hook == nil ||
					service.LastPutCollectionRequest.Hook.Name != "capture" {
					t.Fatalf("LastPutCollectionRequest.Hook = %#v", service.LastPutCollectionRequest.Hook)
				}
			},
			assertResponse: assertAppliedSettingsMutation,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubSettingsService{
				ListCollectionFn: func(_ context.Context, req settingspkg.CollectionRequest) (settingspkg.CollectionEnvelope, error) {
					envelope := settingspkg.CollectionEnvelope{
						Collection:      req.Collection,
						Scope:           req.Scope,
						WorkspaceID:     req.WorkspaceID,
						AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser, settingspkg.ScopeWorkspace},
					}
					switch req.Collection {
					case settingspkg.CollectionProviders:
						envelope.Providers = []settingspkg.ProviderItem{
							{
								Name: "openai",
								Settings: settingspkg.ProviderSettings{
									Command: "codex",
									Models: compozyconfig.ProviderModelsConfig{
										Default: "gpt-5.4",
										Curated: []compozyconfig.ProviderModelConfig{{
											ID:                       "gpt-5.4",
											CostInputPerMillion:      &inputRate,
											CostOutputPerMillion:     &outputRate,
											CostCacheReadPerMillion:  &cacheReadRate,
											CostCacheWritePerMillion: &cacheWriteRate,
											CostReasoningPerMillion:  &reasoningRate,
										}},
									},
									CredentialSlots: []compozyconfig.ProviderCredentialSlot{
										{
											Name:      "api_key",
											TargetEnv: "OPENAI_API_KEY",
											SecretRef: "env:OPENAI_API_KEY",
											Kind:      "api_key",
											Required:  true,
										},
									},
								},
								CommandAvailable: true,
								SourceMetadata: settingspkg.SourceMetadata{
									EffectiveSource: settingspkg.SourceRef{
										Kind:  settingspkg.SourceKindGlobalConfig,
										Scope: settingspkg.ScopeUser,
									},
									AvailableTargets: []settingspkg.WriteTargetKind{
										settingspkg.WriteTargetGlobalConfig,
									},
								},
							},
						}
					case settingspkg.CollectionMCPServers:
						envelope.MCPServers = []settingspkg.MCPServerItem{{
							Name:        "memory",
							Command:     "memoryd",
							Scope:       req.Scope,
							WorkspaceID: req.WorkspaceID,
							SourceMetadata: settingspkg.SourceMetadata{
								EffectiveSource: settingspkg.SourceRef{
									Kind:        settingspkg.SourceKindWorkspaceMCPSidecar,
									Scope:       req.Scope,
									WorkspaceID: req.WorkspaceID,
								},
								AvailableTargets: []settingspkg.WriteTargetKind{
									settingspkg.WriteTargetWorkspaceMCPSidecar,
								},
							},
						}}
					case settingspkg.CollectionHooks:
						envelope.Hooks = []settingspkg.HookItem{{
							Name: "capture",
							Declaration: hookspkg.HookDecl{
								Name:         "capture",
								Event:        hookspkg.HookToolPreCall,
								Mode:         hookspkg.HookModeAsync,
								ExecutorKind: hookspkg.HookExecutorSubprocess,
								Command:      "/bin/capture",
								Matcher:      hookspkg.HookMatcher{ToolID: "compozy__read"},
							},
							SourceMetadata: settingspkg.SourceMetadata{
								EffectiveSource: settingspkg.SourceRef{
									Kind:  settingspkg.SourceKindGlobalConfig,
									Scope: settingspkg.ScopeUser,
								},
								AvailableTargets: []settingspkg.WriteTargetKind{
									settingspkg.WriteTargetGlobalConfig,
								},
							},
						}}
					}
					return envelope, nil
				},
				PutCollectionItemFn: func(_ context.Context, req settingspkg.CollectionItemPutRequest) (settingspkg.MutationResult, error) {
					return settingspkg.MutationResult{
						Section:  settingspkg.SectionName(req.Collection),
						Scope:    req.Scope,
						Behavior: settingspkg.MutationBehaviorAppliedNow,
						Applied:  true,
					}, nil
				},
			}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

			var body []byte
			if tc.body != nil {
				body = mustJSON(t, tc.body)
			}
			resp := performRequest(t, fixture.Engine, tc.method, tc.path, body)
			if got, want := resp.Code, http.StatusOK; got != want {
				t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
			}
			tc.assertResponse(t, resp)
			tc.assert(t, service)
		})
	}
}

func assertSettingsMCPList(t *testing.T, resp *httptest.ResponseRecorder) {
	t.Helper()
	var payload contract.SettingsMCPServersResponse
	testutil.DecodeJSONResponse(t, resp, &payload)
	if len(payload.MCPServers) != 1 || payload.MCPServers[0].Name != "memory" {
		t.Fatalf("mcp servers payload = %#v, want memory server", payload)
	}
}

func assertAppliedSettingsMutation(t *testing.T, resp *httptest.ResponseRecorder) {
	t.Helper()

	var payload contract.SettingsApplyResponse
	testutil.DecodeJSONResponse(t, resp, &payload)
	if !payload.Applied || payload.Lifecycle != contract.SettingsApplyLifecycleLive {
		t.Fatalf("settings mutation payload = %#v, want live", payload)
	}
}

func TestPutSettingsProviderPreservesModelCurationDiagnostics(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		code string
	}{
		{name: "Should preserve model_not_found", code: diagnosticcontract.CodeModelNotFound},
		{
			name: "Should preserve reasoning_effort_unsupported",
			code: diagnosticcontract.CodeReasoningEffortUnsupported,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cause := errors.New("provider model curation rejected")
			item := diagnostics.NewItem(diagnostics.ItemSpec{
				ID:            "provider.models." + tc.code,
				Code:          tc.code,
				Category:      diagnosticcontract.CategoryProvider,
				Title:         "Provider model curation rejected",
				Message:       cause.Error(),
				Severity:      diagnosticcontract.SeverityError,
				DataFreshness: diagnosticcontract.FreshnessLive,
			})
			service := &stubSettingsService{
				ApplyCollectionFn: func(
					context.Context,
					settingspkg.CollectionItemPutRequest,
				) (settingspkg.ApplyResult, error) {
					return settingspkg.ApplyResult{}, diagnostics.NewStructuredError(item, cause)
				},
			}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			body := mustJSON(t, contract.PutSettingsProviderRequest{
				Settings: contract.SettingsProviderWritePayload{Command: "claude-acp"},
				ModelCuration: &contract.ProviderModelCurationRequest{
					ModelID: "claude-sonnet-5",
				},
			})
			resp := performRequest(
				t,
				fixture.Engine,
				http.MethodPut,
				"/api/settings/providers/claude",
				body,
			)
			if got, want := resp.Code, http.StatusUnprocessableEntity; got != want {
				t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
			}
			var payload contract.ErrorPayload
			testutil.DecodeJSONResponse(t, resp, &payload)
			if payload.Diagnostic == nil || payload.Diagnostic.Code != tc.code {
				t.Fatalf("diagnostic = %#v, want code %q", payload.Diagnostic, tc.code)
			}
		})
	}
}

func TestSettingsCollectionMutationHandlersRejectInvalidPayloads(t *testing.T) {
	t.Parallel()

	readOnly := true
	tests := []struct {
		name              string
		method            string
		path              string
		body              []byte
		want              string
		expectPutCalls    int
		expectDeleteCalls int
	}{
		{
			name:   "provider missing settings",
			method: http.MethodPut,
			path:   "/api/settings/providers/openai",
			body:   []byte(`{}`),
			want:   "provider.settings is required",
		},
		{
			name:   "mcp server missing body",
			method: http.MethodPut,
			path:   "/api/settings/mcp-servers/server-a",
			body:   []byte(`{}`),
			want:   "mcp-servers.server is required",
		},

		{
			name:   "hook missing declaration",
			method: http.MethodPut,
			path:   "/api/settings/hooks/capture",
			body:   []byte(`{}`),
			want:   "hooks.declaration is required",
		},
		{
			name:   "delete invalid target",
			method: http.MethodDelete,
			path:   "/api/settings/mcp-servers/server-a?target=invalid",
			want:   "settings.target must be one of",
		},
		{
			name:   "hook invalid timeout",
			method: http.MethodPut,
			path:   "/api/settings/hooks/capture",
			body: mustJSON(t, contract.PutSettingsHookRequest{
				Declaration: contract.SettingsHookDeclarationPayload{
					Name:         "capture",
					Event:        hookspkg.HookToolPreCall,
					Mode:         hookspkg.HookModeAsync,
					ExecutorKind: hookspkg.HookExecutorSubprocess,
					Command:      "/bin/capture",
					Timeout:      "bad",
					Matcher: hookspkg.HookMatcher{
						ToolID:       "compozy__read",
						ToolReadOnly: &readOnly,
					},
				},
			}),
			want: "hooks.declaration.timeout",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

			resp := performRequest(t, fixture.Engine, tc.method, tc.path, tc.body)
			if got, want := resp.Code, http.StatusBadRequest; got != want {
				t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
			}
			if service.PutCollectionItemCalls != 0 {
				t.Fatalf("PutCollectionItemCalls = %d, want 0", service.PutCollectionItemCalls)
			}
			if service.DeleteItemCalls != 0 {
				t.Fatalf("DeleteItemCalls = %d, want 0", service.DeleteItemCalls)
			}

			var payload contract.ErrorPayload
			decodeJSON(t, resp.Body.Bytes(), &payload)
			if !strings.Contains(payload.Error, tc.want) {
				t.Fatalf("payload.Error = %q, want substring %q", payload.Error, tc.want)
			}
		})
	}
}

func TestSettingsRemainingReadAndDeleteHandlers(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve the client profile without changing settings ownership", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{
			GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				if string(req.ClientProfile.ID) != "profile-marketing" || req.ClientProfile.Name != "marketing" ||
					req.Scope != settingspkg.ScopeUser ||
					req.ProfileName != "" {
					t.Fatalf("section request = %#v, want user settings with marketing client profile", req)
				}
				return settingspkg.SectionEnvelope{
					Section: settingspkg.SectionWindowManager,
					Scope:   settingspkg.ScopeUser,
					WindowManager: &settingspkg.WindowManagerSection{
						Config: compozyconfig.DefaultWindowManagerConfig(),
					},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		response := performRequest(t, fixture.Engine, http.MethodGet,
			"/api/settings/window-manager?scope=user&client_id=client:marketing&client_profile=marketing", nil)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "config") {
			t.Fatalf("response = %d %s", response.Code, response.Body.String())
		}
	})

	t.Run("Should serve daemon keymaps with empty window-manager overrides [IT-015 GET]", func(t *testing.T) {
		t.Parallel()

		config := compozyconfig.DefaultWindowManagerConfig()
		config.Shortcuts = nil
		service := &stubSettingsService{
			GetSectionFn: func(
				_ context.Context,
				req settingspkg.SectionRequest,
			) (settingspkg.SectionEnvelope, error) {
				if req.Section != settingspkg.SectionWindowManager {
					return settingspkg.SectionEnvelope{}, errors.New("unexpected section")
				}
				return settingspkg.SectionEnvelope{
					Section:         settingspkg.SectionWindowManager,
					Scope:           settingspkg.ScopeUser,
					AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
					WindowManager: &settingspkg.WindowManagerSection{
						Config: config,
					},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/api/settings/window-manager",
			nil,
		)
		if got, want := resp.Code, http.StatusOK; got != want {
			t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
		}

		var payload contract.SettingsWindowManagerResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if payload.Config.Shortcuts == nil {
			t.Fatalf("config.shortcuts = nil, want empty object; body=%s", resp.Body.String())
		}
		if got := len(payload.Config.Shortcuts); got != 0 {
			t.Fatalf("len(config.shortcuts) = %d, want 0", got)
		}
		if payload.Defaults == nil || payload.EffectiveShortcuts == nil ||
			!reflect.DeepEqual(payload.Defaults, payload.EffectiveShortcuts) {
			t.Fatalf(
				"defaults/effective = %#v/%#v, want equal daemon keymaps",
				payload.Defaults,
				payload.EffectiveShortcuts,
			)
		}

		var wire struct {
			Config      map[string]json.RawMessage `json:"config"`
			Defaults    map[string]json.RawMessage `json:"defaults"`
			Diagnostics json.RawMessage            `json:"diagnostics"`
			Effective   map[string]json.RawMessage `json:"effective_shortcuts"`
		}
		decodeJSON(t, resp.Body.Bytes(), &wire)
		for _, key := range []string{"raise_on_focus", "drag_away_policy", "group_move_modifier", "snap", "bindings"} {
			if _, exists := wire.Config[key]; exists {
				t.Errorf("config.%s still appears in the response", key)
			}
		}

		if got, want := string(wire.Diagnostics), "[]"; got != want {
			t.Errorf("diagnostics = %s, want %s", got, want)
		}
		for field, shortcuts := range map[string]map[string]json.RawMessage{
			"defaults":  wire.Defaults,
			"effective": wire.Effective,
		} {
			if got, want := string(shortcuts["layout.arrange.grid"]), "[]"; got != want {
				t.Errorf("%s[layout.arrange.grid] = %s, want %s", field, got, want)
			}
		}
	})

	service := &stubSettingsService{
		GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
			envelope := settingspkg.SectionEnvelope{
				Section:         req.Section,
				Scope:           req.Scope,
				WorkspaceID:     req.WorkspaceID,
				AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
			}
			switch req.Section {
			case settingspkg.SectionRoles:
				roles := compozyconfig.DefaultRolesConfig()
				roles.AutoTitle.FallbackChain = []compozyconfig.RoleFallback{{
					Provider: "openai", Model: "gpt-5-mini", ReasoningEffort: "medium",
				}}
				envelope.Roles = &settingspkg.RolesSection{Config: roles}
			case settingspkg.SectionSkills:
				envelope.Skills = &settingspkg.SkillsSection{
					Config: compozyconfig.SkillsConfig{
						Enabled:      true,
						PollInterval: time.Minute,
					},
				}
			case settingspkg.SectionAutomation:
				envelope.Automation = &settingspkg.AutomationSection{
					Config: settingspkg.AutomationSettings{
						Enabled:           true,
						Timezone:          "UTC",
						MaxConcurrentJobs: 1,
						DefaultFireLimit:  automationmodel.FireLimitConfig{Max: 1, Window: "1m"},
					},
				}
			case settingspkg.SectionHooksExtensions:
				envelope.HooksExtensions = &settingspkg.HooksExtensionsSection{
					Extensions: compozyconfig.ExtensionsConfig{
						Sources: compozyconfig.ExtensionsSourcesConfig{
							GitHub: compozyconfig.ExtensionsGitHubSourceConfig{
								Enabled: true,
								BaseURL: "https://api.github.com",
							},
						},
						Dev: compozyconfig.ExtensionsDevConfig{WatchInterval: 2 * time.Second},
					},
				}
			default:
				return settingspkg.SectionEnvelope{}, errors.New("unexpected section")
			}
			return envelope, nil
		},
		ListCollectionFn: func(context.Context, settingspkg.CollectionRequest) (settingspkg.CollectionEnvelope, error) {
			return settingspkg.CollectionEnvelope{}, errors.New("unexpected collection")
		},
		DeleteItemFn: func(_ context.Context, req settingspkg.CollectionItemDeleteRequest) (settingspkg.MutationResult, error) {
			return settingspkg.MutationResult{
				Section:  settingspkg.SectionName(req.Collection),
				Scope:    req.Scope,
				Behavior: settingspkg.MutationBehaviorAppliedNow,
				Applied:  true,
			}, nil
		},
	}

	fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

	for _, path := range []string{
		"/api/settings/roles",
		"/api/settings/skills",
		"/api/settings/automation",
		"/api/settings/hooks-extensions",
	} {
		resp := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
		if got, want := resp.Code, http.StatusOK; got != want {
			t.Fatalf("%s status = %d, want %d; body=%s", path, got, want, resp.Body.String())
		}
	}

	rolesResp := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/roles", nil)
	var roles contract.SettingsRolesResponse
	decodeJSON(t, rolesResp.Body.Bytes(), &roles)
	if rolesResp.Code != http.StatusOK || roles.Section != contract.SettingsSectionRoles ||
		roles.Config.ActionReview == nil || !roles.Config.ActionReview.Enabled ||
		roles.Config.Background == nil || !roles.Config.Background.Enabled ||
		len(roles.Config.AutoTitle.FallbackChain) != 1 ||
		roles.Config.AutoTitle.FallbackChain[0].Model != "gpt-5-mini" {
		t.Fatalf("GET settings roles = status %d payload %#v", rolesResp.Code, roles)
	}

	for _, path := range []string{
		"/api/settings/providers/openai",
		"/api/settings/hooks/capture",
	} {
		resp := performRequest(t, fixture.Engine, http.MethodDelete, path, nil)
		if got, want := resp.Code, http.StatusOK; got != want {
			t.Fatalf("%s status = %d, want %d; body=%s", path, got, want, resp.Body.String())
		}
	}
}

func TestSettingsRejectsAgentNameOutsideSkills(t *testing.T) {
	t.Parallel()

	service := &stubSettingsService{}
	fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

	resp := performRequest(
		t,
		fixture.Engine,
		http.MethodGet,
		"/api/settings/general?agent_name=coder",
		nil,
	)
	if got, want := resp.Code, http.StatusBadRequest; got != want {
		t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
	}
	if service.GetSectionCalls != 0 {
		t.Fatalf("GetSectionCalls = %d, want 0", service.GetSectionCalls)
	}

	var payload contract.ErrorPayload
	decodeJSON(t, resp.Body.Bytes(), &payload)
	if !strings.Contains(payload.Error, "agent_name is only supported for skills") {
		t.Fatalf("payload.Error = %q, want agent_name validation", payload.Error)
	}
}

func TestSettingsHandlersReturnServiceUnavailableWithoutInjectedDependencies(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	homePaths := testutil.NewTestHomePaths(t)
	cfg := compozyconfig.DefaultWithHome(homePaths)
	engine := gin.New()
	engine.Use(gin.Recovery())
	registerSettingsRoutes(engine, core.NewBaseHandlers(&core.BaseHandlerConfig{
		TransportName: "api-core-http",
		HomePaths:     homePaths,
		Config:        cfg,
		Logger:        testutil.DiscardLogger(),
	}))

	tests := []struct {
		method string
		path   string
		body   []byte
	}{
		{method: http.MethodGet, path: "/api/settings/general"},
		{
			method: http.MethodPatch,
			path:   "/api/settings/general",
			body: mustJSON(t, contract.UpdateSettingsGeneralRequest{
				Config: contract.SettingsGeneralConfigPayload{
					Limits: contract.SettingsLimitsPayload{MaxConcurrentAgents: 2},
					Permissions: contract.SettingsPermissionsPayload{
						Mode: contract.SettingsPermissionModeApproveReads,
					},
					SessionTimeout: "30m",
					HTTP:           contract.SettingsHTTPPayload{Host: "127.0.0.1", Port: 2123},
					Daemon:         contract.SettingsDaemonPayload{Socket: "/tmp/compozy.sock"},
					Terminal:       validSettingsTerminalPayload(),
				},
			}),
		},
		{method: http.MethodGet, path: "/api/settings/providers"},
		{
			method: http.MethodPut,
			path:   "/api/settings/mcp-servers/server-a",
			body: mustJSON(t, contract.PutSettingsMCPServerRequest{
				Server: contract.SettingsMCPServerPayload{Name: "server-a", Command: "mcpd"},
			}),
		},
		{method: http.MethodDelete, path: "/api/settings/hooks/capture"},
		{method: http.MethodPost, path: "/api/settings/actions/restart", body: []byte(`{}`)},
		{method: http.MethodGet, path: "/api/settings/actions/restart/op-123"},
	}

	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			t.Parallel()

			resp := performRequest(t, engine, tc.method, tc.path, tc.body)
			if got, want := resp.Code, http.StatusServiceUnavailable; got != want {
				t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
			}
		})
	}
}

func TestGetSettingsProviderMissingResourceReturnsNotFound(t *testing.T) {
	t.Parallel()

	service := &stubSettingsService{
		ListCollectionFn: func(context.Context, settingspkg.CollectionRequest) (settingspkg.CollectionEnvelope, error) {
			return settingspkg.CollectionEnvelope{
				Collection: settingspkg.CollectionProviders,
				Scope:      settingspkg.ScopeUser,
			}, nil
		},
	}
	fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

	resp := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/providers/missing", nil)
	if got, want := resp.Code, http.StatusNotFound; got != want {
		t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
	}
}

func TestGetSettingsGeneralUnsupportedScopeReturnsConflict(t *testing.T) {
	t.Parallel()

	service := &stubSettingsService{
		GetSectionFn: func(context.Context, settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
			return settingspkg.SectionEnvelope{}, fmt.Errorf(
				"%w: %s",
				settingspkg.ErrConflict,
				`settings: section "general" does not support workspace scope`,
			)
		},
	}
	fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

	resp := performRequest(
		t,
		fixture.Engine,
		http.MethodGet,
		"/api/settings/general?scope=workspace&workspace_id=ws-1",
		nil,
	)
	if got, want := resp.Code, http.StatusConflict; got != want {
		t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
	}
	if got := service.LastGetSectionRequest.Scope; got != settingspkg.ScopeWorkspace {
		t.Fatalf("LastGetSectionRequest.Scope = %q, want %q", got, settingspkg.ScopeWorkspace)
	}
	if got := service.LastGetSectionRequest.WorkspaceID; got != "ws-1" {
		t.Fatalf("LastGetSectionRequest.WorkspaceID = %q, want ws-1", got)
	}
}

func TestTriggerSettingsRestartUsesActionHandlerInsteadOfSettingsMutation(t *testing.T) {
	t.Parallel()

	// Only the local coordinator transport can pass an update restart generation to the daemon.
	for _, tc := range []struct{ name, transport, want string }{
		{"Should pass the coordinator generation over UDS", "udsapi", "update-executor"},
		{"Should ignore the coordinator header over HTTP", "httpapi", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			controller := &stubSettingsRestartController{
				RequestFn: func(ctx context.Context) (core.SettingsRestartOperation, error) {
					if got := compozyupdate.RestartExecutor(ctx); got != tc.want {
						t.Errorf("restart executor = %q, want %q", got, tc.want)
					}
					return core.SettingsRestartOperation{OperationID: "op-123", Status: "stopping"}, nil
				},
			}
			fixture := newSettingsHandlerFixture(t, tc.transport, nil, controller)
			request := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/settings/actions/restart",
				http.NoBody,
			)
			request.Header.Set(compozyupdate.RestartExecutorHeader, "update-executor")
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, request)
			var payload contract.RestartActionResponse
			decodeJSON(t, response.Body.Bytes(), &payload)
			if response.Code != http.StatusAccepted || payload.OperationID != "op-123" || controller.RequestCalls != 1 {
				t.Fatalf(
					"reply = %d, %s, calls=%d; want restart acceptance",
					response.Code,
					response.Body,
					controller.RequestCalls,
				)
			}
		})
	}

	service := &stubSettingsService{}
	restartController := &stubSettingsRestartController{
		RequestFn: func(context.Context) (core.SettingsRestartOperation, error) {
			return core.SettingsRestartOperation{
				OperationID:        "op-123",
				Status:             "stopping",
				ActiveSessionCount: 3,
			}, nil
		},
	}
	fixture := newSettingsHandlerFixture(t, "api-core-http", service, restartController)

	resp := performRequest(t, fixture.Engine, http.MethodPost, "/api/settings/actions/restart", []byte(`{}`))
	if got, want := resp.Code, http.StatusAccepted; got != want {
		t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
	}
	if restartController.RequestCalls != 1 {
		t.Fatalf("RequestCalls = %d, want 1", restartController.RequestCalls)
	}
	if service.UpdateSectionCalls != 0 {
		t.Fatalf("UpdateSectionCalls = %d, want 0", service.UpdateSectionCalls)
	}

	var payload contract.RestartActionResponse
	decodeJSON(t, resp.Body.Bytes(), &payload)
	if payload.OperationID != "op-123" {
		t.Fatalf("payload.OperationID = %q, want op-123", payload.OperationID)
	}
	if payload.StatusURL != "/api/settings/actions/restart/op-123" {
		t.Fatalf("payload.StatusURL = %q, want restart polling URL", payload.StatusURL)
	}
	if payload.ActiveSessionCount != 3 {
		t.Fatalf("payload.ActiveSessionCount = %d, want 3", payload.ActiveSessionCount)
	}
}

func TestGetSettingsRestartStatusReturnsPersistedOperationShape(t *testing.T) {
	t.Parallel()

	completedAt := time.Date(2026, 4, 17, 18, 50, 0, 0, time.UTC)
	restartController := &stubSettingsRestartController{
		StatusFn: func(_ context.Context, operationID string) (core.SettingsRestartOperation, error) {
			return core.SettingsRestartOperation{
				OperationID:        operationID,
				Status:             "ready",
				OldPID:             4100,
				OldStartedAt:       time.Date(2026, 4, 17, 18, 0, 0, 0, time.UTC),
				OldSocketPath:      "/tmp/compozy.sock",
				NewPID:             4200,
				ActiveSessionCount: 5,
				StartedAt:          time.Date(2026, 4, 17, 18, 45, 0, 0, time.UTC),
				UpdatedAt:          completedAt,
				CompletedAt:        &completedAt,
			}, nil
		},
	}
	fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, restartController)

	resp := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/actions/restart/op-ready", nil)
	if got, want := resp.Code, http.StatusOK; got != want {
		t.Fatalf("status = %d, want %d; body=%s", got, want, resp.Body.String())
	}
	if restartController.LastOperationID != "op-ready" {
		t.Fatalf("LastOperationID = %q, want op-ready", restartController.LastOperationID)
	}

	var payload contract.RestartActionStatus
	decodeJSON(t, resp.Body.Bytes(), &payload)
	if payload.OperationID != "op-ready" || payload.NewPID != 4200 || payload.ActiveSessionCount != 5 {
		t.Fatalf("payload = %#v", payload)
	}
	if payload.CompletedAt == nil || !payload.CompletedAt.Equal(completedAt) {
		t.Fatalf("payload.CompletedAt = %v, want %v", payload.CompletedAt, completedAt)
	}
}

func TestSettingsMCPServerMutationsPreserveScopeWorkspaceTargetAndMutationMetadata(t *testing.T) {
	t.Parallel()
	// Invariant: PUT/DELETE retain owner-qualified selectors and permit only partial override fields to reach the owning service.
	// Owner: HTTP/UDS request decoder; canonical suite: settings_test.go.
	t.Run("Should pass partial MCP overrides and owner-qualified deletes through both transports", func(t *testing.T) {
		t.Parallel()
		t.Run("Should decode the shared request", func(t *testing.T) {
			t.Parallel()
			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core", service, nil)
			path := "/api/settings/mcp-servers/remote?scope=profile&profile=marketing&workspace_id=workspace-a&owner=extension:bundle"
			result := performRequest(
				t,
				fixture.Engine,
				http.MethodPut,
				path,
				[]byte(`{"server":{"url":"https://example.com/changed","headers":{"X-Region":"eu"}}}`),
			)
			if result.Code != http.StatusOK {
				t.Fatalf("partial override rejected: %d %s", result.Code, result.Body.String())
			}
			req := service.LastPutCollectionRequest
			if req.Owner != "extension:bundle" || req.Scope != settingspkg.ScopeProfile ||
				req.ProfileName != "marketing" ||
				req.WorkspaceID != "workspace-a" ||
				req.MCPServer == nil ||
				req.MCPServer.Headers["X-Region"] != "eu" ||
				req.MCPServer.Command != "" ||
				req.MCPServer.Transport != "" {
				t.Fatalf("partial override lost selectors or acquired package fields: %#v", req)
			}
			result = performRequest(t, fixture.Engine, http.MethodDelete, path, nil)
			if result.Code != http.StatusOK || service.LastDeleteRequest.Owner != "extension:bundle" {
				t.Fatalf("owner lost on DELETE: %d %#v", result.Code, service.LastDeleteRequest)
			}
		})
	})

	// Invariant: owner-qualified MCP detail resolves the default profile's workspace alias and excludes siblings.
	// Owner: Settings HTTP/UDS detail boundary; canonical suite: settings_test.go.
	t.Run(
		"Should resolve MCP detail by owner and logical name without crossing scope",
		func(t *testing.T) {
			t.Parallel()
			servers := []settingspkg.MCPServerItem{
				{
					Name:        "github",
					Owner:       "extension:github",
					RuntimeName: "github.github",
					Scope:       settingspkg.ScopeUser,
				},
				{Name: "github", Owner: "manual", Scope: settingspkg.ScopeUser},
				{
					Name:        "github",
					Owner:       "extension:github",
					RuntimeName: "github.github.2",
					Scope:       settingspkg.ScopeWorkspace,
					WorkspaceID: "workspace-a",
				},
				{
					Name:        "github",
					Owner:       "extension:github",
					RuntimeName: "github.github.3",
					Scope:       settingspkg.ScopeProfile,
					WorkspaceID: "workspace-c",
					ProfileName: "default",
				},
				{
					Name:        "github",
					Owner:       "extension:github",
					RuntimeName: "github.github.4",
					Scope:       settingspkg.ScopeProfile,
					WorkspaceID: "workspace-b",
					ProfileName: "work",
				},
			}
			for _, tc := range []struct {
				name, path, owner, runtimeName, errorFragment string
				status                                        int
			}{
				{"Should resolve a manual definition without an owner", "github", "manual", "github", "", http.StatusOK},
				{"Should resolve a manual definition with an explicit owner", "github?owner=manual", "manual", "github", "", http.StatusOK},
				{"Should resolve the user extension by logical name", "github?owner=extension:github", "extension:github", "github.github", "", http.StatusOK},
				{"Should reject a runtime name without an owner", "github.github", "", "", "not found", http.StatusNotFound},
				{"Should reject a runtime name with the extension owner", "github.github?owner=extension:github", "", "", "not found", http.StatusNotFound},
				{"Should reject a different extension owner", "github?owner=extension:other", "", "", "not found", http.StatusNotFound},
				{"Should reject a runtime name with the manual owner", "github.github?owner=manual", "", "", "not found", http.StatusNotFound},
				{"Should reject a malformed owner", "github?owner=bad", "", "", "MCP owner must be manual", http.StatusBadRequest},
				{"Should prefer the workspace definition over the user definition", "github?owner=extension:github&scope=workspace&workspace_id=workspace-a", "extension:github", "github.github.2", "", http.StatusOK},
				{"Should inherit the user definition without crossing into another profile", "github?owner=extension:github&scope=workspace&workspace_id=workspace-b", "extension:github", "github.github", "", http.StatusOK},
				{"Should resolve the default profile publication by workspace alias", "github?owner=extension:github&scope=workspace&workspace_id=workspace-c", "extension:github", "github.github.3", "", http.StatusOK},
				{"Should resolve the default profile publication by exact scope", "github?owner=extension:github&scope=profile&profile=default&workspace_id=workspace-c", "extension:github", "github.github.3", "", http.StatusOK},
				{"Should reject the default profile without a workspace", "github?owner=extension:github&scope=profile&profile=default", "", "", "settings.profile is required", http.StatusBadRequest},
				{"Should resolve the requested non-default workspace profile", "github?owner=extension:github&scope=profile&profile=work&workspace_id=workspace-b", "extension:github", "github.github.4", "", http.StatusOK},
				{"Should reject a foreign runtime name without an owner", "github.github.2?scope=workspace&workspace_id=workspace-b", "", "", "not found", http.StatusNotFound},
				{"Should reject the local extension runtime name", "github.github.2?owner=extension:github&scope=workspace&workspace_id=workspace-a", "", "", "not found", http.StatusNotFound},
				{"Should reject the inherited extension runtime name", "github.github?owner=extension:github&scope=workspace&workspace_id=workspace-b", "", "", "not found", http.StatusNotFound},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					service := &stubSettingsService{
						ListCollectionFn: func(_ context.Context, req settingspkg.CollectionRequest) (settingspkg.CollectionEnvelope, error) {
							if !req.SkipRuntimeStatus {
								t.Fatal("definition GET requested a runtime probe")
							}
							return settingspkg.CollectionEnvelope{MCPServers: servers}, nil
						},
					}
					fixture := newSettingsHandlerFixture(t, "api-core", service, nil)
					result := performRequest(
						t,
						fixture.Engine,
						http.MethodGet,
						"/api/settings/mcp-servers/"+tc.path,
						nil,
					)
					if result.Code != tc.status {
						t.Fatalf("detail %s status %d: %s", tc.path, result.Code, result.Body.String())
					}
					if tc.status != http.StatusOK {
						var payload contract.ErrorPayload
						if err := json.Unmarshal(result.Body.Bytes(), &payload); err != nil {
							t.Fatal(err)
						}
						if !strings.Contains(payload.Error, tc.errorFragment) {
							t.Fatalf("detail %s error = %q, want %q", tc.path, payload.Error, tc.errorFragment)
						}
						return
					}
					var payload contract.SettingsMCPServerResponse
					if err := json.Unmarshal(result.Body.Bytes(), &payload); err != nil {
						t.Fatal(err)
					}
					if payload.Server.Owner != tc.owner ||
						payload.Server.RuntimeName != tc.runtimeName {
						t.Fatalf("wrong detail for %s: %#v", tc.path, payload)
					}
				})
			}
		},
	)
	// Invariant: the shared MCP decoder exposes actionable collision codes and extension identity without secret bindings.
	// Owner: API Settings boundary; canonical suite: settings_test.go.
	t.Run("Should co-ship extension identities and structured name conflicts across transports", func(t *testing.T) {
		t.Parallel()
		t.Run("Should decode the shared request", func(t *testing.T) {
			t.Parallel()

			service := &stubSettingsService{
				ListCollectionFn: func(context.Context, settingspkg.CollectionRequest) (settingspkg.CollectionEnvelope, error) {
					return settingspkg.CollectionEnvelope{
						Collection: settingspkg.CollectionMCPServers,
						Scope:      settingspkg.ScopeUser,
						MCPServers: []settingspkg.MCPServerItem{
							{
								Name:        "github",
								Owner:       "extension:github",
								RuntimeName: "github.github",
								Scope:       settingspkg.ScopeUser,
								Override: &extensionmcp.Override{
									Env: map[string]string{"REGION": "eu"},
								},
								SecretEnvKeys: []string{"TOKEN"},
								SourceMetadata: settingspkg.SourceMetadata{
									EffectiveSource: settingspkg.SourceRef{
										Kind:  settingspkg.SourceKindExtension,
										Scope: settingspkg.ScopeUser,
									},
								},
							},
						},
					}, nil
				},
				PutCollectionItemFn: func(context.Context, settingspkg.CollectionItemPutRequest) (settingspkg.MutationResult, error) {
					return settingspkg.MutationResult{}, errors.Join(
						settingspkg.ErrUnprocessable,
						settingspkg.ErrMCPServerNameTaken,
					)
				},
			}
			fixture := newSettingsHandlerFixture(t, "api-core", service, nil)
			list := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/mcp-servers", nil)
			var response contract.SettingsMCPServersResponse
			if err := json.Unmarshal(list.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if list.Code != http.StatusOK || len(response.MCPServers) != 1 {
				t.Fatalf("wrong collection response: %d %s", list.Code, list.Body.String())
			}
			item := response.MCPServers[0]
			if item.Owner != "extension:github" || item.RuntimeName != "github.github" || item.Override == nil ||
				item.Override.Env["REGION"] != "eu" ||
				item.SourceMetadata.EffectiveSource.Kind != contract.SettingsSourceExtension {
				t.Fatalf("missing extension identity/override: %#v", item)
			}
			put := performRequest(
				t, fixture.Engine,
				http.MethodPut,
				"/api/settings/mcp-servers/github.github",
				[]byte(`{"server":{"name":"github.github","command":"manual-mcp"}}`),
			)
			var failure contract.ErrorPayload
			if err := json.Unmarshal(put.Body.Bytes(), &failure); err != nil {
				t.Fatal(err)
			}
			if put.Code != http.StatusUnprocessableEntity || failure.Code != "mcp_server_name_taken" {
				t.Fatalf("wrong collision response: %d %#v", put.Code, failure)
			}
		})
	})

	service := &stubSettingsService{
		PutCollectionItemFn: func(_ context.Context, req settingspkg.CollectionItemPutRequest) (settingspkg.MutationResult, error) {
			return settingspkg.MutationResult{
				Section:         settingspkg.SectionName(req.Collection),
				Scope:           req.Scope,
				WriteTarget:     settingspkg.WriteTargetWorkspaceMCPSidecar,
				WorkspaceID:     req.WorkspaceID,
				Behavior:        settingspkg.MutationBehaviorRestartRequired,
				Applied:         false,
				RestartRequired: true,
				RestartScope:    "daemon",
				Warnings:        []string{"restart required"},
			}, nil
		},
		DeleteItemFn: func(_ context.Context, req settingspkg.CollectionItemDeleteRequest) (settingspkg.MutationResult, error) {
			return settingspkg.MutationResult{
				Section:         settingspkg.SectionName(req.Collection),
				Scope:           req.Scope,
				WriteTarget:     settingspkg.WriteTargetWorkspaceMCPSidecar,
				WorkspaceID:     req.WorkspaceID,
				Behavior:        settingspkg.MutationBehaviorRestartRequired,
				Applied:         false,
				RestartRequired: true,
				RestartScope:    "daemon",
			}, nil
		},
	}
	fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

	putBody := mustJSON(t, contract.PutSettingsMCPServerRequest{
		Server: contract.SettingsMCPServerPayload{
			Name:    "server-a",
			Command: "mcpd",
			Args:    []string{"serve"},
			SecretEnv: map[string]string{
				"TOKEN": "vault:mcp/server-a/env/TOKEN",
			},
		},
		SecretValues: &contract.SettingsMCPSecretValuesPayload{
			SecretEnv: map[string]string{"TOKEN": "server-token"},
		},
		PreserveSecrets: &contract.SettingsMCPSecretPreservationPayload{
			SecretEnv:         []string{"EXISTING_TOKEN"},
			OAuthClientSecret: true,
		},
		PreserveEnv: []string{"PROJECT"},
	})
	putResp := performRequest(
		t,
		fixture.Engine,
		http.MethodPut,
		"/api/settings/mcp-servers/server-a?scope=workspace&workspace_id=ws-123&target=sidecar",
		putBody,
	)
	if got, want := putResp.Code, http.StatusOK; got != want {
		t.Fatalf("PUT status = %d, want %d; body=%s", got, want, putResp.Body.String())
	}
	if got := service.LastPutCollectionRequest.Scope; got != settingspkg.ScopeWorkspace {
		t.Fatalf("LastPutCollectionRequest.Scope = %q, want %q", got, settingspkg.ScopeWorkspace)
	}
	if got := service.LastPutCollectionRequest.WorkspaceID; got != "ws-123" {
		t.Fatalf("LastPutCollectionRequest.WorkspaceID = %q, want ws-123", got)
	}
	if got := service.LastPutCollectionRequest.Target; got != settingspkg.TargetSidecar {
		t.Fatalf("LastPutCollectionRequest.Target = %q, want %q", got, settingspkg.TargetSidecar)
	}
	if service.LastPutCollectionRequest.MCPServer == nil ||
		service.LastPutCollectionRequest.MCPServer.Name != "server-a" {
		t.Fatalf(
			"LastPutCollectionRequest.MCPServer = %#v, want populated request payload",
			service.LastPutCollectionRequest.MCPServer,
		)
	}
	if got, want := service.LastPutCollectionRequest.MCPSecrets.SecretEnv["TOKEN"], "server-token"; got != want {
		t.Fatalf("LastPutCollectionRequest.MCPSecrets.SecretEnv[TOKEN] = %q, want %q", got, want)
	}
	preservedSecretEnv := service.LastPutCollectionRequest.MCPSecretPreservation.SecretEnv
	if len(preservedSecretEnv) != 1 || preservedSecretEnv[0] != "EXISTING_TOKEN" {
		t.Fatalf(
			"LastPutCollectionRequest.MCPSecretPreservation.SecretEnv = %#v, want [EXISTING_TOKEN]",
			preservedSecretEnv,
		)
	}
	if !service.LastPutCollectionRequest.MCPSecretPreservation.OAuthClientSecret {
		t.Fatal("LastPutCollectionRequest.MCPSecretPreservation.OAuthClientSecret = false, want true")
	}
	gotEnvPreservation := service.LastPutCollectionRequest.MCPEnvPreservation
	wantEnvPreservation := []string{"PROJECT"}
	if !reflect.DeepEqual(gotEnvPreservation, wantEnvPreservation) {
		t.Fatalf(
			"LastPutCollectionRequest.MCPEnvPreservation = %#v, want %#v",
			gotEnvPreservation,
			wantEnvPreservation,
		)
	}
	if strings.Contains(putResp.Body.String(), "server-token") {
		t.Fatalf("PUT response leaked raw secret value: %s", putResp.Body.String())
	}

	var putPayload contract.SettingsApplyResponse
	decodeJSON(t, putResp.Body.Bytes(), &putPayload)
	if putPayload.ApplyRecordID == "" ||
		putPayload.Applied ||
		!putPayload.RestartRequired ||
		putPayload.NextAction != contract.SettingsApplyNextActionRestartDaemon {
		t.Fatalf("putPayload = %#v", putPayload)
	}

	deleteResp := performRequest(
		t,
		fixture.Engine,
		http.MethodDelete,
		"/api/settings/mcp-servers/server-a?scope=workspace&workspace_id=ws-123&target=sidecar",
		nil,
	)
	if got, want := deleteResp.Code, http.StatusOK; got != want {
		t.Fatalf("DELETE status = %d, want %d; body=%s", got, want, deleteResp.Body.String())
	}
	if got := service.LastDeleteRequest.Scope; got != settingspkg.ScopeWorkspace {
		t.Fatalf("LastDeleteRequest.Scope = %q, want %q", got, settingspkg.ScopeWorkspace)
	}
	if got := service.LastDeleteRequest.WorkspaceID; got != "ws-123" {
		t.Fatalf("LastDeleteRequest.WorkspaceID = %q, want ws-123", got)
	}
	if got := service.LastDeleteRequest.Target; got != settingspkg.TargetSidecar {
		t.Fatalf("LastDeleteRequest.Target = %q, want %q", got, settingspkg.TargetSidecar)
	}
}

func TestListSettingsApplyRecordsReturnsBlockedDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("Should return blocked apply records with redacted diagnostics", func(t *testing.T) {
		t.Parallel()

		diagnostic := diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            "config.apply.restart_required",
			Code:          diagnosticcontract.CodeConfigRestartRequired,
			Category:      diagnosticcontract.CategoryConfig,
			Title:         "Daemon restart required",
			Message:       "Restart required for token=super-secret",
			Severity:      diagnosticcontract.SeverityWarn,
			DataFreshness: diagnosticcontract.FreshnessLive,
		})
		service := &stubSettingsService{
			ListApplyRecordsFn: func(
				_ context.Context,
				filter settingspkg.ApplyRecordFilter,
			) ([]settingspkg.ApplyRecord, error) {
				if got, want := filter.Status, lifecycle.StatusBlocked; got != want {
					t.Fatalf("filter.Status = %q, want %q", got, want)
				}
				return []settingspkg.ApplyRecord{{
					ID:          "cfgapp-1",
					DesiredHash: "sha256:desired",
					ActiveHash:  "sha256:active",
					Generation:  7,
					Actor:       "http",
					WriteTarget: settingspkg.WriteTargetProfileConfig,
					WritePath:   "/tmp/compozy/profiles/marketing/config.toml",
					DiffClass:   lifecycle.DiffClassRestartRequired,
					Status:      lifecycle.StatusBlocked,
					Lifecycle:   lifecycle.RestartRequired,
					NextAction:  lifecycle.NextActionRestartDaemon,
					Diagnostics: []diagnosticcontract.DiagnosticItem{diagnostic},
					CreatedAt:   time.Unix(1, 0).UTC(),
					UpdatedAt:   time.Unix(2, 0).UTC(),
				}}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/apply?status=blocked", nil)
		if got, want := resp.Code, http.StatusOK; got != want {
			t.Fatalf("GET status = %d, want %d; body=%s", got, want, resp.Body.String())
		}
		var payload contract.ConfigApplyRecordsResponse
		decodeJSON(t, resp.Body.Bytes(), &payload)
		if len(payload.Entries) != 1 {
			t.Fatalf("entries len = %d, want 1", len(payload.Entries))
		}
		entry := payload.Entries[0]
		if got, want := entry.Status, contract.ConfigApplyStatusBlocked; got != want {
			t.Fatalf("entry.Status = %q, want %q", got, want)
		}
		if entry.WriteTarget != contract.SettingsWriteTargetProfileConfig ||
			entry.WritePath != "/tmp/compozy/profiles/marketing/config.toml" {
			t.Fatalf("entry provenance = %q %q", entry.WriteTarget, entry.WritePath)
		}
		if len(entry.Diagnostics) != 1 {
			t.Fatalf("entry.Diagnostics len = %d, want 1", len(entry.Diagnostics))
		}
		if strings.Contains(entry.Diagnostics[0].Message, "super-secret") {
			t.Fatalf("diagnostic message leaked secret: %q", entry.Diagnostics[0].Message)
		}
	})
}

func TestSettingsObservabilityAdvertisesLogTail(t *testing.T) {
	t.Parallel()

	observabilityEnvelope := settingspkg.SectionEnvelope{
		Section:         settingspkg.SectionObservability,
		Scope:           settingspkg.ScopeUser,
		AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
		Observability: &settingspkg.ObservabilitySection{
			Config: compozyconfig.ObservabilityConfig{
				Enabled:        true,
				RetentionDays:  7,
				MaxGlobalBytes: 1024,
				Transcripts: compozyconfig.ObservabilityTranscriptConfig{
					Enabled:            true,
					SegmentBytes:       2048,
					MaxBytesPerSession: 4096,
				},
			},
			Runtime: settingspkg.ObservabilityRuntimeStatus{
				Available:          true,
				Status:             "ok",
				GlobalDBSizeBytes:  10,
				SessionDBSizeBytes: 20,
				ActiveSessions:     2,
				ActiveAgents:       1,
				UptimeSeconds:      300,
			},
			LogTailSupport: settingspkg.CapabilityStatus{Available: true},
		},
	}
	serviceFactory := func() *stubSettingsService {
		return &stubSettingsService{
			GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				if req.Section != settingspkg.SectionObservability {
					return settingspkg.SectionEnvelope{}, errors.New("unexpected section")
				}
				return observabilityEnvelope, nil
			},
		}
	}
	fixture := newSettingsHandlerFixture(t, "api-core", serviceFactory(), nil)

	var observability contract.SettingsObservabilityResponse
	decodeJSON(
		t,
		performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/observability", nil).Body.Bytes(),
		&observability,
	)
	if !observability.LogTail.Available || observability.LogTail.StreamURL != "/api/settings/observability/log-tail" {
		t.Fatalf("observability.LogTail = %#v, want SSE metadata", observability.LogTail)
	}
	if observability.LogTail.Transport != contract.SettingsStreamTransportSSE {
		t.Fatalf(
			"observability.LogTail.Transport = %q, want %q",
			observability.LogTail.Transport,
			contract.SettingsStreamTransportSSE,
		)
	}
}

func TestStreamSettingsObservabilityLogTailEmitsSSEEvent(t *testing.T) {
	t.Parallel()

	fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
	if err := os.WriteFile(fixture.HomePaths.LogFile, []byte{}, 0o644); err != nil {
		t.Fatalf("WriteFile(log) error = %v", err)
	}

	server := httptest.NewServer(fixture.Engine)
	defer server.Close()

	reqCtx, cancel := context.WithCancel(t.Context())
	defer cancel()

	req, err := http.NewRequestWithContext(
		reqCtx,
		http.MethodGet,
		server.URL+"/api/settings/observability/log-tail",
		http.NoBody,
	)
	if err != nil {
		t.Fatalf("http.NewRequestWithContext() error = %v", err)
	}

	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("client.Do() error = %v", err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("response body Close() error = %v", closeErr)
		}
	}()

	appendLine(t, fixture.HomePaths.LogFile, "daemon restarted cleanly\n")

	reader := bufio.NewReader(resp.Body)
	first := readStreamLine(t, reader)
	second := readStreamLine(t, reader)
	cancel()

	if first != "event: log" {
		t.Fatalf("first SSE line = %q, want event header", first)
	}
	if !strings.Contains(second, `"line":"daemon restarted cleanly"`) {
		t.Fatalf("second SSE line = %q, want log payload", second)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q, want text/event-stream", got)
	}
}

// Invariant: a viewer that leaves during a read ends the tail, and the tail never reads its own warnings.
func TestStreamSettingsObservabilityLogTailEndsWhenTheViewerLeaves(t *testing.T) {
	t.Parallel()

	t.Run("Should stop at the first failed write without a new log line", func(t *testing.T) {
		t.Parallel()

		fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
		logPath := fixture.HomePaths.LogFile
		if err := os.WriteFile(logPath, nil, 0o600); err != nil {
			t.Fatalf("WriteFile(log) error = %v", err)
		}
		daemonLog := &boundedDaemonLog{t: t, path: logPath}
		fixture.Handlers.Logger = slog.New(slog.NewTextHandler(daemonLog, nil))
		ctx, leave := context.WithCancel(t.Context())
		defer leave()
		viewer := &leavingLogViewer{
			ResponseRecorder: httptest.NewRecorder(),
			opened:           func() { appendLine(t, logPath, "first line\nsecond line\nthird line\n") },
			leave:            leave,
		}

		fixture.Engine.ServeHTTP(viewer, httptest.NewRequestWithContext(
			ctx, http.MethodGet, "/api/settings/observability/log-tail", http.NoBody,
		))

		if body := viewer.Body.String(); !strings.Contains(body, "first line") {
			t.Fatalf("stream body = %q, want the line before the viewer left", body)
		}
		if viewer.failedWrites != 1 || daemonLog.lines != 0 {
			t.Fatalf(
				"writes after the viewer left = %d and new log lines = %d, want 1 and 0",
				viewer.failedWrites,
				daemonLog.lines,
			)
		}
	})
}

// leavingLogViewer accepts one frame and then fails like a closed connection, which also cancels its request.
type leavingLogViewer struct {
	*httptest.ResponseRecorder
	opened       func()
	leave        context.CancelFunc
	accepted     bool
	failedWrites int
}

func (v *leavingLogViewer) Flush() {
	if v.opened != nil {
		v.opened()
		v.opened = nil
	}
	v.ResponseRecorder.Flush()
}

func (v *leavingLogViewer) Write(data []byte) (int, error) {
	if v.accepted {
		v.failedWrites++
		v.leave()
		return 0, errors.New("write tcp: broken pipe")
	}
	v.accepted = true
	return v.ResponseRecorder.Write(data)
}

// boundedDaemonLog appends the daemon log to the file that the tail reads. The bound ends a tail that feeds itself.
type boundedDaemonLog struct {
	t     *testing.T
	path  string
	lines int
}

func (l *boundedDaemonLog) Write(line []byte) (int, error) {
	l.t.Helper()
	l.lines++
	if l.lines <= 5 {
		appendLine(l.t, l.path, string(line))
	}
	return len(line), nil
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()

	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	return payload
}

func decodeJSON(t *testing.T, body []byte, dest any) {
	t.Helper()
	if err := json.Unmarshal(body, dest); err != nil {
		t.Fatalf("json.Unmarshal(%s) error = %v", string(body), err)
	}
}

func appendLine(t *testing.T, path string, line string) {
	t.Helper()

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatalf("OpenFile(%s) error = %v", path, err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Errorf("file.Close() error = %v", closeErr)
		}
	}()

	if _, err := io.Copy(file, bytes.NewBufferString(line)); err != nil {
		t.Fatalf("write log line error = %v", err)
	}
	if err := file.Sync(); err != nil {
		t.Fatalf("file.Sync() error = %v", err)
	}
}

func readStreamLine(t *testing.T, reader *bufio.Reader) string {
	t.Helper()

	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := reader.ReadString('\n')
		ch <- result{line: strings.TrimRight(line, "\r\n"), err: err}
	}()

	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("ReadString() error = %v", res.err)
		}
		return res.line
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE line")
		return ""
	}
}

func TestUpdateSettingsRolesRejectsRetiredFieldsWithoutWriting(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"dream", "checkpoint_summary", "memory_extractor", "memory_controller"} {
		t.Run("Should reject "+field+" before writing config", func(t *testing.T) {
			t.Parallel()
			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			original := []byte("[roles.auto_title]\nenabled = true\n")
			if err := os.WriteFile(fixture.HomePaths.ConfigFile, original, 0o600); err != nil {
				t.Fatal(err)
			}
			for _, body := range [][]byte{
				[]byte(fmt.Sprintf(`{%q:{"enabled":true}}`, field)),
				[]byte(fmt.Sprintf(`{"config":{%q:{"enabled":true}}}`, field)),
			} {
				response := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/roles", body)
				if response.Code != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
				}
				var payload contract.ErrorPayload
				decodeJSON(t, response.Body.Bytes(), &payload)
				if !strings.Contains(payload.Error, "unknown_field") || !strings.Contains(payload.Error, field) {
					t.Fatalf("error = %q, want unknown field %s", payload.Error, field)
				}
				if service.UpdateSectionCalls != 0 || service.ApplySectionCalls != 0 {
					t.Fatalf(
						"settings writes = %d/%d, want zero",
						service.UpdateSectionCalls,
						service.ApplySectionCalls,
					)
				}
				persisted, err := os.ReadFile(fixture.HomePaths.ConfigFile)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(persisted, original) {
					t.Fatalf("config changed: %s", persisted)
				}
			}
		})
	}
}

func TestSettingsProviderUsageHandlers(t *testing.T) {
	t.Parallel()
	t.Run("Should carry only the active collection profile into user scoped consent", func(t *testing.T) {
		t.Parallel()
		var profiles []string
		service := &stubSettingsService{
			ApplySectionFn: func(ctx context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				if req.Scope != settingspkg.ScopeUser {
					t.Fatalf("scope = %s", req.Scope)
				}
				profile, local := core.ProviderUsageConsentProfile(ctx)
				if !local {
					t.Fatal("missing local consent context")
				}
				profiles = append(profiles, profile)
				return defaultApplyResult(req.Section), nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "http", service, nil)
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		fixture.Engine.PATCH("/api/settings/provider-usage", fixture.Handlers.UpdateSettingsProviderUsage)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPatch,
			"/api/settings/provider-usage?scope=user&collection_profile=marketing",
			strings.NewReader(
				`{"config":{"enabled":true,"refresh_interval":"5m","providers":{"claude":{"keychain_access":true}}}}`,
			),
		))
		if response.Code != http.StatusOK || len(profiles) != 1 || profiles[0] != "profile-marketing" {
			t.Fatalf("consent profiles=%v response=%d %s", profiles, response.Code, response.Body.String())
		}
	})

	t.Run("Should return provider usage settings and persist typed updates", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultProviderUsageConfig()
		service := &stubSettingsService{
			GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section:         req.Section,
					Scope:           settingspkg.ScopeUser,
					AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
					ProviderUsage:   &settingspkg.ProviderUsageSection{Config: cfg},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "http", service, nil)
		fixture.Engine.GET("/api/settings/provider-usage", fixture.Handlers.GetSettingsProviderUsage)
		fixture.Engine.PATCH("/api/settings/provider-usage", fixture.Handlers.UpdateSettingsProviderUsage)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/settings/provider-usage", http.NoBody),
		)
		var body contract.SettingsProviderUsageResponse
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || !body.Config.Enabled || body.Config.RefreshInterval != "5m0s" ||
			body.Config.Providers == nil || body.KeychainSupported != (runtime.GOOS == "darwin") {
			t.Fatalf("GET = %d %s", response.Code, response.Body.String())
		}
		response = httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(),
				http.MethodPatch,
				"/api/settings/provider-usage",
				strings.NewReader(
					`{"config":{"enabled":true,"refresh_interval":"10m","providers":{"claude":{"keychain_access":true},"cursor":{"enabled":false}}}}`,
				),
			),
		)
		got := service.LastUpdateSectionRequest.ProviderUsage
		if response.Code != http.StatusOK || got == nil || !got.ProviderEnabled("claude") ||
			got.ProviderEnabled("cursor") ||
			!got.KeychainAccess("claude") {
			t.Fatalf("PATCH = %d %s, config %#v", response.Code, response.Body.String(), got)
		}
	})
	for _, tc := range []struct{ name, body, want string }{
		{"Should reject missing provider usage payload", `{}`, "provider-usage.config is required"},
		{"Should reject invalid provider usage duration", `{"config":{"refresh_interval":"bad"}}`, "provider_usage.refresh_interval"},
		{"Should reject Keychain field on non Claude providers", `{"config":{"refresh_interval":"5m","providers":{"codex":{"keychain_access":false}}}}`, "provider_usage.providers.codex.keychain_access"},
		{"Should reject unknown provider usage payload fields", `{"config":{"unknown":true}}`, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := newSettingsHandlerFixture(t, "http", nil, nil)
			fixture.Engine.PATCH("/api/settings/provider-usage", fixture.Handlers.UpdateSettingsProviderUsage)
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPatch,
					"/api/settings/provider-usage",
					strings.NewReader(tc.body),
				),
			)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), tc.want) {
				t.Fatalf("PATCH = %d %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestSettingsProviderAdaptersHandlers(t *testing.T) {
	t.Parallel()
	newFixture := func(t *testing.T) (*stubSettingsService, func(method, body string) *httptest.ResponseRecorder) {
		t.Helper()
		service := &stubSettingsService{
			GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section:         req.Section,
					Scope:           settingspkg.ScopeUser,
					AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
					ProviderAdapters: &settingspkg.ProviderAdaptersSection{
						Config: compozyconfig.DefaultProviderAdaptersConfig(),
					},
				}, nil
			},
		}
		const path = "/api/settings/provider-adapters"
		fixture := newSettingsHandlerFixture(t, "http", service, nil)
		fixture.Engine.GET(path, fixture.Handlers.GetSettingsProviderAdapters)
		fixture.Engine.PATCH(path, fixture.Handlers.UpdateSettingsProviderAdapters)
		return service, func(method, body string) *httptest.ResponseRecorder {
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)),
			)
			return response
		}
	}
	t.Run("Should read and update the adapter policy", func(t *testing.T) {
		t.Parallel()
		service, call := newFixture(t)
		response := call(http.MethodGet, "")
		var body contract.SettingsProviderAdaptersResponse
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || !body.Config.AutoUpdate {
			t.Fatalf("GET = %d %s", response.Code, response.Body.String())
		}
		response = call(http.MethodPatch, `{"config":{"auto_update":false}}`)
		got := service.LastUpdateSectionRequest.ProviderAdapters
		if response.Code != http.StatusOK || got == nil || got.AutoUpdate {
			t.Fatalf("PATCH = %d %s, config %#v", response.Code, response.Body.String(), got)
		}
	})
	t.Run("Should reject an incomplete policy", func(t *testing.T) {
		t.Parallel()
		_, call := newFixture(t)
		for _, body := range []string{`{}`, `{"config":{}}`, `{"config":{"auto_update":true,"unknown":1}}`} {
			if response := call(http.MethodPatch, body); response.Code != http.StatusBadRequest {
				t.Fatalf("PATCH %s = %d %s", body, response.Code, response.Body.String())
			}
		}
	})
}

func TestSettingsShellGrouping(t *testing.T) {
	t.Run("Should map a partial computer layout update and return the stored layout", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultShellConfig()
		service := &stubSettingsService{
			ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				if req.Shell == nil {
					t.Fatal("missing shell config")
				}
				want := compozyconfig.ShellSessionsConfig{
					Computers:         compozyconfig.ShellSessionComputersTogether,
					ComputersExplicit: true,
				}
				if req.Shell.Sessions != want {
					t.Fatalf("partial sessions = %#v, want %#v", req.Shell.Sessions, want)
				}
				cfg.Sessions.Computers = req.Shell.Sessions.Computers
				cfg.Sessions.ComputersExplicit = req.Shell.Sessions.ComputersExplicit
				return settingspkg.ApplyResult{
					Section: settingspkg.SectionShell,
					Scope:   settingspkg.ScopeUser,
					Applied: true,
				}, nil
			},
			GetSectionFn: func(context.Context, settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section: settingspkg.SectionShell,
					Scope:   settingspkg.ScopeUser,
					Shell:   &settingspkg.ShellSection{Config: cfg},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/shell", nil)
		var before contract.SettingsShellResponse
		decodeJSON(t, response.Body.Bytes(), &before)
		if response.Code != http.StatusOK || before.Config.Sessions.Computers != nil {
			t.Fatalf("GET before update = %d %#v, want omitted computer layout", response.Code, before.Config.Sessions)
		}

		response = performRequest(
			t, fixture.Engine, http.MethodPatch, "/api/settings/shell",
			[]byte(`{"config":{"sessions":{"computers":"together"}}}`),
		)
		var mutation contract.SettingsShellMutationResponse
		decodeJSON(t, response.Body.Bytes(), &mutation)
		want := before.Config.Sessions
		want.Computers = new(contract.SettingsShellSessionComputersTogether)
		if response.Code != http.StatusOK || !mutation.Applied || !reflect.DeepEqual(mutation.Config.Sessions, want) {
			t.Fatalf("PATCH = %d %#v, want session preferences %#v", response.Code, mutation, want)
		}

		response = performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/shell", nil)
		var after contract.SettingsShellResponse
		decodeJSON(t, response.Body.Bytes(), &after)
		if response.Code != http.StatusOK || !reflect.DeepEqual(after.Config.Sessions, want) {
			t.Fatalf("GET after update = %d %#v, want session preferences %#v", response.Code, after, want)
		}
	})

	t.Run("Should map a partial always-on placement update and return the stored placement", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultShellConfig()
		service := &stubSettingsService{
			ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				if req.Shell == nil {
					t.Fatal("missing shell config")
				}
				want := compozyconfig.ShellSessionsConfig{
					AlwaysOn:         compozyconfig.ShellSessionAlwaysOnDrawer,
					AlwaysOnExplicit: true,
				}
				if req.Shell.Sessions != want {
					t.Fatalf("partial sessions = %#v, want %#v", req.Shell.Sessions, want)
				}
				cfg.Sessions.AlwaysOn = req.Shell.Sessions.AlwaysOn
				cfg.Sessions.AlwaysOnExplicit = req.Shell.Sessions.AlwaysOnExplicit
				return settingspkg.ApplyResult{
					Section: settingspkg.SectionShell,
					Scope:   settingspkg.ScopeUser,
					Applied: true,
				}, nil
			},
			GetSectionFn: func(context.Context, settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section: settingspkg.SectionShell,
					Scope:   settingspkg.ScopeUser,
					Shell:   &settingspkg.ShellSection{Config: cfg},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/shell", nil)
		var before contract.SettingsShellResponse
		decodeJSON(t, response.Body.Bytes(), &before)
		if response.Code != http.StatusOK || before.Config.Sessions.AlwaysOn != nil ||
			strings.Contains(response.Body.String(), `"always_on"`) {
			t.Fatalf(
				"GET before update = %d %s, want omitted always-on placement",
				response.Code,
				response.Body.String(),
			)
		}

		response = performRequest(
			t, fixture.Engine, http.MethodPatch, "/api/settings/shell",
			[]byte(`{"config":{"sessions":{"always_on":"drawer"}}}`),
		)
		var mutation contract.SettingsShellMutationResponse
		decodeJSON(t, response.Body.Bytes(), &mutation)
		want := before.Config.Sessions
		want.AlwaysOn = new(contract.SettingsShellSessionAlwaysOnDrawer)
		if response.Code != http.StatusOK || !mutation.Applied || !reflect.DeepEqual(mutation.Config.Sessions, want) {
			t.Fatalf("PATCH = %d %#v, want session preferences %#v", response.Code, mutation, want)
		}

		response = performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/shell", nil)
		var after contract.SettingsShellResponse
		decodeJSON(t, response.Body.Bytes(), &after)
		if response.Code != http.StatusOK || !reflect.DeepEqual(after.Config.Sessions, want) {
			t.Fatalf("GET after update = %d %#v, want session preferences %#v", response.Code, after, want)
		}
	})

	for _, tc := range []struct {
		name  string
		field string
		path  string
		value string
	}{
		{
			name:  "Should reject an unsupported computer layout before applying settings",
			field: "computers", path: "shell.sessions.computers", value: "merged",
		},
		{
			name:  "Should reject an explicit empty computer layout before applying settings",
			field: "computers", path: "shell.sessions.computers", value: "",
		},
		{
			name:  "Should reject an unsupported always-on placement before applying settings",
			field: "always_on", path: "shell.sessions.always_on", value: "sideways",
		},
		{
			name:  "Should reject an explicit empty always-on placement before applying settings",
			field: "always_on", path: "shell.sessions.always_on", value: "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			response := performRequest(
				t, fixture.Engine, http.MethodPatch, "/api/settings/shell",
				fmt.Appendf(nil, `{"config":{"sessions":{%q:%q}}}`, tc.field, tc.value),
			)
			if response.Code != http.StatusBadRequest ||
				!strings.Contains(response.Body.String(), "shell_config_invalid") ||
				!strings.Contains(response.Body.String(), tc.path) ||
				service.ApplySectionCalls != 0 {
				t.Fatalf(
					"PATCH = %d %s, apply calls = %d",
					response.Code,
					response.Body.String(),
					service.ApplySectionCalls,
				)
			}
		})
	}

	t.Run("Should accept partial scope writes and return grouping warnings and legacy revision", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultShellConfig()
		cfg.Sessions.Scope = compozyconfig.ShellSessionScopeAllWorkspaces
		cfg.Sessions.ScopeExplicit = true
		cfg.Sessions.ResolveGroupBy()
		service := &stubSettingsService{
			ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				if req.Shell == nil || req.Shell.Sessions.Scope != compozyconfig.ShellSessionScopeAllWorkspaces ||
					req.Shell.Sessions.GroupBy != "" ||
					req.Shell.Sessions.Sort != "" {
					t.Fatalf("partial request = %#v", req.Shell)
				}
				return settingspkg.ApplyResult{
					Section:  settingspkg.SectionShell,
					Scope:    settingspkg.ScopeUser,
					Applied:  true,
					Warnings: []string{compozyconfig.ShellScopeDeprecationWarning},
				}, nil
			},
			GetSectionFn: func(context.Context, settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section: settingspkg.SectionShell,
					Scope:   settingspkg.ScopeUser,
					Shell: &settingspkg.ShellSection{
						Config:        cfg,
						ScopeRevision: 2,
						Warnings:      []string{compozyconfig.ShellScopeDeprecationWarning},
					},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/shell",
			[]byte(`{"config":{"sessions":{"scope":"all-workspaces"}}}`),
		)
		var payload contract.SettingsShellMutationResponse
		decodeJSON(t, response.Body.Bytes(), &payload)
		if response.Code != http.StatusOK || !payload.Applied ||
			payload.Config.Sessions.GroupBy != contract.SettingsShellSessionGroupByProject ||
			payload.LegacyScope.Revision != 2 ||
			!payload.LegacyScope.Explicit ||
			!slices.Contains(payload.Warnings, compozyconfig.ShellScopeDeprecationWarning) {
			t.Fatalf("response=%d %#v", response.Code, payload)
		}
		response = performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/shell", nil)
		var read contract.SettingsShellResponse
		decodeJSON(t, response.Body.Bytes(), &read)
		if response.Code != http.StatusOK || read.LegacyScope != payload.LegacyScope ||
			!reflect.DeepEqual(read.Config, payload.Config) {
			t.Fatalf("read=%d %#v", response.Code, read)
		}
	})
	t.Run("Should reject invalid grouping before applying settings", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/shell",
			[]byte(`{"config":{"sessions":{"group_by":"folders"}}}`),
		)
		if response.Code != http.StatusBadRequest ||
			!strings.Contains(response.Body.String(), "shell_config_invalid") ||
			service.ApplySectionCalls != 0 {
			t.Fatalf("response=%d %s", response.Code, response.Body.String())
		}
	})
}

func TestSettingsShellAppearance(t *testing.T) {
	t.Run("Should map omitted, set and reset fonts and always return both fonts", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultShellConfig()
		cfg.Appearance.MonoFont = "JetBrains Mono"
		service := &stubSettingsService{
			ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				want := compozyconfig.ShellAppearanceConfig{UIFontExplicit: true}
				if req.Shell == nil || req.Shell.Appearance != want {
					t.Fatalf("appearance request = %#v, want ui_font reset with mono_font preserved", req.Shell)
				}
				return settingspkg.ApplyResult{
					Section: settingspkg.SectionShell,
					Scope:   settingspkg.ScopeUser,
					Applied: true,
				}, nil
			},
			GetSectionFn: func(context.Context, settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section: settingspkg.SectionShell,
					Scope:   settingspkg.ScopeUser,
					Shell:   &settingspkg.ShellSection{Config: cfg},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/shell",
			[]byte(`{"config":{"sessions":{},"appearance":{"ui_font":""}}}`),
		)
		var payload contract.SettingsShellMutationResponse
		decodeJSON(t, response.Body.Bytes(), &payload)
		appearance := payload.Config.Appearance
		if response.Code != http.StatusOK || appearance == nil || appearance.UIFont == nil ||
			appearance.MonoFont == nil || *appearance.UIFont != "" || *appearance.MonoFont != "JetBrains Mono" {
			t.Fatalf("response=%d %s", response.Code, response.Body.String())
		}
		if !strings.Contains(response.Body.String(), `"ui_font":""`) {
			t.Fatalf("response must serialize the default ui_font explicitly: %s", response.Body.String())
		}
	})
	t.Run("Should store a default text size as a reset and always return both steps", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultShellConfig()
		cfg.Appearance.LetterSpacing = compozyconfig.ShellLetterSpacingWide
		service := &stubSettingsService{
			ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				want := compozyconfig.ShellAppearanceConfig{TextSizeExplicit: true}
				if req.Shell == nil || req.Shell.Appearance != want {
					t.Fatalf("appearance request = %#v, want text_size reset with spacing preserved", req.Shell)
				}
				return settingspkg.ApplyResult{
					Section: settingspkg.SectionShell,
					Scope:   settingspkg.ScopeUser,
					Applied: true,
				}, nil
			},
			GetSectionFn: func(context.Context, settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section: settingspkg.SectionShell,
					Scope:   settingspkg.ScopeUser,
					Shell:   &settingspkg.ShellSection{Config: cfg},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/shell",
			[]byte(`{"config":{"sessions":{},"appearance":{"text_size":"default"}}}`),
		)
		var payload contract.SettingsShellMutationResponse
		decodeJSON(t, response.Body.Bytes(), &payload)
		appearance := payload.Config.Appearance
		if response.Code != http.StatusOK || appearance == nil || appearance.TextSize == nil ||
			appearance.LetterSpacing == nil || *appearance.TextSize != contract.SettingsShellTextSizeDefault ||
			*appearance.LetterSpacing != contract.SettingsShellLetterSpacingWide {
			t.Fatalf("response=%d %s", response.Code, response.Body.String())
		}
	})
	t.Run("Should reject an unknown text size before applying settings", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/shell",
			[]byte(`{"config":{"sessions":{},"appearance":{"text_size":"huge"}}}`),
		)
		if response.Code != http.StatusBadRequest ||
			!strings.Contains(response.Body.String(), "shell_config_invalid") ||
			!strings.Contains(response.Body.String(), "shell.appearance.text_size") ||
			service.ApplySectionCalls != 0 {
			t.Fatalf("response=%d %s", response.Code, response.Body.String())
		}
	})
	t.Run("Should reject an empty written step instead of resetting it", func(t *testing.T) {
		t.Parallel()
		for _, body := range []string{
			`{"config":{"sessions":{},"appearance":{"text_size":""}}}`,
			`{"config":{"sessions":{},"appearance":{"letter_spacing":""}}}`,
		} {
			service := &stubSettingsService{}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			response := performRequest(t, fixture.Engine, http.MethodPatch, "/api/settings/shell", []byte(body))
			if response.Code != http.StatusBadRequest ||
				!strings.Contains(response.Body.String(), "shell_config_invalid") ||
				service.ApplySectionCalls != 0 {
				t.Fatalf("%s: response=%d %s", body, response.Code, response.Body.String())
			}
		}
	})
	t.Run("Should reject an unsafe font family before applying settings", func(t *testing.T) {
		t.Parallel()
		service := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/shell",
			[]byte(`{"config":{"sessions":{},"appearance":{"mono_font":"Mono\"; color: red"}}}`),
		)
		if response.Code != http.StatusBadRequest ||
			!strings.Contains(response.Body.String(), "shell.appearance.mono_font") ||
			service.ApplySectionCalls != 0 {
			t.Fatalf("response=%d %s", response.Code, response.Body.String())
		}
	})
}

func (s *stubSettingsService) SetMCPApproval(
	ctx context.Context,
	req settingspkg.MCPAuthTargetRequest,
	digest string,
	revoke bool,
) (store.MCPApproval, error) {
	if s.SetMCPApprovalFn != nil {
		return s.SetMCPApprovalFn(ctx, req, digest, revoke)
	}
	return store.MCPApproval{}, settingspkg.ErrUnavailable
}

// Invariant: approval HTTP responses preserve scope, domain codes and body/status
// parity with UDS. Owner: shared API handlers; canonical Settings suite.
func TestSettingsMCPApprovalHandlers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		code   string
		status int
	}{{"", 200}, {"mcp_approval_definition_changed", 409}, {"mcp_approval_not_required", 409}, {"mcp_server_not_found", 404}} {
		t.Run("Should report approval "+tc.code, func(t *testing.T) {
			t.Parallel()
			service := &stubSettingsService{
				SetMCPApprovalFn: func(_ context.Context, req settingspkg.MCPAuthTargetRequest, digest string, revoke bool) (store.MCPApproval, error) {
					if req.Name != "sentry" || req.WorkspaceID != "ws-project" || req.ProfileName != "work" ||
						req.Scope != settingspkg.ScopeProfile ||
						(!revoke && digest != "observed") {
						t.Fatalf("approval lost identity: %+v %s", req, digest)
					}
					if tc.code != "" {
						return store.MCPApproval{}, &settingspkg.MCPApprovalError{
							Code:    tc.code,
							Message: "approval rejected",
						}
					}
					return store.MCPApproval{
						ServerName:  req.Name,
						WorkspaceID: req.WorkspaceID,
						ApprovedAt:  time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC),
					}, nil
				},
			}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			response := performRequest(
				t,
				fixture.Engine,
				http.MethodPut,
				"/api/settings/mcp-servers/sentry/approval",
				[]byte(`{"workspace_id":"ws-project","profile":"work","definition_digest":"observed"}`),
			)
			if response.Code != tc.status {
				t.Fatalf("status=%d body=%s", response.Code, response.Body)
			}
			if tc.code != "" {
				var payload contract.ErrorPayload
				decodeJSON(t, response.Body.Bytes(), &payload)
				if payload.Code != tc.code {
					t.Fatalf("domain code=%+v", payload)
				}
			} else {
				var payload contract.SettingsMCPApprovalResponse
				decodeJSON(t, response.Body.Bytes(), &payload)
				if payload.Approval.State != "allowed" || payload.Approval.Profile != "work" ||
					payload.Approval.ApprovedAt.IsZero() {
					t.Fatalf("approval=%+v", payload)
				}
				response = performRequest(
					t,
					fixture.Engine,
					http.MethodDelete,
					"/api/settings/mcp-servers/sentry/approval?workspace_id=ws-project&profile=work",
					nil,
				)
				if response.Code != http.StatusNoContent || response.Body.Len() != 0 {
					t.Fatalf("revoke=%d %s", response.Code, response.Body)
				}
			}
		})
	}
}

func (s *stubSettingsService) CheckMCPServer(
	ctx context.Context,
	req settingspkg.MCPAuthTargetRequest,
) (settingspkg.MCPServerItem, error) {
	return s.CheckMCPServerFn(ctx, req)
}

type declarationServiceStub struct{ t *testing.T }

func (s declarationServiceStub) ListProjectDeclarations(
	_ context.Context,
	workspace, profile string,
) ([]settingspkg.ProjectDeclaration, error) {
	s.t.Helper()
	if workspace != "ws-project" || profile != "work" {
		s.t.Fatalf("list scope %q %q", workspace, profile)
	}
	return []settingspkg.ProjectDeclaration{
		{
			ID:      "deploy",
			State:   "waiting",
			Digest:  "observed",
			Details: []settingspkg.ProjectDeclarationDetail{{Field: "command", Value: "deploy.sh"}},
		},
	}, nil
}

func (s declarationServiceStub) ApproveProjectDeclaration(
	_ context.Context,
	workspace, profile, id, digest string,
) (settingspkg.ProjectDeclaration, error) {
	s.t.Helper()
	if workspace != "ws-project" || profile != "work" || id != "deploy" {
		s.t.Fatalf("approval scope %q %q %q", workspace, profile, id)
	}
	if digest != "observed" {
		return settingspkg.ProjectDeclaration{}, &settingspkg.ProjectDeclarationError{
			Code:    "project_declaration_changed",
			Message: "The declaration changed.",
		}
	}
	return settingspkg.ProjectDeclaration{ID: id, State: "approved", Active: true}, nil
}

func (s declarationServiceStub) RevokeProjectDeclaration(
	_ context.Context,
	workspace, profile, id string,
) (settingspkg.ProjectDeclaration, error) {
	s.t.Helper()
	if workspace != "ws-project" || profile != "work" {
		s.t.Fatalf("revoke scope %q %q", workspace, profile)
	}
	if id != "deploy" {
		return settingspkg.ProjectDeclaration{}, &settingspkg.ProjectDeclarationError{
			Code:    "project_declaration_not_found",
			Message: "No such declaration.",
		}
	}
	return settingspkg.ProjectDeclaration{ID: id, State: "waiting"}, nil
}

func TestSettingsProjectDeclarations(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve approval warning codes beside the original messages", func(t *testing.T) {
		t.Parallel()
		result := settingspkg.ApplyResult{
			Warnings:     []string{"Other warning", "Review the project approval."},
			WarningCodes: []string{"", "project_declaration_approval_failed"},
		}
		response := core.SettingsApplyResponseFromResult(&result)
		if !slices.Equal(response.WarningCodes, result.WarningCodes) ||
			!slices.Equal(response.Warnings, result.Warnings) {
			t.Fatalf("settings warnings = %v, codes = %v", response.Warnings, response.WarningCodes)
		}
	})
	const path = "/api/settings/project-declarations"
	const query = "?workspace_id=ws-project&profile=work"
	const approval = "/deploy/approval"
	const body = `{"workspace_id":"ws-project","profile":"work","digest":"observed"}`
	for _, tc := range []struct {
		name, method, suffix, body string
		agent                      bool
		status                     int
		wantError                  string
	}{
		{"list reviewed details", http.MethodGet, query, "", false, 200, ""},
		{"approve the observed digest", http.MethodPut, approval, body, false, 200, ""},
		{"revoke approval", http.MethodDelete, approval + query, "", false, 200, ""},
		{"reject an empty scope", http.MethodGet, "", "", false, 400, "workspace_id is required"},
		{"reject a missing digest", http.MethodPut, approval, `{"workspace_id":"ws-project"}`, false, 400, "digest is required"},
		{"reject a changed declaration", http.MethodPut, approval, strings.Replace(body, "observed", "old", 1), false, 409, "project_declaration_changed"},
		{"report a missing declaration", http.MethodDelete, "/gone/approval" + query, "", false, 404, "project_declaration_not_found"},
		{"deny agent approval", http.MethodPut, approval, body, true, 403, "project_declaration_operator_only"},
		{"deny agent revocation", http.MethodDelete, approval + query, "", true, 403, "project_declaration_operator_only"},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			service := &stubSettingsService{ProjectDeclarationService: declarationServiceStub{t: t}}
			fixture := newSettingsHandlerFixture(t, "api-core-http", service, nil)
			req := httptest.NewRequestWithContext(t.Context(), tc.method, path+tc.suffix, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.agent {
				header := "X-Compozy-Session-ID"
				if tc.method == http.MethodDelete {
					header = "X-Compozy-Shell-Session"
				}
				req.Header.Set(header, "session")
			}
			res := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(res, req)
			if res.Code != tc.status {
				t.Fatalf("status %d, body %s", res.Code, res.Body)
			}
			if tc.wantError != "" {
				var payload contract.ErrorPayload
				decodeJSON(t, res.Body.Bytes(), &payload)
				got := payload.Code
				if tc.status == http.StatusBadRequest {
					got = payload.Error
				}
				if got != tc.wantError {
					t.Fatalf("error = %q, want %q", got, tc.wantError)
				}
			} else if tc.status == 200 {
				if tc.method == http.MethodGet {
					var result contract.ProjectDeclarationsResponse
					decodeJSON(t, res.Body.Bytes(), &result)
					if len(result.Declarations) != 1 || result.Declarations[0].Digest != "observed" ||
						len(result.Declarations[0].Details) != 1 ||
						result.Declarations[0].Details[0].Value != "deploy.sh" {
						t.Fatalf("list %+v", result)
					}
				} else {
					var result contract.ProjectDeclarationResponse
					decodeJSON(t, res.Body.Bytes(), &result)
					if result.Declaration.ID != "deploy" || result.Declaration.Active != (tc.method == http.MethodPut) {
						t.Fatalf("response %+v", result)
					}
				}
			}
		})
	}
}

func TestRoleSettingsAuthority(t *testing.T) {
	t.Parallel()
	fixture := newSettingsHandlerFixture(t, "api-core-http", &stubSettingsService{}, nil)
	for _, tc := range []struct{ method, path, header string }{
		{http.MethodPatch, "/api/settings/roles", "X-Compozy-Shell-Session"},
		{http.MethodPost, "/api/settings/reload", "X-Compozy-Shell-Session"},
		{http.MethodPost, "/api/settings/reload", "X-Compozy-Session-ID"},
	} {
		req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil)
		req.Header.Set(tc.header, "caller")
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, req)
		if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "person_only") {
			t.Fatalf("agent request %s with %s: %d %s", tc.path, tc.header, response.Code, response.Body)
		}
	}
}

func TestAlwaysOnSettingsAuthority(t *testing.T) {
	t.Parallel()
	const path = "/api/settings/always-on"
	for _, tc := range []struct {
		name, method, header, body string
		status                     int
		want                       string
	}{
		{"Should deny agent reads", http.MethodGet, "X-Compozy-Session-ID", "", 403, "person_only"},
		{"Should deny shell writes", http.MethodPatch, "X-Compozy-Shell-Session", "{}", 403, "person_only"},
		{"Should deny agent writes before decoding", http.MethodPatch, "X-Compozy-Session-ID", "{", 403, "person_only"},
		{"Should reject an empty patch", http.MethodPatch, "", "{}", 400, "Specify at least one"},
		{"Should reject a malformed duration", http.MethodPatch, "", `{"config":{"approval_timeout":"never"}}`, 400, "approval_timeout"},
		{"Should expose the move size", http.MethodGet, "", "", 200, `"move_max_payload_bytes":16777216`},
		{"Should expose the phase timeout", http.MethodGet, "", "", 200, `"move_phase_timeout":"10m0s"`},
		{
			"Should reject a malformed move timeout", http.MethodPatch, "",
			`{"config":{"move_phase_timeout":"never"}}`, 400, "agents.always_on.move.phase_timeout",
		},
		{"Should expose inspection commands", http.MethodGet, "", "", 200, `"git branch --list"`},
		{"Should reject changes to inspection builtins", http.MethodPatch, "", `{"config":{"inspection_builtins":[]}}`, 400, "inspection_builtins"},
		{"Should read the user configuration", http.MethodGet, "", "", 200, `"inspection":[]`},
		{"Should return the phone notice switch", http.MethodGet, "", "", 200, `"notices":false`},
		{
			"Should pass move limits, explicit zero and an empty list", http.MethodPatch, "",
			`{"expected_revision":"v1","config":{"move_max_payload_bytes":33554432,"move_phase_timeout":"3m",
 "auto_accept_per_day":0,"inspection":[],"reminder_delays":[],"quiet_hours":"","notices":false}}`, 200, `"revision":"v2"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc := &stubSettingsService{
				GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
					if req.Section != settingspkg.SectionAlwaysOn || tc.status != 200 {
						t.Fatalf("unexpected read %+v", req)
					}
					return settingspkg.SectionEnvelope{
						Section:  req.Section,
						Scope:    settingspkg.ScopeUser,
						Revision: "v1",
						AlwaysOn: &settingspkg.AlwaysOnSection{Config: compozyconfig.DefaultAlwaysOnConfig()},
					}, nil
				},
				ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
					if req.Section != settingspkg.SectionAlwaysOn || tc.status != 200 || req.ExpectedRevision != "v1" ||
						req.AlwaysOn == nil ||
						req.AlwaysOn.Config.Move.MaxPayloadBytes == nil ||
						*req.AlwaysOn.Config.Move.MaxPayloadBytes != 32<<20 ||
						req.AlwaysOn.Config.Move.PhaseTimeout == nil ||
						*req.AlwaysOn.Config.Move.PhaseTimeout != 3*time.Minute ||
						req.AlwaysOn.Notices == nil || *req.AlwaysOn.Notices ||
						req.AlwaysOn.ReminderDelays == nil || len(*req.AlwaysOn.ReminderDelays) != 0 ||
						req.AlwaysOn.QuietHours == nil || *req.AlwaysOn.QuietHours != "" ||
						req.AlwaysOn.Config.AutoAcceptPerDay == nil ||
						*req.AlwaysOn.Config.AutoAcceptPerDay != 0 ||
						req.AlwaysOn.Config.MaxProposals != nil ||
						req.AlwaysOn.Inspection == nil ||
						len(req.AlwaysOn.Inspection) != 0 {
						t.Fatalf("unexpected patch %+v", req)
					}
					return settingspkg.ApplyResult{
						Section:  req.Section,
						Scope:    settingspkg.ScopeUser,
						Applied:  true,
						Revision: "v2",
					}, nil
				},
			}
			fixture := newSettingsHandlerFixture(t, "api-core-http", svc, nil)
			req := httptest.NewRequestWithContext(t.Context(), tc.method, path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.header != "" {
				req.Header.Set(tc.header, "fixture")
			}
			res := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(res, req)
			if res.Code != tc.status || !strings.Contains(res.Body.String(), tc.want) {
				t.Fatalf("status %d body %s", res.Code, res.Body.String())
			}
		})
	}
}
