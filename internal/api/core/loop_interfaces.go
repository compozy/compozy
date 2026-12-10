package core

import (
	"context"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// LoopService exposes the daemon-owned Loop public API facade to transports.
type LoopService interface {
	ListLoops(
		ctx context.Context,
		workspaceID string,
		query looppkg.CatalogQuery,
	) (contract.LoopsResponse, error)
	CreateLoop(
		ctx context.Context,
		workspaceID string,
		profileID string,
		req contract.CreateLoopRequest,
	) (contract.LoopResponse, error)
	GetLoop(ctx context.Context, workspaceID string, profileID string, name string) (contract.LoopResponse, error)
	PatchLoop(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
		req contract.PatchLoopRequest,
	) (contract.LoopResponse, error)
	ValidateLoop(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
		req contract.ValidateLoopRequest,
	) (contract.LoopValidationResponse, error)
	DeleteLoop(ctx context.Context, workspaceID string, profileID string, name string) error
	RunLoop(
		ctx context.Context,
		workspaceID string,
		name string,
		input LoopRunInput,
	) (contract.RunLoopResponse, error)
	GetLoopConfig(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
	) (contract.LoopConfigResponse, error)
	PutLoopConfig(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
		req contract.PutLoopConfigRequest,
	) (contract.LoopConfigResponse, error)
	GetLoopInputDefaults(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
		scope contract.LoopInputDefaultsScope,
	) (contract.LoopInputDefaultsResponse, error)
	GetLoopInputDefault(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
		key string,
		scope contract.LoopInputDefaultsScope,
	) (contract.LoopInputDefaultResponse, error)
	PutLoopInputDefaults(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
		req contract.PutLoopInputDefaultsRequest,
	) (contract.LoopInputDefaultsResponse, error)
	PutLoopInputDefault(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
		key string,
		req contract.PutLoopInputDefaultRequest,
	) (contract.LoopInputDefaultResponse, error)
	DeleteLoopInputDefault(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
		key string,
		scope contract.LoopInputDefaultsScope,
	) (contract.DeleteLoopInputDefaultResponse, error)
	GetLoopAnnotations(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
	) (contract.LoopAnnotationsResponse, error)
	PutLoopAnnotations(
		ctx context.Context,
		workspaceID string,
		profileID string,
		name string,
		req contract.PutLoopAnnotationsRequest,
	) (contract.LoopAnnotationsResponse, error)
	ListLoopRuns(ctx context.Context, workspaceID string, query LoopRunListQuery) (contract.LoopRunsResponse, error)
	GetLoopRun(
		ctx context.Context,
		workspaceID string,
		runID string,
		readScope actorpkg.ReadScope,
	) (contract.LoopRunResponse, error)
	DiffLoopRun(
		ctx context.Context,
		workspaceID string,
		runID string,
		query looppkg.DiffQuery,
	) (contract.LoopDiffResponse, error)
	RerunLoopRun(
		context.Context,
		string,
		string,
		contract.RerunLoopRequest,
		actorpkg.Context,
	) (contract.RerunLoopResponse, error)
	ForkLoopRun(
		context.Context,
		string,
		string,
		contract.ForkLoopRequest,
		actorpkg.Context,
	) (contract.ForkLoopResponse, error)
	GetSessionGoal(ctx context.Context, workspaceID string, sessionID string) (*session.GoalSnapshot, error)
	ListGoalTurns(
		ctx context.Context,
		workspaceID string,
		runID string,
		query GoalTurnListQuery,
	) (session.GoalTurnPage, error)
	CancelLoopRun(
		ctx context.Context,
		workspaceID string,
		runID string,
		actor actorpkg.Context,
	) (contract.LoopMutationResponse, error)
	PauseLoopNode(
		ctx context.Context,
		workspaceID string,
		runID string,
		nodeID string,
		req contract.LoopNodePauseRequest,
		actor actorpkg.Context,
	) (contract.LoopMutationResponse, error)
	ResumeLoopNode(
		ctx context.Context,
		workspaceID string,
		runID string,
		nodeID string,
		req contract.LoopNodeResumeRequest,
		actor actorpkg.Context,
	) (contract.LoopMutationResponse, error)
	CancelLoopNode(
		ctx context.Context,
		workspaceID string,
		runID string,
		nodeID string,
		req contract.LoopNodeMutationRequest,
		actor actorpkg.Context,
	) (contract.LoopMutationResponse, error)
	RequeueLoopNode(
		ctx context.Context,
		workspaceID string,
		runID string,
		nodeID string,
		req contract.LoopNodeMutationRequest,
		actor actorpkg.Context,
	) (contract.LoopMutationResponse, error)
	ListLoopNodes(
		ctx context.Context,
		workspaceID string,
		query LoopNodeListQuery,
	) (contract.LoopNodeInventoryResponse, error)
	PauseLoopRun(ctx context.Context, workspaceID string, runID string, actor actorpkg.Context) error
	ResumeLoopRun(ctx context.Context, workspaceID string, runID string, actor actorpkg.Context) error
	ApproveLoopRun(
		ctx context.Context,
		workspaceID string,
		runID string,
		req contract.ApproveLoopRunRequest,
		actor actorpkg.Context,
	) error
	ListLoopRequests(context.Context, string, LoopRequestListQuery) (contract.LoopRequestsResponse, error)
	GetLoopRequest(
		context.Context,
		string,
		string,
		int,
		string,
		int,
		actorpkg.ReadScope,
	) (contract.LoopRequestPayload, error)
	RespondLoopRequest(
		context.Context,
		string,
		string,
		string,
		contract.RespondLoopRequest,
		actorpkg.Context,
	) (contract.RespondLoopRequestResponse, error)
	AmendLoopNode(
		context.Context,
		string,
		string,
		string,
		contract.LoopNodeAmendRequest,
		actorpkg.Context,
	) (contract.LoopNodeAmendResponse, error)
	ListLoopRunEvents(
		ctx context.Context,
		workspaceID string,
		runID string,
		afterSeq int64,
		readScope store.ReadScope,
	) ([]contract.LoopRunEventPayload, error)
}

// GoalCommandService is the authenticated structured Goal mutation seam shared by HTTP, UDS, CLI, and tools.
type GoalCommandService interface {
	Handle(
		context.Context,
		string,
		string,
		session.PromptCaller,
		session.GoalCommand,
	) (session.GoalDispatchDecision, error)
}

// LoopRunReadService is the computed read contract used by run-read routes.
type LoopRunReadService interface {
	GetLoopRunNodes(
		context.Context,
		string,
		string,
		looppkg.RosterQuery,
		actorpkg.ReadScope,
	) (contract.LoopRunNodesResponse, error)
	GetLoopRunBriefing(context.Context, string, string, actorpkg.ReadScope) (contract.LoopBriefingResponse, error)
	GetLoopRunTimeline(
		context.Context,
		string,
		string,
		looppkg.TimelineQuery,
		actorpkg.ReadScope,
	) (contract.LoopTimelineResponse, error)
}

// LoopRunInput carries the resolved owner and transport context for one Loop start.
type LoopRunInput struct {
	Request   contract.RunLoopRequest
	ProfileID string
	StartKind dsl.StartKind
	Actor     actorpkg.Context
	Dry       bool
}

// LoopRunListQuery contains HTTP/UDS list filters for loop runs.
type LoopRunListQuery struct {
	Order         string
	AllWorkspaces bool
	WorkspaceIDs  []string
	ReadScope     store.ReadScope
	LoopName      string
	Status        string
	Origin        string
	OriginSession string
	Live          *bool
	Cursor        string
	Limit         int
}

// LoopRequestListQuery contains request inventory filters shared by HTTP and UDS.
type LoopRequestListQuery struct {
	AllWorkspaces bool
	WorkspaceIDs  []string
	ReadScope     store.ReadScope
	RunID         string
	State         string
	Cursor        string
	Limit         int
}

// LoopNodeListQuery contains workspace node-inventory filters.
type LoopNodeListQuery struct {
	AllWorkspaces bool
	WorkspaceIDs  []string
	ReadScope     store.ReadScope
	State         string
	LoopName      string
	RunID         string
	Cursor        string
	Limit         int
}

// GoalTurnListQuery contains validated public turn-audit filters.
type GoalTurnListQuery struct {
	ReadScope actorpkg.ReadScope
	NodeID    string
	ItemIndex *int
	AfterSeq  int64
	Limit     int
}
