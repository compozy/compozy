package sessionpanel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/cmdpalette"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/session"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

func TestPanelVisualizationContract(t *testing.T) {
	t.Parallel()
	t.Run("Should negotiate the view language and filter unknown capabilities", func(t *testing.T) {
		t.Parallel()
		host := HostCapabilities(nil, []string{"resync", "locale:pt-BR", "locale:unknown"})
		if !slices.Equal(host.Capabilities, []string{"resync", "locale:pt-BR"}) {
			t.Fatalf("unexpected negotiated capabilities: %v", host.Capabilities)
		}
		request := sdk.PanelOpenRequest{Host: sdk.PanelHostCapabilities(host)}
		if got := request.Locale(); got != "pt-BR" {
			t.Fatalf("panel locale = %q, want pt-BR", got)
		}
		request.Host.Capabilities = nil
		if got := request.Locale(); got != "en" {
			t.Fatalf("default locale = %q, want en", got)
		}
	})
	t.Run("Should identify panel measurement decode failures", func(t *testing.T) {
		t.Parallel()
		_, err := MeasureReadResponse("example", json.RawMessage("{"), false)
		if _, matched := errors.AsType[*json.SyntaxError](err); !matched ||
			!strings.Contains(err.Error(), "decode panel tree") {
			t.Fatalf("measurement error = %v, want a wrapped JSON syntax error", err)
		}
	})
	cases := visualizationCases()
	t.Run("Should cover every negotiated visualization kind", func(t *testing.T) {
		t.Parallel()
		kinds := make([]string, 0, len(cases))
		for _, tc := range cases {
			kinds = append(kinds, tc.block.Type)
		}
		host := HostCapabilities(nil, nil)
		slices.Sort(kinds)
		var advertised []string
		for _, kind := range host.Blocks {
			if !slices.Contains(legacyBlockTypes, kind) {
				advertised = append(advertised, kind)
			}
		}
		if !slices.Equal(kinds, advertised) {
			t.Fatalf("advertised visualization kinds = %v, SDK fixtures = %v", advertised, kinds)
		}
	})
	for i := range cases {
		tc := &cases[i]
		t.Run("Should round-trip, validate and render "+tc.block.Type, func(t *testing.T) {
			t.Parallel()
			result := readVisualization(t, &tc.block)
			tree := result.Tree
			block := &tree.Blocks[0]
			if block.Type != tc.block.Type || block.Fallback == nil ||
				block.Fallback.Type != wantFallbackKind(tc.block.Type) {
				t.Fatalf("round-trip type/fallback = %q/%+v", block.Type, block.Fallback)
			}
			want, err := json.Marshal(tc.block.Fallback)
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(block.Fallback)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("round-trip fallback = %s, want %s", got, want)
			}
			rendered := result.Text
			for _, fact := range tc.facts {
				if !strings.Contains(rendered, fact) {
					t.Errorf("Read() text = %q, missing %q", rendered, fact)
				}
			}
			if strings.Contains(rendered, "legacy rendering") {
				t.Errorf("Read() included visualization fallback: %q", rendered)
			}

			fallback := block.Fallback
			block.Fallback = nil
			assertPanelValidationError(t, tree, ".fallback")
			block.Fallback = &protocol.PanelBlock{Type: block.Type, Fallback: fallback}
			assertPanelValidationError(t, tree, ".fallback")
			block.Fallback = &protocol.PanelBlock{Type: "future", Fallback: fallback}
			assertPanelValidationError(t, tree, ".fallback")
			block.Fallback = fallback

			baseline := *block
			tc.omitRequired(block)
			assertPanelValidationError(t, tree, tc.requiredError)
			*block = baseline

			if tc.overCap != nil {
				tc.overCap(block)
				assertPanelValidationError(t, tree, "exceeds 200 items")
			}
		})
	}
}

func readVisualization(t *testing.T, block *contracts.PanelBlock) PanelReadResponse {
	t.Helper()
	tree := panel.New(*block)
	wire, err := json.Marshal(contracts.PanelSourceResult{Tree: &tree})
	if err != nil {
		t.Fatal(err)
	}
	scope := fixtureScope()
	item := fixtureContribution("swarm", "main")
	item.Manifest.Source.Tool = "ext__swarm__read"
	service := New(func(context.Context, string) (*session.Info, error) {
		return fixtureSession(scope), nil
	}, func(string, cmdpalette.ProfileLens) ([]Contribution, error) {
		return []Contribution{item}, nil
	}, nil, &actionFixtureRegistry{result: wire}, nil, nil)
	result, err := service.Read(t.Context(), scope, "ext.swarm.main", PanelReadQuery{})
	if err != nil {
		t.Fatalf("Read() = %v", err)
	}
	return result
}

