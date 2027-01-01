package udsapi

import "github.com/gin-gonic/gin"

func registerAutomationRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/automation/suggestions", handlers.ListAutomationSuggestions)
	suggestions := api.Group("/workspaces/:workspace_id/automation/suggestions")
	{
		suggestions.GET("", handlers.ListAutomationSuggestions)
		suggestions.POST("/:suggestion_id/accept", handlers.AcceptAutomationSuggestion)
		suggestions.POST("/:suggestion_id/dismiss", handlers.DismissAutomationSuggestion)
	}

	automationGroup := api.Group("/automation")
	{
		automationGroup.POST("/jobs/:id/precheck/test", handlers.TestAutomationPrecheck)
		automationGroup.GET("/jobs/:id/discarded", handlers.ListAutomationJobDiscardedEvents)
		automationGroup.GET("/triggers/:id/discarded", handlers.ListAutomationTriggerDiscardedEvents)
		automationGroup.GET("/trigger-templates", handlers.ListAutomationTriggerTemplates)
		automationGroup.POST("/discarded/:event_id/run", handlers.ReplayAutomationDiscardedEvent)
		jobs := automationGroup.Group("/jobs")
		jobs.GET("", handlers.ListAutomationJobs)
		jobs.POST("", handlers.CreateAutomationJob)
		jobs.GET("/:id", handlers.GetAutomationJob)
		jobs.PATCH("/:id", handlers.UpdateAutomationJob)
		jobs.DELETE("/:id", handlers.DeleteAutomationJob)
		jobs.POST("/:id/trigger", handlers.TriggerAutomationJob)
		jobs.GET("/:id/runs", handlers.AutomationJobRuns)

		triggers := automationGroup.Group("/triggers")
		triggers.GET("", handlers.ListAutomationTriggers)
		triggers.POST("", handlers.CreateAutomationTrigger)
		triggers.GET("/:id", handlers.GetAutomationTrigger)
		triggers.PATCH("/:id", handlers.UpdateAutomationTrigger)
		triggers.DELETE("/:id", handlers.DeleteAutomationTrigger)
		triggers.GET("/:id/runs", handlers.AutomationTriggerRuns)

		runs := automationGroup.Group("/runs")
		runs.GET("", handlers.ListAutomationRuns)
		runs.GET("/:id", handlers.GetAutomationRun)
		runs.POST("/:id/cancel", handlers.CancelAutomationRun)
	}
}

func registerLoopRoutes(api gin.IRouter, handlers *Handlers) {
	api.GET("/loop-runs", handlers.ListLoopRuns)
	api.GET("/loop-executions", handlers.ListLoopExecutions)
	api.GET("/loop-executions/summary", handlers.SummarizeLoopExecutions)
	api.GET("/loop-nodes", handlers.ListLoopNodes)
	api.GET("/loop-requests", handlers.ListLoopRequests)
	api.GET("/loops", handlers.ListLoops)
	loops := api.Group("/workspaces/:workspace_id/loops")
	{
		loops.GET("", handlers.ListLoops)
		loops.POST("", handlers.CreateLoop)
		loops.GET("/:name", handlers.GetLoop)
		loops.PATCH("/:name", handlers.PatchLoop)
		loops.DELETE("/:name", handlers.DeleteLoop)
		loops.POST("/:name/validate", handlers.ValidateLoop)
		loops.POST("/:name/run", handlers.RunLoop)
		loops.GET("/:name/config", handlers.GetLoopConfig)
		loops.PUT("/:name/config", handlers.PutLoopConfig)
		loops.GET("/:name/input-defaults", handlers.GetLoopInputDefaults)
		loops.PUT("/:name/input-defaults", handlers.PutLoopInputDefaults)
		loops.GET("/:name/input-defaults/:key", handlers.GetLoopInputDefault)
		loops.PUT("/:name/input-defaults/:key", handlers.PutLoopInputDefault)
		loops.DELETE("/:name/input-defaults/:key", handlers.DeleteLoopInputDefault)
		loops.GET("/:name/annotations", handlers.GetLoopAnnotations)
		loops.PUT("/:name/annotations", handlers.PutLoopAnnotations)
	}

	runs := api.Group("/workspaces/:workspace_id/loop-runs")
	{
		runs.GET("", handlers.ListLoopRuns)
		runs.GET("/:run_id", handlers.GetLoopRun)
		runs.GET("/:run_id/nodes", handlers.GetLoopRunNodes)
		runs.GET("/:run_id/executions", handlers.ListLoopExecutions)
		runs.GET("/:run_id/executions/:execution_id", handlers.GetLoopExecution)
		runs.GET("/:run_id/executions/:execution_id/result", handlers.ReadLoopExecutionResult)
		runs.POST("/:run_id/nodes/requeue", handlers.BulkRequeueLoopNodes)
		runs.POST("/:run_id/nodes/cancel", handlers.BulkCancelLoopNodes)
		runs.POST("/:run_id/nodes/amend", handlers.BulkAmendLoopNodes)
		runs.GET("/:run_id/briefing", handlers.GetLoopRunBriefing)
		runs.GET("/:run_id/timeline", handlers.GetLoopRunTimeline)
		runs.GET("/:run_id/diff", handlers.DiffLoopRun)
		runs.POST("/:run_id/rerun", handlers.RerunLoopRun)
		runs.POST("/:run_id/fork", handlers.ForkLoopRun)
		runs.GET("/:run_id/turns", handlers.ListGoalTurns)
		runs.POST("/:run_id/cancel", handlers.CancelLoopRun)
		runs.POST("/:run_id/pause", handlers.PauseLoopRun)
		runs.POST("/:run_id/resume", handlers.ResumeLoopRun)
		runs.POST("/:run_id/approve", handlers.ApproveLoopRun)
		runs.POST("/:run_id/nodes/:node_id/pause", handlers.PauseLoopNode)
		runs.POST("/:run_id/nodes/:node_id/resume", handlers.ResumeLoopNode)
		runs.POST("/:run_id/nodes/:node_id/cancel", handlers.CancelLoopNode)
		runs.POST("/:run_id/nodes/:node_id/requeue", handlers.RequeueLoopNode)
		runs.GET("/:run_id/nodes/:node_id/request", handlers.GetLoopRequest)
		runs.POST("/:run_id/nodes/:node_id/respond", handlers.RespondLoopRequest)
		runs.POST("/:run_id/nodes/:node_id/amend", handlers.AmendLoopNode)
		runs.GET("/:run_id/events", handlers.StreamLoopRunEvents)
	}

	requests := api.Group("/workspaces/:workspace_id/loop-requests")
	{
		requests.GET("", handlers.ListLoopRequests)
	}

	api.GET("/workspaces/:workspace_id/loop-nodes", handlers.ListLoopNodes)
}
