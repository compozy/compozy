package store

import (
	jsonv2 "encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSessionLineageNormalizeAndValidate(t *testing.T) {
	t.Parallel()

	t.Run("Should permit depth only on a remote subagent root", func(t *testing.T) {
		t.Parallel()
		good := SessionLineage{
			RootSessionID: "child",
			SpawnDepth:    3,
			SpawnRole:     SubagentSpawnRole,
			Kind:          LineageKindSpawn,
		}
		if err := ValidateSessionLineage("child", &good); err != nil {
			t.Fatal(err)
		}
		for _, change := range []func(*SessionLineage){
			func(l *SessionLineage) { l.RootSessionID = "other" },
			func(l *SessionLineage) { l.SpawnRole = "worker" },
			func(l *SessionLineage) { l.Kind = LineageKindRoot },
			func(l *SessionLineage) { l.AutoStopOnParent = true },
		} {
			bad := good
			change(&bad)
			if err := ValidateSessionLineage("child", &bad); err == nil {
				t.Fatalf("accepted %+v", bad)
			}
		}
	})
	t.Run("Should normalize root and child lineage metadata", func(t *testing.T) {
		t.Parallel()

		root := NormalizeSessionLineage("sess-root", nil)
		if root == nil || root.RootSessionID != "sess-root" || root.ParentSessionID != "" || root.SpawnDepth != 0 {
			t.Fatalf("NormalizeSessionLineage(root) = %#v", root)
		}
		if err := ValidateSessionLineage("sess-root", root); err != nil {
			t.Fatalf("ValidateSessionLineage(root) error = %v", err)
		}

		ttl := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
		child := NormalizeSessionLineage("sess-child", &SessionLineage{
			ParentSessionID: " sess-root ",
			RootSessionID:   " sess-root ",
			SpawnDepth:      1,
			SpawnRole:       " worker ",
			Kind:            " spawn ",
			TTLExpiresAt:    &ttl,
			PermissionPolicy: FreezePermissionPolicy(SessionPermissionPolicy{
				Tools: []string{" compozy__skill_view ", "compozy__task_update", "compozy__task_update"},
			}),
		})
		if child.ParentSessionID != "sess-root" ||
			child.RootSessionID != "sess-root" ||
			child.SpawnRole != "worker" ||
			child.Kind != LineageKindSpawn ||
			len(child.PermissionPolicy.Thaw().Tools) != 2 ||
			child.PermissionPolicy.Thaw().Tools[0] != "compozy__skill_view" ||
			child.PermissionPolicy.Thaw().Tools[1] != "compozy__task_update" {
			t.Fatalf("NormalizeSessionLineage(child) = %#v", child)
		}
		if err := ValidateSessionLineage("sess-child", child); err != nil {
			t.Fatalf("ValidateSessionLineage(child) error = %v", err)
		}
	})
}

