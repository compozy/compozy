package remotehost

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// MobileFreshness bounds how old the access confirmation may be before mobile requests stop.
const MobileFreshness = 5 * time.Minute

const (
	mobileWorkspacePath  = "/api/workspaces/:workspace_id"
	mobileSessionPath    = mobileWorkspacePath + "/sessions/:session_id"
	mobileAttachmentKind = "image"
	mobilePromptRoute    = mobileSessionPath + "/prompt"
)

// Request fields and query parameters that more than one route names.
const (
	fieldLimit            = "limit"
	fieldText             = "text"
	fieldMessageID        = "message_id"
	fieldIdempotencyKey   = "idempotency_key"
	fieldProcesses        = "processes"
	fieldName             = "name"
	fieldExpectedRevision = "expected_revision"
	fieldScope            = "scope"
	fieldWithChildren     = "with_children"
)

// MobileOperation names one admitted operation for mobile remote sessions.
type MobileOperation struct {
	Method string // "GET", "POST"
	Route  string // registered route pattern, e.g. "/api/workspaces/:workspace_id/sessions/:session_id/stream"
	// Fields is the request-body allowlist of a mutating route. It is nil for reads.
	Fields []string
	// Nested is the allowlist of each object field. Such a field accepts one JSON object.
	Nested map[string][]string
	// Managed marks an operation of Decision D9. It refuses every session outside the default profile.
	Managed bool
	// Query limits parameters for writes, managed operations and reads with an explicit list.
	Query []string
	// Upload marks a multipart route. The handler accepts one "file" part and checks its bytes.
	Upload bool
}

// MobileOperations is the server-owned mobile operation set (Business Rule 18, Decisions D1 and D9).
// Every other route returns operation_not_allowed_for_device_kind for a mobile remote session.
var MobileOperations = slices.Concat(
	mobileSessionOperations,
	mobileManagementOperations,
	mobileCredentialOperations,
	mobileHeldActions,
)

var mobileSessionOperations = []MobileOperation{
	{Method: http.MethodGet, Route: "/api/agent-instances/:id/day-cards", Query: []string{fieldLimit, "all_profiles"}},
	// A phone can change only reminder delivery on its paired computer.
	{Method: http.MethodGet, Route: "/api/settings/always-on", Query: []string{}},
	{Method: http.MethodPatch, Route: "/api/settings/always-on", Fields: []string{fieldExpectedRevision, "config"},
		Nested: map[string][]string{"config": {"reminder_delays", "quiet_hours"}}},
	// SDK startup: @compozy/client reads the daemon identity before the first call.
	{Method: http.MethodGet, Route: "/api/status/identity"},
	// Session list.
	{Method: http.MethodGet, Route: "/api/sessions"},
	{Method: http.MethodGet, Route: "/api/sessions/rows"},
	{Method: http.MethodGet, Route: mobileWorkspacePath + "/sessions/rows"},
	{Method: http.MethodGet, Route: "/api/sessions/catalog-stream"},
	{Method: http.MethodGet, Route: "/api/sessions/attention-summary"},
	{Method: http.MethodGet, Route: mobileWorkspacePath + "/sessions"},
	// Session read.
	{Method: http.MethodGet, Route: mobileSessionPath},
	{Method: http.MethodGet, Route: mobileSessionPath + "/status"},
	{Method: http.MethodGet, Route: mobileSessionPath + "/transcript"},
	{Method: http.MethodGet, Route: mobileSessionPath + "/subagents", Query: []string{fieldLimit, "cursor"}},
	{Method: http.MethodGet, Route: mobileSessionPath + "/stream"},
	{Method: http.MethodGet, Route: mobileSessionPath + "/history"},
	// Needs you.
	{Method: http.MethodGet, Route: "/api/notifications/attention"},
	{Method: http.MethodPost, Route: "/api/notifications/attention/acknowledge", Fields: []string{"snapshot", "id"}},
	{Method: http.MethodGet, Route: mobileSessionPath + "/pending-interactions"},
	{Method: http.MethodGet, Route: mobileSessionPath + "/clarifications"},
	{Method: http.MethodGet, Route: mobileSessionPath + "/interactions/:request_id"},
	// Answers.
	{
		Method: http.MethodPost,
		Route:  mobileSessionPath + "/approve",
		Fields: []string{"request_id", "turn_id", "decision"},
	},
	{
		Method: http.MethodPost,
		Route:  mobileSessionPath + "/clarifications/:request_id/answer",
		Fields: []string{"choice_index", "choice_indices", fieldText, "answers", "cancel"},
	},
	// Steer.
	{Method: http.MethodPost, Route: mobilePromptRoute, Fields: []string{
		"message",
		"messages",
		fieldMessageID,
		fieldIdempotencyKey,
		"mode",
		"expected_turn_id",
		"in_reply_to",
		"attachments",
	}},
	{Method: http.MethodPost, Route: mobileSessionPath + "/prompt/cancel", Fields: []string{}},
	{Method: http.MethodPost, Route: mobileSessionPath + "/stop", Fields: []string{fieldProcesses, "wait"}},
	{Method: http.MethodPost, Route: mobileSessionPath + "/notices/seen", Fields: []string{"notice_id"}},
	{Method: http.MethodPost, Route: mobileSessionPath + "/mark-seen", Fields: []string{"acknowledge_blockers"}},
	{Method: http.MethodPost, Route: "/api/sessions/mark-seen", Fields: []string{
		"session_ids", "root_session_id", "workspace_id", "all_workspaces", "acknowledge_blockers", "dry_run",
	}},
	{Method: http.MethodGet, Route: mobileSessionPath + "/prompt/queue"},
	// Attach (Decision D8): images only, no delete.
	{Method: http.MethodPost, Route: mobileSessionPath + "/attachments", Fields: []string{"file"}, Upload: true},
	{Method: http.MethodGet, Route: mobileSessionPath + "/attachments/:attachment_id/bytes"},
	// Create.
	{Method: http.MethodGet, Route: "/api/mobile/session-options"},
	{Method: http.MethodPost, Route: "/api/sessions", Fields: []string{
		"workspace",
		"agent_name",
		fieldName,
		fieldIdempotencyKey,
	}},
	// Workspaces.
	{Method: http.MethodGet, Route: "/api/workspaces"},
	{Method: http.MethodGet, Route: mobileWorkspacePath},
}

