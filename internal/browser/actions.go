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
	"click":          targetFields + " modifiers",
	"double_click":   targetFields + " modifiers",
	"hover":          targetFields,
	"fill":           "ref selector text secret_ref",
	"type":           targetFields + " text",
	"select":         "ref selector values",
	"drag":           "source_ref target_ref",
	"press":          "ref selector key modifiers",
	"scroll":         targetFields + " delta_x delta_y",
	"resize":         "viewport",
	"set_appearance": "color_scheme",
	"upload":         "ref selector paths chooser_id",
	"dialog":         "dialog",
}

func fieldsAllowed(action string, fields map[string]json.RawMessage) bool {
	names, ok := actionFields[action]
	if !ok {
		return false
	}
	allowed := strings.Fields(names + " action timeout_ms")
	for key, value := range fields {
		if !slices.Contains(allowed, key) || bytes.Equal(value, []byte("null")) {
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
		fields["modifiers"] = nil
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
	targets := 0
	for _, v := range []string{req.Ref, req.Selector, req.ChooserID} {
		if v != "" {
			if strings.TrimSpace(v) == "" {
				return invalidAction()
			}
			targets++
		}
	}
	if req.X != nil || req.Y != nil {
		if req.X == nil || req.Y == nil || *req.X < 0 || *req.Y < 0 {
			return invalidAction()
		}
		targets++
	}
	if targets > 1 {
		return invalidAction()
	}
	for _, mod := range req.Modifiers {
		if !slices.Contains([]string{"Alt", "Control", "Meta", "Shift"}, mod) {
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
	case "click", "double_click", "hover":
		return targets == 1
	case "fill":
		return targets == 1 &&
			((r.Text != nil && r.SecretRef == "") || (r.Text == nil && strings.HasPrefix(r.SecretRef, "vault:browser/") && len(r.SecretRef) > len("vault:browser/")))
	case "type":
		return targets == 1 && r.Text != nil
	case "select":
		return targets == 1 && len(r.Values) > 0
	case "drag":
		return strings.TrimSpace(r.SourceRef) != "" && strings.TrimSpace(r.TargetRef) != ""
	case "press":
		return r.Key != ""
	case "scroll":
		return r.DeltaX != nil && math.Abs(*r.DeltaX) > 0 || r.DeltaY != nil && math.Abs(*r.DeltaY) > 0
	case "resize":
		if r.Viewport == nil {
			return false
		}
		v := r.Viewport
		switch v.Mode {
		case "fill":
			return v.PresetID == ""
		case "preset":
			return v.PresetID != ""
		case "", "freeform":
			return v.Width > 0 && v.Height > 0 && v.PresetID == ""
		}
	case "set_appearance":
		return r.ColorScheme == "dark" || r.ColorScheme == "light" || r.ColorScheme == "system"
	case "upload":
		return targets == 1 && len(r.Paths) > 0 && len(r.Paths) <= 20 && !slices.Contains(r.Paths, "")
	case "dialog":
		return r.Dialog != nil
	}
	return false
}