func TestHierarchyParentSessionID(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		lineage *SessionLineage
		want    string
	}{
		{name: "no lineage", lineage: nil, want: ""},
		{name: "a root session", lineage: &SessionLineage{RootSessionID: "sess-a"}, want: ""},
		{name: "a spawned child", lineage: &SessionLineage{ParentSessionID: " sess-a ", Kind: LineageKindSpawn}, want: "sess-a"},
		{name: "a provenance child", lineage: &SessionLineage{ParentSessionID: "sess-a", Kind: LineageKindProvenance}, want: "sess-a"},
		{name: "a recovery child", lineage: &SessionLineage{ParentSessionID: "sess-a", Kind: LineageKindRecovery}, want: "sess-a"},
		{name: "a continued session", lineage: &SessionLineage{ParentSessionID: "sess-a", Kind: LineageKindContinue}, want: ""},
		{name: "a forked session", lineage: &SessionLineage{ParentSessionID: "sess-a", Kind: " fork "}, want: ""},
	} {
		t.Run("Should resolve the hierarchy parent of "+tc.name, func(t *testing.T) {
			t.Parallel()
			if got := HierarchyParentSessionID(tc.lineage); got != tc.want {
				t.Fatalf("HierarchyParentSessionID() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSessionLineageValidationRejectsInvalidPolicyAndBudget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		id      string
		lineage *SessionLineage
		want    string
	}{
		{
			name: "Should reject negative budget",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID: "sess-root",
				SpawnBudget:   SessionSpawnBudget{MaxChildren: -1},
			},
			want: "max_children",
		},
		{
			name: "Should reject empty permission atom",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID: "sess-root",
				PermissionPolicy: FreezePermissionPolicy(SessionPermissionPolicy{
					Tools: []string{"compozy__skill_view", " "},
				}),
			},
			want: "empty atom",
		},
		{
			name: "Should reject invalid tool atom",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID: "sess-root",
				PermissionPolicy: FreezePermissionPolicy(SessionPermissionPolicy{
					Tools: []string{"read"},
				}),
			},
			want: "canonical ToolID",
		},
		{
			name: "Should reject child missing root",
			id:   "sess-child",
			lineage: &SessionLineage{
				ParentSessionID: "sess-parent",
				SpawnDepth:      1,
			},
			want: "root session id is required",
		},
		{
			name: "Should reject root depth",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID: "sess-root",
				SpawnDepth:    1,
			},
			want: "root session lineage depth",
		},
		{
			name: "Should reject root mismatch",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID: "sess-other",
			},
			want: "root session lineage root",
		},
		{
			name: "Should reject root autostop",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID:    "sess-root",
				AutoStopOnParent: true,
			},
			want: "cannot auto-stop",
		},
		{
			name: "Should reject child zero depth",
			id:   "sess-child",
			lineage: &SessionLineage{
				ParentSessionID: "sess-parent",
				RootSessionID:   "sess-root",
			},
			want: "depth must be greater",
		},
		{
			name: "Should reject child parent self",
			id:   "sess-child",
			lineage: &SessionLineage{
				ParentSessionID: "sess-child",
				RootSessionID:   "sess-root",
				SpawnDepth:      1,
			},
			want: "parent cannot be the session itself",
		},
		{
			name: "Should reject child root self",
			id:   "sess-child",
			lineage: &SessionLineage{
				ParentSessionID: "sess-parent",
				RootSessionID:   "sess-child",
				SpawnDepth:      1,
			},
			want: "root cannot be the session itself",
		},
		{
			name: "Should reject a parented lineage without a kind",
			id:   "sess-child",
			lineage: &SessionLineage{
				ParentSessionID: "sess-parent",
				RootSessionID:   "sess-root",
				SpawnDepth:      1,
			},
			want: "requires a kind",
		},
		{
			name: "Should reject an unsupported lineage kind",
			id:   "sess-child",
			lineage: &SessionLineage{
				ParentSessionID: "sess-parent",
				RootSessionID:   "sess-root",
				SpawnDepth:      1,
				Kind:            "clone",
			},
			want: "unsupported session lineage kind",
		},
		{
			name: "Should reject a continue lineage without an origin agent",
			id:   "sess-child",
			lineage: &SessionLineage{
				ParentSessionID: "sess-parent",
				RootSessionID:   "sess-root",
				SpawnDepth:      1,
				Kind:            LineageKindContinue,
			},
			want: "requires an origin agent name",
		},
		{
			name: "Should reject a fork lineage without a parent",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID:   "sess-root",
				Kind:            LineageKindFork,
				OriginAgentName: "codex",
			},
			want: "requires a parent session id",
		},
		{
			name: "Should reject a recovery lineage without a parent",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID: "sess-root",
				Kind:          LineageKindRecovery,
			},
			want: "requires a parent session id",
		},
		{
			name: "Should reject an origin message outside a fork",
			id:   "sess-child",
			lineage: &SessionLineage{
				ParentSessionID: "sess-parent",
				RootSessionID:   "sess-root",
				SpawnDepth:      1,
				Kind:            LineageKindContinue,
				OriginAgentName: "codex",
				OriginMessageID: "msg-1",
			},
			want: "only fork session lineage may carry an origin message id",
		},
		{
			name: "Should reject an origin agent outside continue or fork",
			id:   "sess-child",
			lineage: &SessionLineage{
				ParentSessionID: "sess-parent",
				RootSessionID:   "sess-root",
				SpawnDepth:      1,
				Kind:            LineageKindProvenance,
				OriginAgentName: "codex",
			},
			want: "only continue or fork session lineage may carry an origin agent name",
		},
		{
			name: "Should reject negative max depth",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID: "sess-root",
				SpawnBudget:   SessionSpawnBudget{MaxDepth: -1},
			},
			want: "max_depth",
		},
		{
			name: "Should reject negative ttl seconds",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID: "sess-root",
				SpawnBudget:   SessionSpawnBudget{TTLSeconds: -1},
			},
			want: "ttl_seconds",
		},
		{
			name: "Should reject negative active workspace cap",
			id:   "sess-root",
			lineage: &SessionLineage{
				RootSessionID: "sess-root",
				SpawnBudget:   SessionSpawnBudget{MaxActivePerWorkspace: -1},
			},
			want: "max_active_per_workspace",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := ValidateSessionLineage(tt.id, tt.lineage)
			if err == nil {
				t.Fatalf("ValidateSessionLineage(%s) error = nil, want failure", tt.name)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ValidateSessionLineage(%s) error = %v, want substring %q", tt.name, err, tt.want)
			}
		})
	}
}