var (
	// ErrOperationNotAllowedForDeviceKind refuses a route outside the mobile operation set.
	ErrOperationNotAllowedForDeviceKind = &Failure{
		http.StatusForbidden,
		"operation_not_allowed_for_device_kind",
		"Phones can't use this operation.",
		nil,
	}
	// ErrRouteNotAllowedForDeviceKind refuses a phone on the SSH and direct routes.
	ErrRouteNotAllowedForDeviceKind = &Failure{
		http.StatusForbidden,
		"operation_not_allowed_for_device_kind",
		"Phones connect only through the hosted route.",
		nil,
	}
	// ErrAttachmentTypeNotAllowedForDeviceKind refuses a phone upload that is not PNG, JPEG, or WebP.
	ErrAttachmentTypeNotAllowedForDeviceKind = &Failure{
		http.StatusForbidden,
		"attachment_type_not_allowed_for_device_kind",
		"Phones can attach images only.",
		nil,
	}
	// ErrAccessUnconfirmed refuses mobile mints and requests while the access confirmation is stale.
	ErrAccessUnconfirmed = &Failure{
		http.StatusServiceUnavailable,
		"access_unconfirmed",
		"This computer can't confirm phone access right now. Try again.",
		nil,
	}
	// ErrScopeNotAllowedForDeviceKind refuses a scope outside the device kind ceiling.
	ErrScopeNotAllowedForDeviceKind = &Failure{
		http.StatusForbidden,
		"scope_not_allowed_for_device_kind",
		"Phones can hold only sessions:operate.",
		nil,
	}
	errMobileBodyInvalid = &Failure{
		http.StatusBadRequest,
		invalidRemoteRequestCode,
		"The request body must be one JSON object without repeated names.",
		nil,
	}
)

// FieldNotAllowedForDeviceKind refuses one request field outside the mobile allowlist.
func FieldNotAllowedForDeviceKind(field string) error {
	return &Failure{
		http.StatusForbidden,
		"field_not_allowed_for_device_kind",
		"Phones can't set " + field + ".",
		map[string]string{"field": field},
	}
}

// Mobile reports whether the applied security snapshot lists the principal's device as mobile.
func (p Principal) Mobile() bool {
	return p.Kind == remoteproto.DeviceKindMobile
}

// MobileOperationFor returns the admitted operation for a method and registered route pattern.
func MobileOperationFor(method, route string) (MobileOperation, bool) {
	index := slices.IndexFunc(MobileOperations, func(op MobileOperation) bool {
		return op.Method == method && op.Route == route
	})
	if index < 0 {
		return MobileOperation{}, false
	}
	return MobileOperations[index], true
}

