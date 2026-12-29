package httpapi

import (
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/gin-gonic/gin"
)

func registerSessionCommandRoutes(routes gin.IRouter, handlers *Handlers) {
	routes.GET("/:session_id/commands", handlers.GetSessionCommands)
	routes.POST("/:session_id/commands/:name/invoke", handlers.InvokeSessionCommand)
}

func registerSessionBatchRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.POST("/archive-stopped", handlers.ArchiveStoppedSessions)
	sessions.POST("/mark-seen", handlers.MarkSessionsSeen)
}

func registerSessionRoutes(api operatorRouteGroups, handlers *Handlers) {
	sessionOperations := api.group("", remoteproto.ScopeSessions)
	core.RegisterExtensionAssetRoutes(sessionOperations, handlers.BaseHandlers)
	api.group("", remoteproto.ScopeFilesW).
		POST("/workspaces/:workspace_id/checkpoints/recover", handlers.RecoverCheckoutRewind)
	registerSessionProcessRoutes(sessionOperations, handlers)
	sessionOperations.GET("/mobile/session-options", handlers.GetMobileSessionOptions)
	sessionOperations.GET("/mobile/runtime-options", handlers.GetMobileRuntimeOptions)
	sessions := sessionOperations.Group("/sessions")
	sessions.GET("", handlers.ListSessions)
	sessions.GET("/facets", handlers.ListSessionFacets)
	sessions.GET("/rows", handlers.ListSessionRows)
	sessions.GET("/catalog-stream", handlers.StreamSessionCatalog)
	sessions.GET("/attention-summary", handlers.SessionAttentionSummary)
	sessions.GET("/finished-summary", handlers.SummarizeFinishedSessions)
	sessions.GET("/agent-choices", handlers.ListSessionAgentChoices)
	registerSessionHistoryCleanupRoutes(sessions, handlers)
	registerSessionSearchRoutes(sessions, handlers)
	registerSessionBatchRoutes(sessions, handlers)
	sessions.GET("/:session_id", handlers.GetSessionByID)
	sessions.POST("/:session_id/pull-request/refresh", handlers.RefreshSessionPullRequest)
	sessions.GET("/:session_id/owner", handlers.GetSessionOwner)
	registerSessionReadRoutes(sessions, handlers)
	registerSessionComponentRoutes(sessions, handlers)
	sessions.POST("", handlers.CreateSession)

	registerSubagentRoutes(sessionOperations, handlers)
	registerSessionLayoutRoutes(sessionOperations, handlers)
	core.RegisterSessionLabelRoutes(sessionOperations, handlers.BaseHandlers)
	const path = "/workspaces/:workspace_id/sessions"
	workspaceSessions := sessionOperations.Group(path)
	workspaceSessions.GET("", handlers.ListSessions)
	workspaceSessions.GET("/rows", handlers.ListSessionRows)
	core.RegisterSessionPanelRoutes(workspaceSessions, handlers.BaseHandlers)
	core.RegisterSessionToolGrantRoutes(workspaceSessions, handlers.BaseHandlers)
	registerSessionLinkRoutes(workspaceSessions, handlers)
	workspaceSessions.GET("/:session_id/subagents", handlers.ListSessionSubagents)
	workspaceSessions.GET("/:session_id/monitors", handlers.ListSessionMonitors)
	workspaceSessions.POST("/:session_id/monitors/:monitor_id/cancel", handlers.CancelSessionMonitor)
	workspaceSessions.GET("/:session_id", handlers.GetSession)
	registerSessionMCPRoutes(api.group(path, remoteproto.ScopeSettings), handlers)
	workspaceSessions.PATCH("/:session_id", handlers.RenameSession)
	registerSessionParentRoutes(workspaceSessions, handlers)
	registerSessionGoalRoutes(workspaceSessions, handlers)
	registerSessionCommandRoutes(workspaceSessions, handlers)
	registerSessionFileRoutes(api, path, handlers)
	workspaceSessions.POST("/:session_id/soul/refresh", handlers.RefreshSessionSoul)
	workspaceSessions.GET("/:session_id/health", handlers.GetSessionHealth)
	workspaceSessions.POST("/:session_id/wait", handlers.SessionWait)
	workspaceSessions.POST("/:session_id/presence", handlers.SessionPresence)
	workspaceSessions.GET("/:session_id/inspect", handlers.InspectSession)
	registerSessionLifecycleRoutes(workspaceSessions, handlers)
	workspaceSessions.POST("/:session_id/move", handlers.MoveSession)
	workspaceSessions.POST("/:session_id/attach", handlers.AttachSession)
	api.group(path, remoteproto.ScopeFilesW).POST("/:session_id/worktree-fork", handlers.ForkSessionToWorktree)
	workspaceSessions.PUT("/:session_id/worktree", handlers.BindSessionWorktree)
	workspaceSessions.DELETE("/:session_id/worktree", handlers.UnbindSessionWorktree)
	workspaceSessions.POST("/:session_id/repair", handlers.RepairSession)
	core.RegisterSessionConversationRoutes(workspaceSessions, handlers.BaseHandlers)
	registerSessionDeriveRoutes(workspaceSessions, handlers)
	registerSessionRuntimeRoutes(workspaceSessions, handlers)
	registerSessionPromptRoutes(workspaceSessions, handlers)
	registerSessionReadRoutes(workspaceSessions, handlers)
	registerSessionSummaryRoutes(workspaceSessions, handlers)
	registerSessionDecisionRoutes(workspaceSessions, handlers)
}

func registerSessionDecisionRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.GET("/:session_id/interactions", handlers.ListSessionInteractions)
	sessions.GET("/:session_id/pending-interactions", handlers.ListSessionInteractions)
	sessions.GET("/:session_id/interactions/:request_id", handlers.GetSessionInteraction)
	sessions.POST("/:session_id/approve", handlers.approveSession)
	sessions.GET("/:session_id/clarifications", handlers.ListSessionClarifications)
	sessions.POST("/:session_id/clarifications/:request_id/answer", handlers.AnswerSessionClarification)
}

func registerSubagentRoutes(api gin.IRouter, handlers *Handlers) {
	const path = "/workspaces/:workspace_id/subagents/:subagent_id"
	api.GET(path, handlers.GetSubagent)
	api.POST(path+"/cancel", handlers.CancelSubagent)
	api.DELETE(path, handlers.DeleteSubagent)
	api.POST(path+"/archive", handlers.ArchiveSubagent)
	api.POST(path+"/unarchive", handlers.UnarchiveSubagent)
	api.PATCH(path, handlers.RenameSubagent)
}

func registerSessionSummaryRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.GET("/:session_id/recap", handlers.SessionRecap)
	sessions.GET("/:session_id/usage", handlers.SessionUsage)
	sessions.GET("/:session_id/usage/turns", handlers.SessionUsageTurns)
}

func registerSessionProcessRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/processes", handlers.ListProcesses)
	api.POST("/processes/terminate", handlers.TerminateProcesses)
	workspaceSessions := api.Group("/workspaces/:workspace_id/sessions")
	workspaceSessions.GET("/:session_id/processes", handlers.ListSessionProcesses)
	workspaceSessions.POST("/:session_id/processes/terminate", handlers.TerminateSessionProcesses)
}

// registerSessionTreeRoutes keeps the archive and its with_children read together.
func registerSessionTreeRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.POST("/:session_id/archive", handlers.ArchiveSession)
	sessions.GET("/:session_id/descendants", handlers.ListSessionDescendants)
}

func registerSessionReadRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.GET("/:session_id/stream", handlers.StreamSession)
	sessions.GET("/:session_id/history", handlers.SessionHistory)
	sessions.GET("/:session_id/events", handlers.SessionEvents)
	sessions.GET("/:session_id/status", handlers.GetSessionStatus)
	sessions.GET("/:session_id/transcript", handlers.SessionTranscript)
	sessions.GET("/:session_id/transcript/inherited", handlers.SessionInheritedTranscript)
	sessions.GET("/:session_id/transcript/search", handlers.SessionTranscriptSearch)
	sessions.GET("/:session_id/transcript/outline", handlers.SessionTranscriptOutline)
	sessions.GET("/:session_id/transcript/images/:digest", sameOriginFetchGuard, handlers.SessionTranscriptImage)
	sessions.GET("/:session_id/transcript/tools/:tool_call_id", handlers.SessionTranscriptTool)
	sessions.GET("/:session_id/trace", handlers.SessionTrace)
}

func registerSessionLinkRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.GET("/:session_id/links", handlers.ListSessionLinkedWork)
	sessions.GET("/:session_id/link-candidates", handlers.SearchSessionWorkCandidates)
	sessions.POST("/:session_id/links", handlers.AddSessionWorkLink)
	sessions.DELETE("/:session_id/links", handlers.RemoveSessionWorkLink)
	sessions.POST("/:session_id/links/refresh", handlers.RefreshSessionWorkLink)
}

func registerSessionLayoutRoutes(api gin.IRouter, handlers *Handlers) {
	folders := api.Group("/workspaces/:workspace_id/session-folders")
	folders.GET("", handlers.ListSessionFolders)
	folders.POST("", handlers.CreateSessionFolder)
	folders.PATCH("/:folder_id", handlers.RenameSessionFolder)
	folders.DELETE("/:folder_id", handlers.DeleteSessionFolder)
	order := api.Group("/workspaces/:workspace_id/session-order")
	order.PUT("/folders", handlers.ReorderSessionFolders)
	order.PUT("/sessions", handlers.ReorderSessions)
	workspaceFolders := api.Group("/workspace-folders")
	workspaceFolders.GET("", handlers.GetWorkspaceLayout)
	workspaceFolders.POST("", handlers.CreateWorkspaceFolder)
	workspaceFolders.PATCH("/:folder_id", handlers.RenameWorkspaceFolder)
	workspaceFolders.DELETE("/:folder_id", handlers.DeleteWorkspaceFolder)
	workspaceOrder := api.Group("/workspace-order")
	workspaceOrder.PUT("/folders", handlers.ReorderWorkspaceFolders)
	workspaceOrder.PUT("/workspaces", handlers.ReorderWorkspaces)
	workspaceOrder.POST("/move", handlers.MoveWorkspace)
}

func registerSessionFileRoutes(api operatorRouteGroups, path string, handlers *Handlers) {
	reads := api.group(path, remoteproto.ScopeFilesR)
	reads.GET("/:session_id/files", handlers.SearchSessionFiles)
	reads.GET("/:session_id/files/entries", handlers.ListSessionFileEntries)
	reads.GET("/:session_id/files/find", handlers.FindSessionFiles)
	reads.GET("/:session_id/files/search", handlers.SearchSessionFileContents)
	reads.GET("/:session_id/files/content", handlers.ReadSessionFileContent)
	reads.GET("/:session_id/files/raw/*path", handlers.ReadSessionFileBytes)
	reads.GET("/:session_id/changes", handlers.GetSessionChanges)
	reads.GET("/:session_id/changes/patches", handlers.GetSessionChangePatches)
	reads.GET("/:session_id/changes/contents", handlers.GetSessionChangeContents)
	reads.GET("/:session_id/changes/bases", handlers.ListSessionChangeBases)
	reads.GET("/:session_id/attachments/:attachment_id/bytes", handlers.ReadSessionAttachmentBytes)

	writes := api.group(path, remoteproto.ScopeFilesW)
	writes.POST("/:session_id/attachments", handlers.UploadSessionAttachment)
	writes.DELETE("/:session_id/attachments/:attachment_id", handlers.DeleteSessionAttachment)
}

func registerSessionParentRoutes(workspaceSessions gin.IRouter, handlers *Handlers) {
	workspaceSessions.PUT("/:session_id/parent", handlers.SetSessionParent)
	workspaceSessions.DELETE("/:session_id/parent", handlers.ClearSessionParent)
	workspaceSessions.POST("/:session_id/move-to-profile", handlers.MoveSessionToProfile)
}

func registerSessionRuntimeRoutes(workspaceSessions gin.IRouter, handlers *Handlers) {
	workspaceSessions.PUT("/:session_id/runtime", handlers.SetSessionRuntime)
	workspaceSessions.DELETE("/:session_id/runtime", handlers.ClearSessionRuntime)
}

func registerSessionPromptRoutes(workspaceSessions gin.IRouter, handlers *Handlers) {
	workspaceSessions.POST("/:session_id/prompt", handlers.promptSession)
	workspaceSessions.POST("/:session_id/prompt/cancel", handlers.CancelSessionPrompt)
	workspaceSessions.POST("/:session_id/steer", handlers.steerSessionPrompt)
	workspaceSessions.GET("/:session_id/prompt/queue", handlers.listSessionInputs)
	workspaceSessions.DELETE("/:session_id/prompt/queue", handlers.HandleClearSessionInputs)
	workspaceSessions.PUT("/:session_id/prompt/queue/:queue_entry_id", handlers.replaceSessionInput)
	workspaceSessions.POST("/:session_id/prompt/queue/:queue_entry_id/steer", handlers.promoteSessionInput)
	workspaceSessions.DELETE("/:session_id/prompt/queue/:queue_entry_id", handlers.cancelQueuedSessionPrompt)
}

func registerSessionLifecycleRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.DELETE("/:session_id", handlers.DeleteSession)
	sessions.POST("/:session_id/stop", handlers.StopSession)
	registerSessionTreeRoutes(sessions, handlers)
	sessions.POST("/:session_id/later", handlers.MoveSessionToLater)
	sessions.POST("/:session_id/resume-later", handlers.ResumeSessionFromLater)
	sessions.POST("/:session_id/pin", handlers.PinSession)
	sessions.DELETE("/:session_id/pin", handlers.UnpinSession)
	sessions.POST("/:session_id/mark-seen", handlers.MarkSessionSeen)
	sessions.POST("/:session_id/unarchive", handlers.UnarchiveSession)
}

// registerSessionSearchRoutes has only static paths, which come before the session ID parameter.
func registerSessionSearchRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.GET("/search", handlers.SearchSessions)
	sessions.GET("/search/preview", handlers.PreviewSessionSearch)
	sessions.GET("/search/index", handlers.GetSessionSearchIndex)
	sessions.POST("/search/index/rebuild", handlers.RebuildSessionSearchIndex)
}

// registerSessionHistoryCleanupRoutes keeps the archived-history cleanup plan, status and stop together.
func registerSessionHistoryCleanupRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.GET("/history-cleanup", handlers.GetSessionHistoryCleanup)
	sessions.POST("/history-cleanup", handlers.PlanSessionHistoryCleanup)
	sessions.POST("/history-cleanup/stop", handlers.StopSessionHistoryCleanup)
}

func registerSessionMCPRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.GET("/:session_id/mcp", handlers.GetSessionMCP)
	sessions.POST("/:session_id/mcp/servers/:name/check", handlers.privilegedMutationGuard(), handlers.CheckSessionMCP)
}

func registerSessionDeriveRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.POST("/:session_id/continue", handlers.ContinueSession)
	sessions.POST("/:session_id/fork", handlers.ForkSession)
	sessions.GET("/:session_id/derive/preview", handlers.PreviewSessionDerive)
	sessions.POST("/:session_id/sides", handlers.OpenSessionSide)
	sessions.GET("/:session_id/sides", handlers.ListSessionSides)
	sessions.POST("/:session_id/promote", handlers.PromoteSessionSide)
	sessions.DELETE("/:session_id/sides/:side_id", handlers.DeleteSessionSide)
}

func registerSessionComponentRoutes(sessions gin.IRouter, handlers *Handlers) {
	sessions.GET("/:session_id/components/library", handlers.SessionComponentLibrary)
	sessions.POST("/:session_id/components/resolve", handlers.ResolveSessionComponent)
	sessions.GET("/:session_id/components/:block_id/actions", handlers.SessionComponentActions)
	sessions.POST(
		"/:session_id/components/:block_id/actions/:action_id",
		handlers.privilegedMutationGuard(),
		handlers.RunSessionComponentAction,
	)
	sessions.POST(
		"/:session_id/components/:block_id/live",
		handlers.privilegedMutationGuard(),
		handlers.OpenSessionComponentLive,
	)
	sessions.GET("/:session_id/components/:block_id/live/:view_session/stream", handlers.StreamSessionComponentLive)
	sessions.POST(
		"/:session_id/components/:block_id/live/:view_session/events",
		handlers.privilegedMutationGuard(),
		handlers.AdmitSessionComponentLiveEvent,
	)
	sessions.DELETE(
		"/:session_id/components/:block_id/live/:view_session",
		handlers.privilegedMutationGuard(),
		handlers.CloseSessionComponentLive,
	)
}

func registerSessionGoalRoutes(workspaceSessions gin.IRouter, handlers *Handlers) {
	workspaceSessions.GET("/:session_id/goal", handlers.GetSessionGoal)
	workspaceSessions.POST("/:session_id/goal", handlers.MutateSessionGoal)
}