func TestCloneSessionLineageReturnsDeepCopy(t *testing.T) {
	t.Parallel()

	t.Run("Should return a deep normalized copy", func(t *testing.T) {
		t.Parallel()

		ttl := time.Date(2026, 4, 26, 12, 0, 0, 0, time.FixedZone("UTC-3", -3*60*60))
		original := &SessionLineage{
			ParentSessionID: "sess-parent",
			RootSessionID:   "sess-root",
			SpawnDepth:      2,
			SpawnRole:       "worker",
			TTLExpiresAt:    &ttl,
			PermissionPolicy: FreezePermissionPolicy(SessionPermissionPolicy{
				Tools: []string{"compozy__task_update", "compozy__skill_view"},
			}),
		}

		cloned := CloneSessionLineage(original)
		if cloned == nil {
			t.Fatal("CloneSessionLineage() = nil, want copy")
		}
		if cloned == original {
			t.Fatal("CloneSessionLineage() returned original pointer")
		}
		if cloned.TTLExpiresAt == original.TTLExpiresAt {
			t.Fatal("CloneSessionLineage() reused TTL pointer")
		}
		if !cloned.TTLExpiresAt.Equal(ttl.UTC()) {
			t.Fatalf("cloned TTL = %s, want %s", cloned.TTLExpiresAt, ttl.UTC())
		}
		if cloned.PermissionPolicy.Thaw().Tools[0] != "compozy__skill_view" ||
			cloned.PermissionPolicy.Thaw().Tools[1] != "compozy__task_update" {
			t.Fatalf("cloned tools = %#v, want sorted policy atoms", cloned.PermissionPolicy.Thaw().Tools)
		}

		if cloned.PermissionPolicy != original.PermissionPolicy {
			t.Fatal("the clone copied the immutable policy")
		}
		mutable := original.PermissionPolicy.Thaw()
		mutable.Tools[0] = "mutated"
		original.PermissionPolicy = FreezePermissionPolicy(mutable)
		if cloned.PermissionPolicy.Thaw().Tools[0] != "compozy__skill_view" {
			t.Fatalf("cloned tools changed after original mutation: %#v", cloned.PermissionPolicy.Thaw().Tools)
		}
	})
}

