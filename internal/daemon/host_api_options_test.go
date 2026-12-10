package daemon

import (
	"testing"

	"github.com/compozy/compozy/internal/profile"
)

// UT-160: an unwired profile manager must not become a profile name resolver.
// Assigning a nil *profile.Manager to the interface field would produce a
// non-nil interface holding a nil receiver, so the nil check inside
// resolveProfileName would pass and the verdict policy would dereference a nil
// store.
func TestBuildHostAPIOptionsKeepsUnwiredProfileManagerUnresolved(t *testing.T) {
	t.Parallel()

	t.Run("Should leave the verdict policy gate without a profile resolver", func(t *testing.T) {
		t.Parallel()

		deps := &extensionManagerDeps{Profiles: nil}
		gate := newLoopSessionPolicyGate(deps)
		if gate == nil {
			t.Fatal("newLoopSessionPolicyGate() = nil")
		}
		if gate.profileNames != nil {
			t.Fatalf("gate.profileNames = %#v, want nil resolver for an unwired profile manager", gate.profileNames)
		}
	})

	t.Run("Should wire a live profile manager as the resolver", func(t *testing.T) {
		t.Parallel()

		manager := &profile.Manager{}
		deps := &extensionManagerDeps{Profiles: manager}
		gate := newLoopSessionPolicyGate(deps)
		if gate == nil {
			t.Fatal("newLoopSessionPolicyGate() = nil")
		}
		if gate.profileNames == nil {
			t.Fatal("gate.profileNames = nil, want the wired profile manager")
		}
	})
}