// AdmitMobile applies the mobile operation set to one request. A principal that is not
// mobile is never checked. route is the registered route pattern, not the request path.
func AdmitMobile(p Principal, method, route string, query url.Values, body []byte) error {
	if !p.Mobile() {
		return nil
	}
	op, ok := MobileOperationFor(method, route)
	if !ok {
		return ErrOperationNotAllowedForDeviceKind
	}
	if op.Managed || op.Query != nil || op.Method != http.MethodGet {
		if err := admitMobileNames(slices.Collect(maps.Keys(query)), op.Query, ""); err != nil {
			return err
		}
	}
	if err := admitMobileActionQuery(op.Route, query); err != nil {
		return err
	}
	if op.Route == mobileUnbindRoute {
		values := query[fieldExpectedWorktreeID]
		if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
			return &Failure{http.StatusBadRequest, invalidRemoteRequestCode, "Specify one current worktree ID.", nil}
		}
	}
	if op.Fields == nil || op.Upload {
		return nil
	}
	return admitMobileFields(op, body)
}

func admitMobileFields(op MobileOperation, body []byte) error {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	fields, err := admitMobileObject(body, op.Fields, "")
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(op.Nested)) {
		raw, present := fields[name]
		if !present {
			continue
		}
		if _, err := admitMobileObject(raw, op.Nested[name], name+"."); err != nil {
			return err
		}
	}
	if op.Route == "/api/credentials/approvers/challenges" && string(fields["kind"]) != `"mobile"` {
		return FieldNotAllowedForDeviceKind("kind")
	}
	if raw, ok := fields["answers"]; ok {
		var answers []jsontext.Value
		if err := json.Unmarshal(raw, &answers); err != nil || answers == nil {
			return errMobileBodyInvalid
		}
		for _, answer := range answers {
			if _, err := admitMobileObject(
				answer,
				[]string{"choice_index", "choice_indices", fieldText},
				"answers.",
			); err != nil {
				return err
			}
		}
	}
	if op.Route == mobilePromptRoute {
		return admitMobileAttachmentRefs(fields["attachments"])
	}
	return nil
}

// admitMobileObject decodes one JSON object and refuses a member outside allowed.
func admitMobileObject(raw []byte, allowed []string, prefix string) (map[string]jsontext.Value, error) {
	var fields map[string]jsontext.Value
	// json/v2 rejects duplicate member names, so a repeated key cannot hide a refused value.
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errMobileBodyInvalid
	}
	return fields, admitMobileNames(slices.Collect(maps.Keys(fields)), allowed, prefix)
}

func admitMobileNames(names, allowed []string, prefix string) error {
	slices.Sort(names)
	for _, name := range names {
		if !slices.Contains(allowed, name) {
			return FieldNotAllowedForDeviceKind(prefix + name)
		}
	}
	return nil
}

// admitMobileAttachmentRefs refuses non-image refs early. The prompt handler still
// checks that every ref is an image stored in the same session.
func admitMobileAttachmentRefs(raw jsontext.Value) error {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	var refs []struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &refs); err != nil {
		return FieldNotAllowedForDeviceKind("attachments")
	}
	for _, ref := range refs {
		if ref.Kind != mobileAttachmentKind {
			return FieldNotAllowedForDeviceKind("attachments")
		}
	}
	return nil
}

// snapshotDeviceKind reads the kind of a device from the applied snapshot. A device that
// is missing, or listed with no kind, counts as mobile (fail closed).
func snapshotDeviceKind(snapshot remoteproto.SecuritySnapshot, id remoteproto.DeviceID) remoteproto.DeviceKind {
	for _, device := range snapshot.Devices {
		if device.DeviceID == id {
			if device.Kind.Valid() {
				return device.Kind
			}
			return remoteproto.DeviceKindMobile
		}
	}
	return remoteproto.DeviceKindMobile
}

// admitMobileRoute applies the route rule of phones (Business Rule 16) to a device kind. The
// computer checks it again, so a grant from an older cloud cannot open another route.
func admitMobileRoute(kind remoteproto.DeviceKind, route remoteproto.RouteKind) error {
	if kind == remoteproto.DeviceKindMobile && route != remoteproto.RouteCloud {
		return ErrRouteNotAllowedForDeviceKind
	}
	return nil
}

// accessAge returns the wall-clock age of a confirmation. The monotonic clock stops while a
// laptop sleeps, so it would report an old confirmation as fresh after the wake.
func accessAge(confirmedAt, now time.Time) time.Duration {
	return now.Round(0).Sub(confirmedAt.Round(0))
}

// accessStale reports whether a confirmation no longer admits a phone. A confirmation from
// the far future means that the wall clock moved back, so its real age is unknown.
func accessStale(confirmedAt, now time.Time) bool {
	return confirmedAt.IsZero() || accessAge(confirmedAt, now).Abs() > MobileFreshness
}

// accessFresh applies the freshness gate (Business Rule 19) to a device kind.
func accessFresh(kind remoteproto.DeviceKind, confirmedAt, now time.Time) error {
	if kind == remoteproto.DeviceKindMobile && accessStale(confirmedAt, now) {
		return ErrAccessUnconfirmed
	}
	return nil
}