func TestSessionLineageBudgetAndPolicyJSONRoundTrip(t *testing.T) {
	t.Parallel()

	t.Run("Should round trip normalized budget and policy metadata", func(t *testing.T) {
		t.Parallel()

		budget := SessionSpawnBudget{
			MaxChildren:           2,
			MaxDepth:              3,
			TTLSeconds:            3600,
			MaxActivePerWorkspace: 4,
		}
		rawBudget, err := EncodeSessionSpawnBudget(budget)
		if err != nil {
			t.Fatalf("EncodeSessionSpawnBudget() error = %v", err)
		}
		decodedBudget, err := DecodeSessionSpawnBudget(rawBudget)
		if err != nil {
			t.Fatalf("DecodeSessionSpawnBudget() error = %v", err)
		}
		if decodedBudget != budget {
			t.Fatalf("decoded budget = %#v, want %#v", decodedBudget, budget)
		}
		emptyBudget, err := DecodeSessionSpawnBudget("  ")
		if err != nil {
			t.Fatalf("DecodeSessionSpawnBudget(empty) error = %v", err)
		}
		if emptyBudget != (SessionSpawnBudget{}) {
			t.Fatalf("DecodeSessionSpawnBudget(empty) = %#v, want zero budget", emptyBudget)
		}

		policy := SessionPermissionPolicy{
			Tools:                  []string{"compozy__task_update", " compozy__skill_view ", "compozy__skill_view"},
			Skills:                 []string{"go"},
			MCPServers:             []string{"memory"},
			WorkspacePaths:         []string{"/repo"},
			MaterializedTools:      true,
			MaterializedMCPServers: true,
		}
		rawPolicy, err := EncodeSessionPermissionPolicy(policy)
		if err != nil {
			t.Fatalf("EncodeSessionPermissionPolicy() error = %v", err)
		}
		decodedPolicy, err := DecodeSessionPermissionPolicy(rawPolicy)
		if err != nil {
			t.Fatalf("DecodeSessionPermissionPolicy() error = %v", err)
		}
		wantPolicy := SessionPermissionPolicy{
			Tools:                  []string{"compozy__skill_view", "compozy__task_update"},
			Skills:                 []string{"go"},
			MCPServers:             []string{"memory"},
			WorkspacePaths:         []string{"/repo"},
			MaterializedTools:      true,
			MaterializedMCPServers: true,
		}
		if !reflect.DeepEqual(decodedPolicy, wantPolicy) {
			t.Fatalf("decoded policy = %#v, want %#v", decodedPolicy, wantPolicy)
		}
		emptyPolicy, err := DecodeSessionPermissionPolicy("")
		if err != nil {
			t.Fatalf("DecodeSessionPermissionPolicy(empty) error = %v", err)
		}
		if !reflect.DeepEqual(emptyPolicy, NormalizeSessionPermissionPolicy(SessionPermissionPolicy{})) {
			t.Fatalf("DecodeSessionPermissionPolicy(empty) = %#v, want normalized empty policy", emptyPolicy)
		}
	})
}

func TestSessionLineageJSONRejectsMalformedValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		run  func() error
		want string
	}{
		{
			name: "Should reject encoding negative budget",
			run: func() error {
				_, err := EncodeSessionSpawnBudget(SessionSpawnBudget{MaxChildren: -1})
				return err
			},
			want: "max_children",
		},
		{
			name: "Should reject decoding malformed budget",
			run: func() error {
				_, err := DecodeSessionSpawnBudget("{")
				return err
			},
			want: "parse session spawn budget",
		},
		{
			name: "Should reject decoding negative budget",
			run: func() error {
				_, err := DecodeSessionSpawnBudget(`{"ttl_seconds":-1}`)
				return err
			},
			want: "ttl_seconds",
		},
		{
			name: "Should reject encoding empty policy atom",
			run: func() error {
				_, err := EncodeSessionPermissionPolicy(SessionPermissionPolicy{Skills: []string{"go", " "}})
				return err
			},
			want: "empty atom",
		},
		{
			name: "Should reject decoding malformed policy",
			run: func() error {
				_, err := DecodeSessionPermissionPolicy("{")
				return err
			},
			want: "parse session permission policy",
		},
		{
			name: "Should reject decoding empty policy atom",
			run: func() error {
				_, err := DecodeSessionPermissionPolicy(`{"skills":["go"," "]}`)
				return err
			},
			want: "empty atom",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.run()
			if err == nil {
				t.Fatalf("%s error = nil, want failure", tt.name)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("%s error = %v, want substring %q", tt.name, err, tt.want)
			}
		})
	}
}