func assertPanelValidationError(t *testing.T, tree *protocol.Panel, message string) {
	t.Helper()
	if _, err := validateTree(tree, "example"); err == nil || !strings.Contains(err.Error(), message) {
		t.Fatalf("validateTree() = %v, want %q", err, message)
	}
}

func wantFallbackKind(kind string) string {
	switch kind {
	case "stage_track", "run_transit":
		return "progress"
	case "budget_meter":
		return "section"
	case "dag":
		return "graph"
	case "activity_log", "lanes", "branch_graph":
		return "timeline"
	default:
		return "list"
	}
}

type visualizationCase struct {
	block         contracts.PanelBlock
	facts         []string
	omitRequired  func(*protocol.PanelBlock)
	requiredError string
	overCap       func(*protocol.PanelBlock)
}

func visualizationCases() []visualizationCase {
	fixtures := []visualizationCase{
		{
			block: panel.StageTrack(contracts.PanelBlock{
				Stages: []contracts.PanelStage{
					{ID: "build", Label: "Build", Status: "running", Progress: new(0.0)},
					{ID: "review", Label: "Review", Status: "done"},
				},
				Loops: []contracts.PanelLoop{
					{ID: "repair", From: "review", To: "build", Count: 2, Reasons: []string{"Fix lint"}},
				},
			}, panel.Progress(contracts.PanelBlock{Label: "legacy rendering"})),
			facts:         []string{"Build · running", "Progress: 0%", "Review → Build ×2", "Fix lint"},
			omitRequired:  func(b *protocol.PanelBlock) { b.Stages = nil },
			requiredError: "stages:",
			overCap:       func(b *protocol.PanelBlock) { b.Stages = make([]protocol.PanelStage, 201) },
		},
		{
			block: panel.CriticalPath(contracts.PanelBlock{
				Lanes: []contracts.PanelNode{{ID: "one", Title: "Layer 1"}},
				Spans: []contracts.PanelSpan{
					{ID: "schema", Label: "Schema", Lane: "one", Status: "done", DurationMS: new(int64(300))},
					{ID: "deploy", Label: "Deploy", Lane: "one", Status: "queued", Deps: []string{"schema"}},
				},
			}, panel.List(contracts.PanelBlock{Title: "legacy rendering"})),
			facts: []string{
				"Schema · Layer 1 · done · 300 ms",
				"Deploy · Layer 1 · queued",
				"Depends on: schema",
			},
			omitRequired:  func(b *protocol.PanelBlock) { b.Lanes = nil },
			requiredError: "known lane",
			overCap:       func(b *protocol.PanelBlock) { b.Spans = make([]protocol.PanelSpan, 201) },
		},
		{
			block: panel.BudgetMeter(contracts.PanelBlock{
				Unit: "tokens", Complete: new(false), Limit: new(100.0), MissingSources: []string{"Reviewer"},
				Segments: []contracts.PanelSegment{{ID: "build", Label: "Building", Tone: "strong"}},
			}, panel.Section(contracts.PanelBlock{Title: "legacy rendering", Blocks: []contracts.PanelBlock{
				panel.MetricGrid(contracts.PanelBlock{}), panel.Progress(contracts.PanelBlock{}),
			}})),
			facts: []string{
				"Total: 0 tokens",
				"Limit: 100 tokens",
				"Partial usage",
				"Reviewer",
				"Building · 0",
			},
			omitRequired:  func(b *protocol.PanelBlock) { b.Complete = nil },
			requiredError: "complete",
			overCap:       func(b *protocol.PanelBlock) { b.Segments = make([]protocol.PanelSegment, 201) },
		},
		{
			block: panel.DAG(contracts.PanelBlock{
				Nodes: []contracts.PanelNode{
					{ID: "a", Title: "Writer", Status: "done", Critical: true},
					{ID: "b", Title: "Queue", Status: "running", Badge: new(1)},
				},
				Edges: []contracts.PanelEdge{{From: "a", To: "b", Critical: true}},
			}, panel.Graph(contracts.PanelBlock{Title: "legacy rendering"})),
			facts:         []string{"Writer · done", "Returns: 1", "Writer → Queue (critical)"},
			omitRequired:  func(b *protocol.PanelBlock) { b.Nodes = nil },
			requiredError: "expected known nodes",
			overCap:       func(b *protocol.PanelBlock) { b.Edges = make([]protocol.PanelEdge, 201) },
		},
		{
			block: panel.ActivityLog(contracts.PanelBlock{Entries: []contracts.PanelLogEntry{
				{
					ID:      "send",
					Actor:   "Review",
					Action:  "requested a fix for",
					Subject: "Queue",
					Quote:   "Use a durable lock",
				},
			}}, panel.Timeline(contracts.PanelBlock{Title: "legacy rendering"})),
			facts: []string{"Review requested a fix for Queue", "Use a durable lock"},
			omitRequired: func(b *protocol.PanelBlock) {
				b.Entries = []protocol.PanelLogEntry{{ID: "missing-action"}}
			},
			requiredError: ".action",
			overCap:       func(b *protocol.PanelBlock) { b.Entries = make([]protocol.PanelLogEntry, 201) },
		},
		{
			block: panel.Lanes(contracts.PanelBlock{
				Lanes: []contracts.PanelNode{{ID: "a", Title: "Writing"}, {ID: "b", Title: "Review"}},
				Range: &contracts.PanelRange{From: 10, To: 40},
				Spans: []contracts.PanelSpan{
					{ID: "work", Lane: "a", Text: "Write tests", From: 10, To: 20, Tone: "done"},
				},
				Arcs: []contracts.PanelLaneArc{
					{ID: "handoff", FromLane: "a", ToLane: "b", At: 20, Kind: "handoff"},
				},
				Milestones: []contracts.PanelMilestone{{ID: "landed", Lane: "b", At: 30, Label: "Merged"}},
			}, panel.Timeline(contracts.PanelBlock{Title: "legacy rendering"})),
			facts:         []string{"Write tests · done · 10–20 ms", "Writing → Review · handoff", "Merged · 30 ms"},
			omitRequired:  func(b *protocol.PanelBlock) { b.Range = nil },
			requiredError: "range:",
			overCap:       func(b *protocol.PanelBlock) { b.Arcs = make([]protocol.PanelLaneArc, 201) },
		},
		{
			block: panel.BranchGraph(contracts.PanelBlock{
				Branch: "feat/combined", Head: "abc",
				Commits: []contracts.PanelCommit{
					{ID: "a", SHA: "abc", SourceSHA: "old", Title: "Write reports", Author: "Writer", Status: "landed"},
				},
			}, panel.Timeline(contracts.PanelBlock{Title: "legacy rendering"})),
			facts:         []string{"feat/combined", "HEAD: abc", "Write reports · Writer · landed", "old · abc"},
			omitRequired:  func(b *protocol.PanelBlock) { b.Branch = "" },
			requiredError: "branch:",
			overCap:       func(b *protocol.PanelBlock) { b.Commits = make([]protocol.PanelCommit, 201) },
		},
		{
			block: panel.ConflictMatrix(contracts.PanelBlock{
				Columns: []contracts.PanelNode{{ID: "a", Title: "Exports"}},
				Files: []contracts.PanelFileEdits{{
					Path: "report.go", ResolvedBy: "a",
					Edits: []contracts.PanelFileEdit{{ColumnID: "a", Lines: contracts.PanelRange{From: 12, To: 15}}},
				}},
			}, panel.List(contracts.PanelBlock{Title: "legacy rendering"})),
			facts:         []string{"report.go", "Exports · lines 12–15", "Resolved by: Exports"},
			omitRequired:  func(b *protocol.PanelBlock) { b.Columns = nil },
			requiredError: "known column",
			overCap: func(b *protocol.PanelBlock) {
				b.Files = []protocol.PanelFileEdits{{Path: "report.go", Edits: make([]protocol.PanelFileEdit, 201)}}
			},
		},
		{
			block: panel.Findings(contracts.PanelBlock{
				Actors: []contracts.PanelActor{{ID: "a", Name: "Reviewer", Done: 1, Total: 3, Status: "running"}},
				Findings: []contracts.PanelFinding{
					{
						ID:          "f",
						ActorID:     "a",
						Severity:    "blocker",
						Disposition: "open",
						Title:       "Lock absent",
						Location:    "report.go:12",
					},
				},
			}, panel.List(contracts.PanelBlock{Title: "legacy rendering"})),
			facts: []string{
				"Reviewer · 1/3 · running",
				"Lock absent · Reviewer · blocker · open",
				"report.go:12",
			},
			omitRequired:  func(b *protocol.PanelBlock) { b.Actors = nil },
			requiredError: "known actor",
			overCap:       func(b *protocol.PanelBlock) { b.Findings = make([]protocol.PanelFinding, 201) },
		},
		{
			block: panel.Checks(contracts.PanelBlock{Items: []contracts.PanelItem{{
				ID: "unit", Label: "Unit", Status: "failed", StartMS: new(int64(0)), DurationMS: new(int64(42)),
				RepairNote: "Retry after repair", Excerpt: "missing lock",
			}}}, panel.List(contracts.PanelBlock{Title: "legacy rendering"})),
			facts: []string{
				"Unit · failed · 42 ms",
				"Start offset: 0 ms",
				"Retry after repair",
				"missing lock",
			},
			omitRequired:  func(b *protocol.PanelBlock) { b.Items = []protocol.PanelItem{{ID: "unit", Label: "Unit"}} },
			requiredError: "valid status",
			overCap:       func(b *protocol.PanelBlock) { b.Items = make([]protocol.PanelItem, 201) },
		},
		{
			block: panel.RunTransit(contracts.PanelBlock{
				From: &contracts.PanelStop{Code: "Combined work"}, To: &contracts.PanelStop{Code: "Main"},
				Progress: new(0.5), Status: "waiting", Badge: "Needs review",
				Link: &contracts.PanelLink{Label: "Open pull request", URL: "https://example.test/pull/12"},
			}, panel.Progress(contracts.PanelBlock{Label: "legacy rendering"})),
			facts: []string{
				"Combined work → Main",
				"Progress: 50%",
				"waiting · Needs review",
				"https://example.test/pull/12",
			},
			omitRequired:  func(b *protocol.PanelBlock) { b.Progress = nil },
			requiredError: "progress:",
		},
	}
	return fixtures
}

