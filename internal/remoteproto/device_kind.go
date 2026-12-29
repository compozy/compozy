package remoteproto

import "slices"

// DeviceKind names the client class of an enrolled cloud device.
type DeviceKind string

const (
	DeviceKindDesktop DeviceKind = "desktop"
	DeviceKindCLI     DeviceKind = "cli"
	DeviceKindBrowser DeviceKind = "browser"
	DeviceKindMobile  DeviceKind = "mobile"
)

// CapabilityMobileGate is the control link capability of a computer that enforces the mobile
// operation set. The cloud issues mobile grants only to a computer that reported it.
const CapabilityMobileGate = "mobile_gate.v1"

// CapabilityMobileCatalog marks a stream that cannot acknowledge operator notices.
const CapabilityMobileCatalog = "mobile_catalog.v1"

// CapabilityMobileAnswers admits grouped and multiple-choice clarification answers.
const CapabilityMobileAnswers = "mobile_answers.v1"

func (k DeviceKind) Valid() bool {
	switch k {
	case DeviceKindDesktop, DeviceKindCLI, DeviceKindBrowser, DeviceKindMobile:
		return true
	default:
		return false
	}
}

// AdminEligible reports whether a device of this kind may hold the admin flag.
// A mobile device is never admin.
func (k DeviceKind) AdminEligible() bool {
	return k != DeviceKindMobile
}

// DefaultScopesFor returns the default scopes for a new device of kind with the given admin flag.
func DefaultScopesFor(kind DeviceKind, admin bool) []Scope {
	return HostScopesFor(kind, admin, true)
}

// HostScopesFor is DefaultScopesFor limited to what the authenticated host supports.
func HostScopesFor(kind DeviceKind, admin, browserScopes bool) []Scope {
	if kind == DeviceKindMobile {
		return []Scope{ScopeSessions}
	}
	return HostScopes(admin && kind.AdminEligible(), browserScopes)
}

// ScopeCeiling returns every scope a device of kind may ever hold.
func ScopeCeiling(kind DeviceKind) []Scope {
	if kind == DeviceKindMobile {
		return []Scope{ScopeSessions}
	}
	return HostScopes(kind.AdminEligible(), true)
}

// ScopeAllowedFor reports whether scope is inside the ceiling of kind.
func ScopeAllowedFor(kind DeviceKind, scope Scope) bool {
	return slices.Contains(ScopeCeiling(kind), scope)
}

// CapScopes keeps the scopes inside the ceiling of kind, in their input order.
func CapScopes(kind DeviceKind, scopes []Scope) []Scope {
	ceiling := ScopeCeiling(kind)
	capped := make([]Scope, 0, len(scopes))
	for _, scope := range scopes {
		if slices.Contains(ceiling, scope) && !slices.Contains(capped, scope) {
			capped = append(capped, scope)
		}
	}
	return capped
}

const CapabilityMobileCredentials = "mobile_credentials.v1" // #nosec G101 -- Public mobile capability name.