func TestValidateChildSessionToolSubset(t *testing.T) {
	t.Parallel()

	t.Run("Should accept child concrete tools within parent policy", func(t *testing.T) {
		t.Parallel()

		parent := SessionPermissionPolicy{
			Tools: []string{"compozy__skill_view", "compozy__task_read", "compozy__task_update"},
		}
		child := SessionPermissionPolicy{
			Tools: []string{" compozy__task_read ", "compozy__skill_view"},
		}
		if err := ValidateChildSessionToolSubset(parent, child); err != nil {
			t.Fatalf("ValidateChildSessionToolSubset() error = %v", err)
		}
	})

	t.Run("Should reject child concrete tools outside parent policy", func(t *testing.T) {
		t.Parallel()

		parent := SessionPermissionPolicy{
			Tools: []string{"compozy__skill_view"},
		}
		child := SessionPermissionPolicy{
			Tools: []string{"compozy__skill_view", "compozy__task_update"},
		}
		err := ValidateChildSessionToolSubset(parent, child)
		if err == nil {
			t.Fatal("ValidateChildSessionToolSubset() error = nil, want failure")
		}
		if !strings.Contains(err.Error(), "exceeds parent") {
			t.Fatalf("ValidateChildSessionToolSubset() error = %v, want exceeds parent", err)
		}
	})

	t.Run("Should reject invalid concrete tool atoms before subset comparison", func(t *testing.T) {
		t.Parallel()

		parent := SessionPermissionPolicy{
			Tools: []string{"compozy__skill_view"},
		}
		child := SessionPermissionPolicy{
			Tools: []string{"read"},
		}
		err := ValidateChildSessionToolSubset(parent, child)
		if err == nil {
			t.Fatal("ValidateChildSessionToolSubset() error = nil, want failure")
		}
		if !strings.Contains(err.Error(), "canonical ToolID") {
			t.Fatalf("ValidateChildSessionToolSubset() error = %v, want canonical ToolID", err)
		}
	})
}