func TestPanelVisualizationBoundaries(t *testing.T) {
	t.Parallel()
	t.Run("Should count visualization fallbacks toward the full tree limit", func(t *testing.T) {
		t.Parallel()
		block := protocol.PanelBlock{
			Type: "run_transit", From: &protocol.PanelStop{Code: "Start"}, To: &protocol.PanelStop{Code: "End"},
			Progress: new(0.0), Status: "waiting", Fallback: &protocol.PanelBlock{Type: "progress"},
		}
		tree := &protocol.Panel{Blocks: slices.Repeat([]protocol.PanelBlock{block}, 750)}
		if _, err := validateTree(tree, "example"); err != nil {
			t.Fatal(err)
		}
		tree.Blocks = append(tree.Blocks, block)
		assertPanelValidationError(t, tree, "1500 blocks")
	})
	t.Run("Should reject a cycle in dependency visualizations", func(t *testing.T) {
		t.Parallel()
		tree := &protocol.Panel{Blocks: []protocol.PanelBlock{{
			Type: "dag", Fallback: &protocol.PanelBlock{Type: "graph"},
			Nodes: []protocol.PanelNode{{ID: "a", Title: "Build", Status: "waiting"}},
			Edges: []protocol.PanelEdge{{From: "a", To: "a"}},
		}}}
		assertPanelValidationError(t, tree, "cycle detected")
	})
	t.Run("Should validate links on legacy and visualization nodes", func(t *testing.T) {
		t.Parallel()
		link := &protocol.PanelLink{Label: "Open", URL: "/\t/other.example"}
		node := protocol.PanelNode{ID: "node", Title: "Node", Link: link}
		blocks := []protocol.PanelBlock{
			{Type: "graph", Nodes: []protocol.PanelNode{node}},
			{Type: "timeline", Lanes: []protocol.PanelNode{node}},
			{
				Type: "critical_path", Fallback: &protocol.PanelBlock{Type: "list"},
				Lanes: []protocol.PanelNode{node},
			},
			{
				Type: "conflict_matrix", Fallback: &protocol.PanelBlock{Type: "list"},
				Columns: []protocol.PanelNode{node},
			},
		}
		for i := range blocks {
			t.Run("Should reject an invalid link on "+blocks[i].Type, func(t *testing.T) {
				t.Parallel()
				assertPanelValidationError(t, &protocol.Panel{Blocks: blocks[i : i+1]}, ".link")
			})
		}
	})

	for _, test := range []struct {
		name, path string
		change     func(*protocol.PanelBlock)
	}{
		{"an out-of-range start", ".range", func(b *protocol.PanelBlock) { b.Range.From = -8_640_000_000_000_001 }},
		{"an out-of-range end", ".range", func(b *protocol.PanelBlock) { b.Range.To = 8_640_000_000_000_001 }},
		{"an out-of-range handoff", ".arcs[0].at", func(b *protocol.PanelBlock) { b.Arcs[0].At++ }},
		{"an out-of-range milestone", ".milestones[0].at", func(b *protocol.PanelBlock) { b.Milestones[0].At-- }},
		{"a repeated explicit span ID", ".spans[1].id", func(b *protocol.PanelBlock) {
			b.Spans[0].ID, b.Spans[1].ID = "turn", "turn"
		}},
	} {
		t.Run("Should reject "+test.name, func(t *testing.T) {
			t.Parallel()
			tree := laneBoundsFixture()
			test.change(&tree.Blocks[0])
			assertPanelValidationError(t, tree, test.path)
		})
	}

	t.Run("Should accept date limits and omit span IDs", func(t *testing.T) {
		t.Parallel()
		if _, err := validateTree(laneBoundsFixture(), "example"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should encode an epoch-zero lane span through the SDK and daemon", func(t *testing.T) {
		t.Parallel()
		span := contracts.PanelSpan{Lane: "work", From: 0, To: 5}
		lanes := panel.Lanes(contracts.PanelBlock{
			Lanes: []contracts.PanelNode{{ID: "work", Title: "Work"}},
			Range: &contracts.PanelRange{From: 0, To: 10},
			Spans: []contracts.PanelSpan{span},
		}, panel.Timeline(contracts.PanelBlock{Spans: []contracts.PanelSpan{span}}))
		assertEpochSpanWire(t, &lanes)
		result := readVisualization(t, &lanes)
		assertEpochSpanWire(t, &result.Tree.Blocks[0])
	})

	t.Run("Should reject unsafe visualization navigation", func(t *testing.T) {
		t.Parallel()
		for _, unsafe := range []string{
			"javascript:alert(1)", "//example.test", "/\\example.test", "https://user@example.test",
		} {
			t.Run("Should reject "+unsafe, func(t *testing.T) {
				t.Parallel()
				tree := &protocol.Panel{Blocks: []protocol.PanelBlock{{
					Type: "run_transit", From: &protocol.PanelStop{Code: "Start"}, To: &protocol.PanelStop{Code: "End"},
					Progress: new(0.0), Status: "waiting", Fallback: &protocol.PanelBlock{Type: "progress"},
					Link: &protocol.PanelLink{Label: "Open", URL: unsafe},
				}}}
				assertPanelValidationError(t, tree, ".link")
			})
		}
	})
}

func laneBoundsFixture() *protocol.Panel {
	const dateLimit = 8_640_000_000_000_000
	return &protocol.Panel{Blocks: []protocol.PanelBlock{
		{
			Type:     "lanes",
			Fallback: &protocol.PanelBlock{Type: "timeline"},
			Lanes:    []protocol.PanelNode{{ID: "build", Title: "Build"}, {ID: "review", Title: "Review"}},
			Range:    &protocol.PanelRange{From: -dateLimit, To: dateLimit},
			Spans:    []protocol.PanelSpan{{Lane: "build", From: 0, To: 1}, {Lane: "review", From: 2, To: 3}},
			Arcs: []protocol.PanelLaneArc{
				{ID: "handoff", FromLane: "build", ToLane: "review", At: dateLimit, Kind: "handoff"},
			},
			Milestones: []protocol.PanelMilestone{{ID: "milestone", Lane: "build", At: -dateLimit, Label: "Merged"}},
		},
	}}
}

func assertEpochSpanWire(t *testing.T, block any) {
	t.Helper()
	data, err := json.Marshal(block)
	if err != nil {
		t.Fatal(err)
	}
	type spanWire struct {
		From *int64
	}
	var wire struct {
		Spans    []spanWire
		Fallback struct{ Spans []spanWire }
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Spans) != 1 || wire.Spans[0].From == nil || *wire.Spans[0].From != 0 ||
		len(wire.Fallback.Spans) != 1 || wire.Fallback.Spans[0].From != nil {
		t.Fatalf("expected only the lanes span to encode epoch zero, got %s", data)
	}
}
