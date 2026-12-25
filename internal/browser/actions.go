package browser

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strings"
)

func invalidAction() error {
	return failure(ErrorCodeInvalidRequest, "Select an action and supply only its required or optional fields.")
}

const targetFields = "ref selector x y"

var actionFields = map[string]string{
	actionClick:         targetFields + " modifiers",
	actionDoubleClick:   targetFields + " modifiers",
	actionHover:         targetFields,
	actionFill:          "ref selector text secret_ref",
	actionType:          targetFields + " text",
	actionSelect:        "ref selector values",
	actionDrag:          "source_ref target_ref",
	actionPress:         "ref selector key modifiers",
	actionScroll:        targetFields + " delta_x delta_y",
	actionResize:        fieldViewport,
	actionSetAppearance: "color_scheme zoom",
	actionUpload:        "ref selector paths chooser_id",
	actionDialog:        actionDialog,
}

func fieldsAllowed(action string, fields map[string]json.RawMessage) bool {
	names, ok := actionFields[action]
	if !ok {
		return false
	}
	allowed := strings.Fields(names + " action timeout_ms")
	for key, value := range fields {
		if !slices.Contains(allowed, key) || bytes.Equal(value, []byte(jsonNull)) {
			return false
		}
	}
	return true
}

// UnmarshalJSON checks presence before decoding. An empty or zero-valued
// extraneous field must not disappear through omitempty.
func (r *ActRequest) UnmarshalJSON(data []byte) error {
	type request ActRequest
	var raw map[string]json.RawMessage
	var req request
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return invalidAction()
	}
	if err := json.Unmarshal(data, &raw); err != nil || !fieldsAllowed(req.Action, raw) {
		return invalidAction()
	}
	*r = ActRequest(req)
	return nil
}

func ValidateActRequest(req ActRequest) error {
	data, err := json.Marshal(req)
	if err != nil {
		return invalidAction()
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return invalidAction()
	}
	// Empty arrays still count as supplied when callers construct the Go type.
	if req.Modifiers != nil {
		fields[fieldModifiers] = nil
	}
	if req.Paths != nil {
		fields["paths"] = nil
	}
	if req.Values != nil {
		fields["values"] = nil
	}
	if !fieldsAllowed(req.Action, fields) || req.TimeoutMS < 0 {
		return invalidAction()
	}
	targets, err := actionTargets(req)
	if err != nil {
		return err
	}
	for _, mod := range req.Modifiers {
		if !slices.Contains([]string{keyNameAlt, keyNameControl, keyNameMeta, keyNameShift}, mod) {
			return invalidAction()
		}
	}
	if !validActionArgs(req, targets) {
		return invalidAction()
	}
	return nil
}

func validActionArgs(r ActRequest, targets int) bool {
	switch r.Action {
	case actionClick, actionDoubleClick, actionHover:
		return targets == 1
	case actionFill:
		return targets == 1 && validFill(r)
	case actionType:
		return targets == 1 && r.Text != nil
	case actionSelect:
		return targets == 1 && len(r.Values) > 0
	case actionDrag:
		return strings.TrimSpace(r.SourceRef) != "" && strings.TrimSpace(r.TargetRef) != ""
	case actionPress:
		return r.Key != ""
	case actionScroll:
		return nonzeroDelta(r.DeltaX) || nonzeroDelta(r.DeltaY)
	case actionResize:
		return validResize(r)
	case actionSetAppearance:
		return validAppearance(r)
	case actionUpload:
		return targets == 1 && validUploadPaths(r.Paths)
	case actionDialog:
		return r.Dialog != nil
	}
	return false
}

func validAppearance(r ActRequest) bool {
	if r.Zoom != nil && (*r.Zoom < 0.25 || *r.Zoom > 5) {
		return false
	}
	if r.ColorScheme == "" {
		return r.Zoom != nil
	}
	return slices.Contains([]string{"dark", "light", systemColorScheme}, r.ColorScheme)
}

func actionTargets(req ActRequest) (int, error) {
	targets := 0
	for _, v := range []string{req.Ref, req.Selector, req.ChooserID} {
		if v != "" {
			if strings.TrimSpace(v) == "" {
				return 0, invalidAction()
			}
			targets++
		}
	}
	if req.X != nil || req.Y != nil {
		if req.X == nil || req.Y == nil || *req.X < 0 || *req.Y < 0 {
			return 0, invalidAction()
		}
		targets++
	}
	if targets > 1 {
		return 0, invalidAction()
	}
	return targets, nil
}

func validResize(r ActRequest) bool {
	if r.Viewport == nil {
		return false
	}
	v := r.Viewport
	switch v.Mode {
	case viewportFill:
		return v.PresetID == ""
	case viewportPreset:
		return v.PresetID != ""
	case "", viewportFreeform:
		return v.Width > 0 && v.Height > 0 && v.PresetID == ""
	}
	return false
}

func validFill(r ActRequest) bool {
	if r.Text != nil {
		return r.SecretRef == ""
	}
	const prefix = "vault:browser/"
	return strings.HasPrefix(r.SecretRef, prefix) && len(r.SecretRef) > len(prefix)
}

func nonzeroDelta(delta *float64) bool {
	return delta != nil && math.Abs(*delta) > 0
}

func validUploadPaths(paths []string) bool {
	return len(paths) > 0 && len(paths) <= 20 && !slices.Contains(paths, "")
}