// Invariant: legacy intent depends only on persisted lineage/MCP atoms; owner: store boundary.
func TestSessionPermissionIntent(t *testing.T) {
	t.Parallel()
	t.Run("Should decode root and derived policies independently of native atoms [UT-010]", func(t *testing.T) {
		t.Parallel()
		// Invariant: unmarked v0.7.0 non-delegated budgets never become access limits.
		for _, kind := range []LineageKind{
			LineageKindRoot, LineageKindFork, LineageKindContinue, LineageKindProvenance, LineageKindRecovery,
		} {
			for _, stored := range []SessionPermissionPolicy{
				{},
				{Tools: []string{"compozy__session_list"}, MCPServers: []string{"linear"}},
				{Tools: []string{"compozy__session_list"}, MaterializedTools: true},
			} {
				policy := DecodeIntent(stored, kind, "user")
				if policy.ConfinedToPaths() || policy.MCPServersMode != PermissionInherit ||
					policy.ToolsMode != PermissionInherit ||
					!slices.Equal(BoundMCPServers(policy, []string{"linear", "sentry"}), []string{"linear", "sentry"}) {
					t.Fatalf("%s: %+v", kind, policy)
				}
			}
		}
	})
	t.Run("Should preserve explicit non-delegated lists", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []LineageKind{LineageKindRoot, LineageKindProvenance} {
			stored := SessionPermissionPolicy{
				ToolsMode: PermissionList, MCPServersMode: PermissionList, WorkspacePathsMode: PermissionList,
			}
			got := DecodeIntent(stored, kind, "user")
			if !reflect.DeepEqual(got, NormalizeSessionPermissionPolicy(stored)) {
				t.Fatalf("explicit list changed: %+v", got)
			}
		}
	})
	t.Run("Should retain an empty legacy spawn as a list [UT-011]", func(t *testing.T) {
		t.Parallel()
		policy := DecodeIntent(SessionPermissionPolicy{}, LineageKindSpawn, "spawned")
		if !policy.ConfinedToPaths() || policy.MCPServersMode != PermissionList || policy.ToolsMode != PermissionList ||
			len(BoundMCPServers(policy, []string{"linear"})) != 0 {
			t.Fatalf("legacy spawn widened: %+v", policy)
		}
	})
	t.Run("Should decode instance ceilings by depth and retain explicit markers [UT-102]", func(t *testing.T) {
		t.Parallel()
		for _, depth := range []int{0, 1, 2} {
			policy := DecodeInstanceCeilingIntent(SessionPermissionPolicy{MCPServers: []string{"linear"}}, depth)
			want := PermissionList
			if depth == 0 {
				want = PermissionInherit
			}
			if policy.MCPServersMode != want || policy.ToolsMode != want ||
				!slices.Equal(policy.MCPServers, []string{"linear"}) {
				t.Fatalf("depth %d: %+v", depth, policy)
			}
			if got := DecodeInstanceCeilingIntent(policy, 1-depth); !reflect.DeepEqual(got, policy) {
				t.Fatalf("explicit markers changed: %+v", got)
			}
		}
	})
	t.Run("Should round trip an explicitly empty ancestor ceiling [UT-111]", func(t *testing.T) {
		t.Parallel()
		ceiling := IntersectMCPCeiling(new([]string{"linear"}), []string{"sentry"})
		policy := SessionPermissionPolicy{
			MCPServersMode:     PermissionInherit,
			ToolsMode:          PermissionInherit,
			AncestorMCPCeiling: ceiling,
		}
		raw, err := EncodeSessionPermissionPolicy(policy)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodeSessionPermissionPolicy(raw)
		if err != nil {
			t.Fatal(err)
		}
		if decoded.AncestorMCPCeiling == nil || len(*decoded.AncestorMCPCeiling) != 0 ||
			len(BoundMCPServers(decoded, []string{"linear", "sentry"})) != 0 {
			t.Fatalf("explicit empty ceiling lost: %s / %+v", raw, decoded)
		}
		v2, err := jsonv2.Marshal(policy)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(v2), `"ancestor_mcp_ceiling":[]`) {
			t.Fatalf("v2 omitted empty ceiling: %s", v2)
		}

		absent := decoded
		absent.AncestorMCPCeiling = nil
		if len(BoundMCPServers(absent, []string{"linear", "sentry"})) != 2 {
			t.Fatal("absent ceiling must inherit")
		}
	})
}

