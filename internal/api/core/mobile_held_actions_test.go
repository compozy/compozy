package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

type mobileActionOwner struct {
	agentinstance.InstanceStore
	instance agentinstance.Instance
}

func (m mobileActionOwner) Get(_ context.Context, id string) (agentinstance.Instance, error) {
	if id != m.instance.ID {
		return agentinstance.Instance{}, agentinstance.ErrNotFound
	}
	return m.instance, nil
}

type mobileOperationStore struct {
	core.OperationStore
	profile, owner string
	proof          operations.Proof
}

func (s *mobileOperationStore) ListMobileUncertain(
	_ context.Context,
	profile, id string,
) ([]operations.Operation, error) {
	s.profile, s.owner = profile, id
	return []operations.Operation{
		{ID: "op", State: operations.Uncertain, InstanceID: "own", WorkspaceID: "ws", SessionID: "parent"},
	}, nil
}

func (s *mobileOperationStore) Resolve(_ context.Context, id string, p operations.Proof) error {
	if id != "op" || p.InstanceID != "own" {
		return operations.ErrProofRequired
	}
	s.proof = p
	return nil
}

func (s *mobileOperationStore) Get(context.Context, string) (operations.Operation, error) {
	return operations.Operation{ID: "op", State: operations.Resolved, InstanceID: "own", SessionID: "parent"}, nil
}

func TestPhoneActionAuthorization(t *testing.T) {
	t.Parallel()
	phone := testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
	owner := agentinstance.Instance{ID: "own", WorkspaceID: "ws", ProfileID: store.DefaultProfileID, State: "active"}
	coordinator := &heldCoordinatorStub{}
	repo := &mobileOperationStore{}
	h := newCmdPaletteHandlers(nil, coordinator)
	h.AgentInstances = &core.AgentInstanceAPI{
		Operations: repo,
		Store:      mobileActionOwner{instance: owner},
		Authority:  agentinstance.Authority{Callers: instanceAPIInputs{instance: owner}},
	}
	router := gin.New()
	router.GET("/approvals", h.ListPendingToolApprovals)
	router.GET("/approvals/:id", h.GetPendingToolApproval)
	router.POST("/approvals/:id/resolve", h.ResolvePendingToolApproval)
	router.GET("/agents/:id/operations", h.ListAgentInstanceOperations)
	router.POST("/agents/:id/operations/:operation_id/resolve", h.ResolveAgentInstanceOperation)
	request := func(path, body, shell string, status int) string {
		t.Helper()
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		req := httptest.NewRequestWithContext(phone, method, path, strings.NewReader(body))
		if shell != "" {
			req.Header.Set(agentidentity.HeaderShellSession, shell)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != status {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, response.Code, status, response.Body)
		}
		return response.Body.String()
	}
	held := tools.ApprovalStatus{
		ApprovalID:     "approval",
		ApprovalStatus: tools.ApprovalPending,
		SessionID:      "parent",
		InstanceID:     "own",
		ProfileID:      store.DefaultProfileID,
		WorkspaceID:    "ws",
		Origin:         tools.ApprovalOriginHostedTool,
		Args:           json.RawMessage(`{"subject":"Report"}`),
	}
	for _, change := range []func(*tools.ApprovalStatus){
		func(s *tools.ApprovalStatus) { s.Origin = tools.ApprovalOriginPalette },
		func(s *tools.ApprovalStatus) { s.Origin = tools.ApprovalOriginComponent },
		func(s *tools.ApprovalStatus) { s.ProfileID = "foreign" },
		func(s *tools.ApprovalStatus) { s.InstanceID = "other" },
		func(s *tools.ApprovalStatus) { s.InstanceID = "" },
	} {
		coordinator.status = held
		change(&coordinator.status)
		if list := request("/approvals", "", "", 200); strings.Contains(list, "Report") {
			t.Fatalf("unscoped list: %s", list)
		}
		request("/approvals/approval", "", "", 404)
		request("/approvals/approval/resolve", `{"decision":"approved"}`, "", 404)
		request("/approvals/approval/resolve", `{"decision":"denied"}`, "", 404)
		if coordinator.resolvedID != "" {
			t.Fatalf("resolved %q", coordinator.resolvedID)
		}
	}
	coordinator.status = held
	request("/approvals/approval/resolve", `{"decision":"approved"}`, "agent", 403)
	if list := request(
		"/approvals",
		"",
		"",
		200,
	); !strings.Contains(list, `"workspace_id":"ws"`) ||
		!strings.Contains(list, "Report") {
		t.Fatal(list)
	}
	coordinator.status.Origin = tools.ApprovalOriginProviderRequest
	request("/approvals/approval", "", "", 200)
	request("/approvals/approval/resolve", `{"decision":"denied"}`, "", 200)
	if coordinator.resolvedID != "approval" {
		t.Fatal("missing held decision")
	}
	const all = "/agents/@all/operations?state=uncertain"
	request(all, "", "agent", 403)
	request(all+"&profile=other", "", "", 403)
	request("/agents/@all/operations?state=confirmed", "", "", 403)
	if list := request(
		all,
		"",
		"",
		200,
	); !strings.Contains(list, `"workspace_id":"ws"`) || repo.profile != store.DefaultProfileID ||
		repo.owner != "" {
		t.Fatal(list)
	}
	request("/agents/own/operations?state=uncertain", "", "", 200)
	if repo.owner != "own" {
		t.Fatal("lost instance filter")
	}
	for _, id := range []string{"@operation", "@all", "other"} {
		request("/agents/"+id+"/operations/op/resolve", `{"sent":false}`, "", 404)
	}
	if repo.proof.Person {
		t.Fatal("accepted a different owner")
	}
	request("/agents/own/operations/op/resolve", `{"sent":false}`, "", 200)
	if !repo.proof.Person || repo.proof.MobileProfileID != store.DefaultProfileID || repo.proof.InstanceID != "own" {
		t.Fatalf("proof = %+v", repo.proof)
	}
}
