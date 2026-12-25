package globaldb

import (
	"testing"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
)

// A check-in names the cases of its picked proposals, so a client can open them.
func TestCheckInCases(t *testing.T) {
	t.Parallel()
	t.Run("Should name the case of each picked proposal only", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, _ := subagentFixture(t)
		instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, parent, 10)
		if err != nil {
			t.Fatal(err)
		}
		report, err := db.InstanceReports().AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{
			SourceKey: "occ:check", Kind: "proposal",
			Payload: []byte(`{"proposals":[` +
				`{"title":"First","body":"Inspect","item_keys":["source:issues:ISSUE-1"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"ISSUE-1"}]},` +
				`{"title":"Second","body":"Inspect","item_keys":["source:issues:ISSUE-2"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"ISSUE-2"}]}]}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Cases().Maintain(t.Context(), 10); err != nil {
			t.Fatal(err)
		}
		before, err := db.Instances().checkInProposals(t.Context(), instance.ID, "check")
		if err != nil {
			t.Fatal(err)
		}
		if len(before.Cases) != 0 {
			t.Fatalf("cases before the pick = %+v, want none", before.Cases)
		}
		if _, err := db.Instances().PickProposal(t.Context(), agentinstance.PickRequest{
			InstanceID: instance.ID, ReportID: report.ID, Actor: "operator", ProposalIndex: 1, QueueCap: 10,
		}); err != nil {
			t.Fatal(err)
		}
		after, err := db.Instances().checkInProposals(t.Context(), instance.ID, "check")
		if err != nil {
			t.Fatal(err)
		}
		if len(after.Cases) != 1 || after.Cases[0].ProposalIndex != 1 || after.Cases[0].ProposalTitle != "Second" {
			t.Fatalf("cases after the pick = %+v, want the case of the second proposal", after.Cases)
		}
		snapshot, err := db.Cases().Load(t.Context(), after.Cases[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Summary.Origin.Signals[0].Key != "ISSUE-2" {
			t.Fatalf("signals = %+v, want ISSUE-2", snapshot.Summary.Origin.Signals)
		}
		found := false
		for _, attempt := range snapshot.Attempts {
			found = found || attempt.ID == after.Cases[0].AttemptID
		}
		if !found {
			t.Fatalf("attempt %q is not in the case", after.Cases[0].AttemptID)
		}
	})
}
