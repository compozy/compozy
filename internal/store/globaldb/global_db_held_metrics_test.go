package globaldb

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
)

func TestHeldApprovalMetrics(t *testing.T) {
	t.Parallel()
	db := openTestGlobalDB(t)
	ctx := tools.WithApprovalProfile(t.Context(), store.DefaultProfileID)
	workspace := registerWorkspaceForGlobalTests(t, db, "approval-metrics", t.TempDir())
	instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
		ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	now := db.now()
	request := pendingApprovalTestRequest(workspace, "held-metrics", now.Add(time.Hour))
	request.InstanceID, request.SessionID = instance.ID, "sess-hosted"
	request.Origin, request.ExecutorKey = tools.ApprovalOriginHostedTool, string(request.Target.ToolID)
	request.InputDigest, err = tools.ApprovalInputDigest(request.Args, "")
	if err != nil {
		t.Fatal(err)
	}
	request.RequestDigest = request.InputDigest
	if _, err := db.CreateApproval(ctx, "apr_held_metric", request, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	palette := pendingApprovalTestRequest(workspace, "palette-metrics", now.Add(time.Hour))
	if _, err := db.CreateApproval(ctx, "apr_palette_metric", palette, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	metrics, err := db.Instances().Metrics(ctx, instance.ProfileID, workspace)
	if err != nil || metrics.HeldActions["pending"] != 1 || metrics.HeldActionAgeSeconds < 60 ||
		metrics.HeldActionAgeSeconds >= 3600 {
		t.Fatalf("held metrics include an unrelated request: %+v, %v", metrics, err)
	}
	other, err := db.Instances().Metrics(ctx, instance.ProfileID, "")
	if err != nil || len(other.HeldActions) != 0 || other.HeldActionAgeSeconds != 0 {
		t.Fatalf("held metrics crossed workspaces: %+v, %v", other, err)
	}
}
