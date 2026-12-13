package speccycle

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/cmdpalette"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type panelSourceFixture struct {
	toolspkg.Registry
	wire json.RawMessage
}

func (r panelSourceFixture) Call(
	_ context.Context, _ toolspkg.Scope, _ toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	return toolspkg.ToolResult{Structured: r.wire}, nil
}

func assertDaemonPanelRead(t *testing.T, tree *contracts.Panel, more bool) {
	t.Helper()
	wire, err := json.Marshal(contracts.PanelSourceResult{Tree: tree, More: more})
	if err != nil {
		t.Fatal(err)
	}
	const conductor = "sess-owner"
	scope := sessionpanel.Scope{
		Profile:   cmdpalette.ScopedProfileLens(cmdpalette.ProfileLensID(store.DefaultProfileID), "default"),
		Workspace: "workspace", Session: conductor,
	}
	service := sessionpanel.New(
		func(context.Context, string) (*session.Info, error) {
			return &session.Info{
				ID: conductor, WorkspaceID: scope.Workspace, ProfileID: string(scope.Profile.ID),
				Annotation: &store.SessionAnnotation{Namespace: Name, Kind: conductorRole, Key: conductor},
			}, nil
		},
		func(string, cmdpalette.ProfileLens) ([]sessionpanel.Contribution, error) {
			return []sessionpanel.Contribution{{
				Extension: Name, Healthy: true,
				Manifest: protocol.SessionPanelManifest{
					ID: Name, Source: protocol.PanelSource{Tool: panelReadTool},
					Activation: &protocol.PanelActivation{
						Annotation: protocol.PanelAnnotationMatch{Namespace: Name, Kinds: []string{conductorRole}},
					},
				},
			}}, nil
		},
		nil, panelSourceFixture{wire: wire}, nil, nil,
	)
	response, err := service.Read(t.Context(), scope, "ext."+Name+"."+Name, sessionpanel.PanelReadQuery{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if response.More != more || len(encoded) > cmdpalette.MaxViewWireBytes {
		t.Fatalf("panel response bytes = %d, more = %t", len(encoded), response.More)
	}
}

func TestSpecCyclePanelSize(t *testing.T) {
	t.Parallel()
	t.Run("Should retain bounded live and headless trees at the configured caps", func(t *testing.T) {
		t.Parallel()
		source := samplePanelSnapshot()
		text := strings.Repeat("<", 280)
		for i := 1; i <= maxParts; i++ {
			part := fmt.Sprintf("S%d", i)
			source.Plan = append(source.Plan, partPlan{ID: part, Title: text, Layer: "Backend", Refs: text})
		}
		source.Plan = source.Plan[2:]
		page := &activityPage{}
		for i := range maxPanelWindow {
			id, reviewer := fmt.Sprintf("item-%d", i), fmt.Sprintf("sess-review-%d", i%2)
			source.Findings = append(source.Findings, locatedFinding{value: contracts.PanelFinding{
				ID: id, ActorID: reviewer, Title: text, Summary: text, Evidence: text, Ref: text,
				Severity: findingBlocker, Disposition: findingOpen,
			}})
			page.entries = append(page.entries, contracts.PanelLogEntry{
				ID: id, Actor: text, Action: text, Detail: text, At: new(int64(i + 1)),
			})
		}
		source.Run.Reviewers = []reviewerRun{{Session: "sess-review-0"}, {Session: "sess-review-1"}}

		live, _ := buildPanel(&source, "", 0)
		assertDaemonPanelRead(t, &live, false)

		model := derivePanel(&source)
		headless, more := model.tree("", maxPanelWindow, page)
		assertDaemonPanelRead(t, &headless, more)
		blocks := headless.Tabs[2].Blocks
		var entries []contracts.PanelLogEntry
		for i := range blocks {
			if blocks[i].Type == activityBlockType {
				entries = blocks[i].Entries
				break
			}
		}
		if !more || len(entries) == 0 || len(entries) == maxPanelWindow || entries[len(entries)-1].ID != "item-119" {
			t.Fatalf("headless activity = %d entries, more = %t", len(entries), more)
		}
	})
}
