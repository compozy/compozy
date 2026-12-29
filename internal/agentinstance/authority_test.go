package agentinstance

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type callerReaderStub struct{ caller Caller }

var _ CallerReader = callerReaderStub{}

func (r callerReaderStub) InstanceCaller(context.Context, string) (Caller, error) {
	return r.caller, nil
}

func (r callerReaderStub) OriginatingInstanceID(context.Context, string) (string, error) {
	return r.caller.InstanceID, nil
}

func TestInstanceAuthority(t *testing.T) {
	for _, tc := range []struct {
		name, verb, reason, callerInstance string
		allowed                            bool
	}{
		{"Should allow own reports", "reports", "", "own", true},
		{"Should allow own instance listing", "list", "", "own", true},
		{"Should allow pausing own instance", "pause", "", "own", true},
		{"Should allow archiving own instance", "archive", "", "own", true},
		{"Should allow restoring own instance", "unarchive", "", "own", true},
		{"Should refuse to restore another instance", "unarchive", "", "other", false},
		{"Should allow ensuring own main session", "ensure_main", "", "own", true},
		{"Should allow checking own instance", "check", "", "own", true},
		{"Should allow disabling own checks", "checks_off", "", "own", true},
		{"Should reject unknown operations on own instance", "unknown", "", "own", false},
		{"Should reject other instance reads", "reports", "", "other", false},
		{"Should reject manual resume", "resume", "manual", "own", false},
		{"Should reject fatigue resume", "resume", "fatigue", "own", false},
		{"Should reject unattended resume", "resume", "unattended", "own", false},
		{"Should reject an unknown definition pause resume", "resume", "definition_future", "own", false},
		{"Should reject unknown pause resume", "resume", "future_reason", "own", false},
		{"Should reject empty pause resume", "resume", "", "own", false},
		{"Should allow changed definition resume", "resume", "definition_not_always_on", "own", true},
		{"Should allow definition pause resume", "resume", "definition_missing", "own", true},
		{"Should reject agent adoption", "adopt", "", "own", false},
		{"Should reject enabling checks", "checks_on", "", "own", false},
		{"Should allow turning off own skill auto-approve [UT-028]", "skill_auto_approve_off", "", "own", true},
		{"Should reject turning off another instance's skill auto-approve [UT-028]", "skill_auto_approve_off", "", "other", false},
		{"Should reject any verb that would turn skill auto-approve on [UT-028]", "skill_auto_approve", "", "own", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			authority := Authority{
				Callers: callerReaderStub{
					Caller{InstanceID: tc.callerInstance, AgentName: "coder", ProfileID: "profile"},
				},
			}
			err := authority.Authorize(
				t.Context(),
				workspaceaccess.ActorRef{Kind: workspaceaccess.ActorAgentSession, SessionID: "caller"},
				Instance{ID: "own", AgentName: "coder", ProfileID: "profile", PauseReason: tc.reason},
				tc.verb,
			)
			if (err == nil) != tc.allowed {
				t.Fatalf("Authorize: %v", err)
			}
			if !tc.allowed && !errors.Is(err, ErrForbidden) {
				t.Fatalf("wrong denial: %v", err)
			}
		})
	}
	t.Run("Should intersect all permission categories without widening the child", func(t *testing.T) {
		t.Parallel()
		child := store.SessionPermissionPolicy{
			WorkspacePathsMode: store.PermissionList,
			MCPServersMode:     store.PermissionList, ToolsMode: store.PermissionList,
			Tools:          []string{"tool__read"},
			Skills:         []string{"read"},
			MCPServers:     []string{"docs"},
			WorkspacePaths: []string{"/one"},
		}
		definition := store.SessionPermissionPolicy{
			Tools:          []string{"tool__read", "tool__write"},
			Skills:         []string{"read", "write"},
			MCPServers:     []string{"docs", "admin"},
			WorkspacePaths: []string{"/one", "/two"},
		}
		if got := IntersectPermissions(child, definition); !reflect.DeepEqual(got, child) {
			t.Fatalf("intersection: %#v", got)
		}
	})
}

// IT-042: authority must retain instance, agent, and profile isolation for every verb.
func TestInstanceAuthorityIsolation(t *testing.T) {
	for _, verb := range []string{"list", "reports", "pause", "archive", "ensure_main", "check", "checks_off", "resume", "adopt", "checks_on", "unknown"} {
		t.Run("Should enforce caller identity for "+verb, func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name   string
				caller Caller
			}{
				{"Should reject a different instance", Caller{InstanceID: "other", AgentName: "coder", ProfileID: "profile"}},
				{"Should reject a different agent", Caller{InstanceID: "own", AgentName: "other", ProfileID: "profile"}},
				{"Should reject a different profile", Caller{InstanceID: "own", AgentName: "coder", ProfileID: "other"}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					authority := Authority{Callers: callerReaderStub{tc.caller}}
					err := authority.Authorize(
						t.Context(),
						workspaceaccess.ActorRef{Kind: workspaceaccess.ActorAgentSession, SessionID: "caller"},
						Instance{ID: "own", AgentName: "coder", ProfileID: "profile"},
						verb,
					)
					if !errors.Is(err, ErrForbidden) {
						t.Fatalf("Authorize: got %v, want forbidden", err)
					}
				})
			}
		})
	}
}
