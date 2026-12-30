//go:build integration

package daemon

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/tools"
)

// IT-002. The native boundary and the coordinator must agree on who started the child.
func TestHeldApprovalAuthorityIntegration(t *testing.T) {
	t.Parallel()
	d, manager, workspace := newSubagentDaemonWithSetup(t, nil, "", func(d *Daemon) {
		configureInstancePermissionFixture(t, d, "approve-all", "", func(*acpmock.AgentFixture) {})
	})
	ctx := t.Context()
	create := func() *session.Session {
		t.Helper()
		s, err := manager.Create(ctx, &session.CreateOpts{AgentName: "subagent-test", Workspace: workspace})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	main := create()
	db := d.registry.(*globaldb.GlobalDB)
	instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{
		ProfileID: main.ProfileID, AgentName: main.AgentName, WorkspaceID: workspace,
		PermissionCeiling: string(mustWorkLogCeiling(t, main.Info().Workspace)), CreatedByKind: "human",
	}, main.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	other := create()
	child, err := manager.Spawn(ctx, &session.SpawnOpts{
		ParentSessionID:    main.ID,
		AgentName:          main.AgentName,
		Workspace:          workspace,
		Name:               "Approval child",
		Permissions:        "approve-reads",
		TTL:                time.Minute,
		InheritPermissions: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Store the pending rows. The live daemon owns all decisions and wakes.
	begin := func(owner, invocation string, provider bool) string {
		t.Helper()
		request := tools.ApprovalRequest{
			ProfileID:    main.ProfileID,
			WorkspaceID:  workspace,
			SessionID:    owner,
			InstanceID:   instance.ID,
			InvocationID: invocation,
			Origin:       tools.ApprovalOriginHostedTool,
			ExecutorKey:  tools.ToolIDSessionStop.String(),
			Target:       tools.ApprovalTarget{Kind: tools.ApprovalTargetTool, ToolID: tools.ToolIDSessionStop},
			Args:         []byte(fmt.Sprintf(`{"session_id":%q}`, other.ID)),
			ExpiresAt:    time.Now().Add(time.Hour),
		}
		if provider {
			request.Origin = tools.ApprovalOriginProviderRequest
			request.ExecutorKey = "acp__edit"
			request.Target = tools.ApprovalTarget{
				Kind:   tools.ApprovalTargetProviderAction,
				ToolID: "acp__edit",
				Payload: []byte(
					`{"kind":"edit","title":"Edit notes","reason":"Review Bearer private-note",
					"subject":"acp__edit","call_id":"private-call"}`,
				),
			}
			request.Args = []byte(`{"path":"private-target.txt"}`)
		}
		ticket, err := db.CreateApproval(ctx, "apr_"+invocation, request, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		return ticket.ApprovalID
	}
	call := func(actor string, id tools.ToolID, input string) (tools.ToolResult, error) {
		return d.toolRegistry.Call(ctx, tools.Scope{SessionID: actor, WorkspaceID: workspace, ProfileID: main.ProfileID,
			AgentName: main.AgentName}, tools.CallRequest{ToolID: id, ApprovalGranted: true, Input: []byte(input)})
	}
	held := begin(child.ID, "child-edit", true)
	// A lower author must keep the child until the permission returns to it.
	runtime := automationActRuntime{Manager: manager, instances: db.Instances()}
	run := automation.Run{SessionID: child.ID, Status: automation.RunCompleted,
		Metadata: map[string]any{"act_main_session": main.ID}}
	if err := runtime.EndAct(ctx, run); err != nil {
		t.Fatal(err)
	}
	if pending, err := db.Instances().PendingActChildWork(ctx, child.ID); err != nil || !pending {
		t.Fatalf("pending child approval=%v, error=%v", pending, err)
	}
	own := begin(main.ID, "own-stop", false)
	check := func(id string, want tools.ApprovalOutcome) {
		t.Helper()
		row, err := db.GetApproval(tools.WithApprovalProfile(ctx, main.ProfileID), id)
		if err != nil || row.ApprovalStatus != want ||
			want != tools.ApprovalPending && row.DecidedBy != "session:"+main.ID {
			t.Fatalf("approval %q outcome %q actor %q error %v", id, row.ApprovalStatus, row.DecidedBy, err)
		}
	}
	for _, actor := range []string{main.ID, other.ID} {
		out, err := call(actor, tools.ToolIDApprovalList, "{}")
		if err != nil || bytes.Contains(out.Structured, []byte(held)) != (actor == main.ID) ||
			bytes.Contains(
				out.Structured,
				[]byte(own),
			) != (actor == main.ID) || bytes.Contains(out.Structured, []byte("private-target")) {
			t.Fatalf("list for %s = %s, %v", actor, out.Structured, err)
		}
		if actor == main.ID {
			assertHeldApprovalSummary(t, out.Structured, held)
		}
	}
	decide := func(actor, id, decision string) error {
		_, err := call(actor, tools.ToolIDSessionApprove, fmt.Sprintf(`{"approval_id":%q,"decision":%q}`, id, decision))
		return err
	}
	for _, decision := range []string{"allow-once", "reject-once"} {
		if decide(other.ID, held, decision) == nil || decide(main.ID, own, decision) == nil {
			t.Fatal("unauthorized decision")
		}
	}
	if decide(main.ID, held, "allow-always") == nil {
		t.Fatal("unexpected persistent permission")
	}
	cancel := fmt.Sprintf(`{"approval_id":%q}`, own)
	if _, err := call(other.ID, tools.ToolIDApprovalCancel, cancel); err == nil {
		t.Fatal("unrelated cancellation")
	}
	check(own, tools.ApprovalPending)
	check(held, tools.ApprovalPending)
	if _, err := call(main.ID, tools.ToolIDApprovalCancel, cancel); err != nil {
		t.Fatal(err)
	}
	check(own, tools.ApprovalCanceled)
	if err := decide(main.ID, held, "allow-once"); err != nil {
		t.Fatal(err)
	}
	check(held, tools.ApprovalApproved)
	if err := runtime.EndAct(ctx, run); err != nil {
		t.Fatal(err)
	}
	if info, err := manager.Status(ctx, child.ID); err != nil || info.State != session.StateActive ||
		info.EffectivePermissions != "approve-reads" {
		t.Fatalf("approval lost the restricted child: %+v, error=%v", info, err)
	}
	reject := begin(child.ID, "child-stop", false)
	if err := decide(main.ID, reject, "reject-once"); err != nil {
		t.Fatal(err)
	}
	check(reject, tools.ApprovalDenied)
}

func assertHeldApprovalSummary(t *testing.T, raw []byte, id string) {
	t.Helper()
	var response struct {
		Approvals []heldApprovalSummary `json:"approvals"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("private-note")) || bytes.Contains(raw, []byte("private-call")) {
		t.Fatal("approval list exposed private target data")
	}
	for _, item := range response.Approvals {
		if item.ApprovalID != id {
			continue
		}
		if item.Subject != "acp__edit" || item.Title != "Edit notes" || item.Reason != "Review Bearer [REDACTED]" ||
			item.RequestedAt.IsZero() || !item.RequestedAt.Before(item.ExpiresAt) {
			t.Fatal("approval list lost the redacted action description or request time")
		}
		return
	}
	t.Fatal("missing held approval")
}
