// SPDX-License-Identifier: FSL-1.1-MIT

package control

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

// MobileFreshAuthWindow is how long a server-verified fresh re-authentication lets a mobile
// device delete its account.
const MobileFreshAuthWindow = 10 * time.Minute

const (
	maxReportedCapabilities = 32
	maxReportedValue        = 64
)

var (
	errComputerUpdateRequired = &Error{http.StatusConflict, "computer_update_required",
		"Update Compozy on this computer to use it from a phone."}
	errRouteNotAllowedForDeviceKind = &Error{http.StatusForbidden, "operation_not_allowed_for_device_kind",
		"Phones connect only through the hosted route."}
	errScopeNotAllowedForDeviceKind = &Error{http.StatusBadRequest, "scope_not_allowed_for_device_kind",
		"Phones can hold only sessions:operate."}
	errDeviceKindNotAllowed = &Error{http.StatusForbidden, "device_kind_not_allowed",
		"A phone can remove only itself and other phones."}
	errAdminNotAllowedForDeviceKind = &Error{http.StatusBadRequest, "scope_not_allowed_for_device_kind",
		"A phone can't be trusted for admin."}
	errFreshAuthRequired = &Error{http.StatusForbidden, "fresh_auth_required",
		"Sign in again to delete this account."}
)

func deviceKind(device store.ControlDevice) remoteproto.DeviceKind {
	return remoteproto.DeviceKind(device.Kind)
}

// ReportedControl returns the bounded version and capabilities of a control hello.
// A value that is empty, too long, or repeated is dropped.
func ReportedControl(hello remoteproto.ComputerAuthentication) (string, []string) {
	version := strings.TrimSpace(hello.Version)
	if len(version) > maxReportedValue {
		version = ""
	}
	capabilities := make([]string, 0, min(len(hello.Capabilities), maxReportedCapabilities))
	for _, capability := range hello.Capabilities {
		if len(capabilities) == maxReportedCapabilities {
			break
		}
		if capability == "" || len(capability) > maxReportedValue || slices.Contains(capabilities, capability) {
			continue
		}
		capabilities = append(capabilities, capability)
	}
	return version, capabilities
}

// reportControl stores the hello of a new control link. It returns true when the computer
// reports mobile_gate.v1 for the first time. That computer must get a snapshot with device
// kinds, so the caller advances the security epoch once.
func (s *Service) reportControl(
	ctx context.Context, q *store.Queries, current, identity store.ControlComputer,
) (bool, error) {
	return q.ReportComputerControl(
		ctx, current, identity.ReportedVersion, identity.Capabilities, remoteproto.CapabilityMobileGate,
	)
}

// admitMobileGrant refuses a mobile grant for a route other than the hosted one (Business Rule 16),
// and for a computer that did not report the mobile gate on its last control link connect.
// Other device kinds use every route of the plan and ignore capabilities.
func admitMobileGrant(
	device store.ControlDevice, computer store.ControlComputer, route remoteproto.RouteKind,
) error {
	if deviceKind(device) != remoteproto.DeviceKindMobile {
		return nil
	}
	if route != remoteproto.RouteCloud {
		return errRouteNotAllowedForDeviceKind
	}
	if !slices.Contains(computer.Capabilities, remoteproto.CapabilityMobileGate) {
		return errComputerUpdateRequired
	}
	return nil
}

// addPhoneFields adds what a phone needs to show a computer status without a connect attempt
// (US-009, US-012). The grant and the computer still decide every access.
func addPhoneFields(
	ctx context.Context, q *store.Queries, view *Computer, row store.ControlComputer, device store.ControlDevice,
) error {
	scopes, err := q.EffectiveControlScopes(ctx, device, row.ID)
	if err != nil {
		return err
	}
	view.Version = cmp.Or(row.ReportedVersion, row.Version)
	view.LastSeenAt = row.LastControlAt
	view.Capabilities = append([]string{}, row.Capabilities...)
	view.PhoneAccessAllowed = new(len(scopes) > 0)
	return nil
}

// admitRevoke applies Decision D6: a mobile device may revoke itself and other mobile devices.
func admitRevoke(caller, target store.ControlDevice) error {
	if caller.ID == target.ID {
		return nil
	}
	if deviceKind(caller) == remoteproto.DeviceKindMobile {
		if deviceKind(target) != remoteproto.DeviceKindMobile {
			return errDeviceKindNotAllowed
		}
		return nil
	}
	if !caller.Admin {
		return errAdminRequired
	}
	return nil
}

// admitDeviceScopes refuses a per-computer scope set that gives a mobile device a scope
// other than sessions:operate.
func admitDeviceScopes(kind remoteproto.DeviceKind, scopes []remoteproto.Scope) error {
	if kind != remoteproto.DeviceKindMobile {
		return nil
	}
	for _, scope := range scopes {
		if !remoteproto.ScopeAllowedFor(kind, scope) {
			return errScopeNotAllowedForDeviceKind
		}
	}
	return nil
}

// admitMobileDeletion requires a fresh re-authentication of a mobile caller in the last
// MobileFreshAuthWindow. Admin devices keep the released rule.
func admitMobileDeletion(device store.ControlDevice, now time.Time) error {
	if deviceKind(device) != remoteproto.DeviceKindMobile {
		if !device.Admin {
			return errAdminRequired
		}
		return nil
	}
	if device.FreshAuthAt.IsZero() || now.Sub(device.FreshAuthAt) > MobileFreshAuthWindow {
		return errFreshAuthRequired
	}
	return nil
}
