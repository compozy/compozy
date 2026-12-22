// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"net/http"

	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/remoteproto"
)

// MobileCloudOperations is the cloud mobile operation set (Business Rule 18a). A mobile device
// session reaches only these route patterns. Every other route that accepts a device credential
// refuses it.
var MobileCloudOperations = map[string]bool{
	"POST /v1/session/refresh":               true,
	"POST /v1/session/logout":                true,
	"GET /v1/account":                        true,
	"DELETE /v1/account":                     true,
	"GET /v1/devices":                        true,
	"GET /v1/devices/{id}":                   true,
	"DELETE /v1/devices/{id}":                true,
	"GET /v1/computers":                      true,
	"POST /v1/computers/{id}/grants":         true,
	"PUT /v1/devices/self/push":              true,
	"DELETE /v1/devices/self/push":           true,
	"POST /v1/mobile/reauth":                 true,
	"POST /v1/mobile/reauth/email-code":      true,
	"POST /v1/mobile/sign-in/apple":          true,
	"POST /v1/billing/store-purchase-intent": true,
	"POST /v1/billing/store-sync":            true,
}

var errOperationNotAllowedForDeviceKind = &auth.Failure{
	Status: http.StatusForbidden, Code: "operation_not_allowed_for_device_kind",
	Message: "Phones can't use this operation.",
}

// AdmitMobileOperation refuses a mobile device on a route pattern outside the cloud mobile
// operation set. Other device kinds keep the released behavior.
func AdmitMobileOperation(kind remoteproto.DeviceKind, pattern string) error {
	if kind != remoteproto.DeviceKindMobile || MobileCloudOperations[pattern] {
		return nil
	}
	return errOperationNotAllowedForDeviceKind
}