func TestFrozenPolicyJSON(t *testing.T) {
	t.Parallel()
	t.Run("Should share empty policies across catalog reads and metadata binding by intent", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			kind        LineageKind
			sessionType string
			mode        PermissionIntent
			paths       PermissionIntent
		}{
			{LineageKindRoot, defaultSessionType, PermissionInherit, PermissionInherit},
			{LineageKindRoot, "coordinator", PermissionList, PermissionInherit},
			{LineageKindSpawn, sessionTypeSpawned, PermissionList, PermissionList},
		} {
			policy := SessionPermissionPolicy{
				ToolsMode: tc.mode, MCPServersMode: tc.mode, WorkspacePathsMode: tc.paths,
			}
			want := FreezePermissionPolicy(policy)
			raw, err := EncodeSessionPermissionPolicy(policy)
			if err != nil {
				t.Fatal(err)
			}
			for _, encoded := range []string{"{}", raw} {
				lineage, err := DecodeCatalogSessionLineage(
					"id",
					tc.sessionType,
					SessionLineage{Kind: tc.kind},
					encoded,
				)
				if err != nil || lineage.PermissionPolicy != want ||
					!reflect.DeepEqual(lineage.PermissionPolicy.Thaw(), NormalizeSessionPermissionPolicy(policy)) {
					t.Fatalf("catalog policy for %q, %q = %+v, %v", tc.sessionType, encoded, lineage, err)
				}
				owner := SessionOwner{
					WorkspaceID: "ws", DatabaseOwner: SessionDBOwner{SessionID: "id", WorkspaceID: "ws"},
					PermissionPolicy: lineage.PermissionPolicy,
				}
				meta := SessionMeta{ID: "id", WorkspaceID: "ws"}
				if err := owner.BindMetadata(&meta); err != nil || meta.Lineage.PermissionPolicy != want {
					t.Fatalf("bound policy for %q, %q = %+v, %v", tc.sessionType, encoded, meta.Lineage, err)
				}
			}
		}
	})
	t.Run("Should retain explicit restrictions and reject invalid catalog policies", func(t *testing.T) {
		t.Parallel()
		for _, encoded := range []string{
			`{"tools_mode":"list","mcp_servers_mode":"list"}`,
			`{"tools_mode":"list"}`,
			`{"ancestor_mcp_ceiling":[]}`,
			`{"materialized_tools":true}`,
			`{"materialized_mcp_servers":true}`,
			`{"tools":["compozy__session_list"]}`,
			`{"skills":["review"]}`,
			`{"mcp_servers":["docs"]}`,
			`{"workspace_paths":["/project"]}`,
		} {
			source, err := DecodeSessionPermissionPolicy(encoded)
			if err != nil {
				t.Fatal(err)
			}
			want := DecodeIntent(source, LineageKindRoot, defaultSessionType)
			lineage, err := DecodeCatalogSessionLineage("id", defaultSessionType, SessionLineage{}, encoded)
			if err != nil || !reflect.DeepEqual(lineage.PermissionPolicy.Thaw(), want) {
				t.Fatalf("catalog policy for %s = %+v, %v", encoded, lineage, err)
			}
		}
		for _, encoded := range []string{`{"tools_mode":"invalid"}`, `{}!`} {
			if _, err := DecodeCatalogSessionLineage("id", defaultSessionType, SessionLineage{}, encoded); err == nil {
				t.Fatalf("accepted invalid policy %s", encoded)
			}
		}
	})
	t.Run("Should keep the canonical JSON and detach mutable encodings", func(t *testing.T) {
		t.Parallel()
		for _, ceiling := range []*[]string{nil, new([]string{}), new([]string{"docs", "sentry"})} {
			source := SessionPermissionPolicy{
				ToolsMode: PermissionList, MCPServersMode: PermissionInherit,
				Tools: []string{"compozy__session_list", "compozy__session_create"}, Skills: []string{"review"},
				MCPServers: []string{"docs"}, WorkspacePaths: []string{"/project"},
				AncestorMCPCeiling: ceiling, MaterializedTools: true, MaterializedMCPServers: true,
			}
			want, err := EncodeSessionPermissionPolicy(source)
			if err != nil {
				t.Fatal(err)
			}
			frozen := FreezePermissionPolicy(source)
			bytes, err := frozen.MarshalJSON()
			if err != nil || string(bytes) != want {
				t.Fatalf("encoded policy = %s, %v, want %s", bytes, err, want)
			}
			bytes[0] = '!'
			lineage := SessionLineage{RootSessionID: "root", PermissionPolicy: frozen}
			raw, err := jsonv2.Marshal(lineage)
			if err != nil || !strings.Contains(string(raw), `"permission_policy":`+want) {
				t.Fatalf("lineage = %s, %v, want %s", raw, err, want)
			}
			var decoded SessionLineage
			if err := jsonv2.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(decoded, lineage) {
				t.Fatalf("decoded lineage = %#v, want %#v", decoded, lineage)
			}
			clone := CloneSessionLineage(&lineage)
			if err := jsonv2.Unmarshal([]byte(`{"permission_policy":{"tools":[]}}`), clone); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(lineage.PermissionPolicy.Thaw(), NormalizeSessionPermissionPolicy(source)) {
				t.Fatal("decoding a copy changed the original")
			}
		}
	})
}
