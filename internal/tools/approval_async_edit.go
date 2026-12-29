package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"maps"
	"net/mail"
	"slices"
	"strconv"
	"strings"
)

// ApprovalEditError identifies the field without returning rejected input or provider errors.
type ApprovalEditError struct {
	Path string
	Err  error
}

func (e *ApprovalEditError) Error() string        { return "The approval does not permit this edit." }
func (e *ApprovalEditError) Unwrap() error        { return e.Err }
func (e *ApprovalEditError) Is(target error) bool { return target == ErrApprovalInvalid }

// WithApprovalEditValidator resolves the current tool declaration and validates the entire edited input.
func WithApprovalEditValidator(
	validate func(context.Context, *ApprovalStatus, json.RawMessage) error,
) ApprovalCoordinatorOption {
	return func(c *asyncApprovalCoordinator) { c.validateEdit = validate }
}

// Only the coordinator can prepare the exact argument replacement for the store.
type approvedEdit struct {
	args           json.RawMessage
	previousDigest string
	digest         string
}

// EditedInput returns a copy of the validated replacement and both input digests.
func (r ApprovalResolution) EditedInput() (args json.RawMessage, previousDigest, digest string) {
	if r.edit == nil {
		return nil, "", ""
	}
	return slices.Clone(r.edit.args), r.edit.previousDigest, r.edit.digest
}

func (c *asyncApprovalCoordinator) prepareApprovalEdit(
	ctx context.Context, status *ApprovalStatus, r *ApprovalResolution,
) error {
	if status.Origin != ApprovalOriginHostedTool || status.Target.Kind != ApprovalTargetTool ||
		r.Outcome != ApprovalApproved ||
		r.DecidedBy != approvalActorHuman || r.AllowAlways || c.validateEdit == nil {
		return ErrApprovalInvalid
	}
	args, err := applyApprovalEdits(status.Args, status.EditableInput, r.Edits)
	if err != nil {
		return err
	}
	snapshot := cloneApprovalStatus(status)
	if err := c.validateEdit(ctx, &snapshot, slices.Clone(args)); err != nil {
		if errors.Is(err, ErrApprovalNoLongerValid) || errors.Is(err, context.Canceled) ||
			errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if field, ok := errors.AsType[*ApprovalEditError](err); ok {
			return field
		}
		return &ApprovalEditError{Err: err}
	}
	digest, err := HeldInputDigest(args)
	if err != nil {
		return err
	}
	r.edit = &approvedEdit{args: args, previousDigest: status.InputDigest, digest: digest}
	return nil
}

func applyApprovalEdits(
	raw json.RawMessage, fields []EditableField, edits map[string]json.RawMessage,
) (json.RawMessage, error) {
	var input any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !raw.IsValid() || decoder.Decode(&input) != nil {
		return nil, ErrApprovalInvalid
	}
	declared := make(map[string]string, len(fields))
	for _, field := range fields {
		if _, duplicate := declared[field.Path]; duplicate {
			return nil, &ApprovalEditError{Path: field.Path, Err: ErrApprovalInvalid}
		}
		declared[field.Path] = field.Kind
	}
	for _, path := range slices.Sorted(maps.Keys(edits)) {
		pointer := jsontext.Pointer(path)
		if path == "" || !pointer.IsValid() || declared[path] == "" {
			return nil, &ApprovalEditError{Path: path, Err: ErrApprovalInvalid}
		}
		for parent := pointer.Parent(); parent != ""; parent = parent.Parent() {
			if _, overlap := edits[string(parent)]; overlap {
				return nil, &ApprovalEditError{Path: path, Err: ErrApprovalInvalid}
			}
		}
		value := edits[path]
		if !value.IsValid() {
			return nil, &ApprovalEditError{Path: path, Err: ErrApprovalInvalid}
		}
		if CannotDeferApproval(value) {
			return nil, &ApprovalEditError{Path: path, Err: ErrCannotDeferSecrets}
		}
		if !replaceApprovalField(input, pointer, declared[path], value) {
			return nil, &ApprovalEditError{Path: path, Err: ErrApprovalInvalid}
		}
	}
	args, err := json.Marshal(input)
	if err != nil {
		return nil, ErrApprovalInvalid
	}
	if CannotDeferApproval(args) {
		return nil, &ApprovalEditError{Err: ErrCannotDeferSecrets}
	}
	return args, nil
}

// Replace an existing leaf only. JSON Pointer array indexes use canonical decimal notation.
func replaceApprovalField(input any, path jsontext.Pointer, kind string, raw json.RawMessage) bool {
	parent := input
	for token := range path.Parent().Tokens() {
		value, ok := approvalChild(parent, token)
		if !ok {
			return false
		}
		parent = value
	}
	key := path.LastToken()
	old, ok := approvalChild(parent, key)
	if !ok {
		return false
	}
	var value any
	if json.Unmarshal(raw, &value) != nil || !validApprovalValue(kind, old, value) {
		return false
	}
	switch p := parent.(type) {
	case map[string]any:
		p[key] = value
	case []any:
		index, err := strconv.Atoi(key)
		if err != nil {
			return false
		}
		p[index] = value
	}
	return true
}

func approvalChild(parent any, key string) (any, bool) {
	switch p := parent.(type) {
	case map[string]any:
		v, ok := p[key]
		return v, ok
	case []any:
		idx, err := strconv.Atoi(key)
		if err == nil && idx >= 0 && idx < len(p) && strconv.Itoa(idx) == key {
			return p[idx], true
		}
	}
	return nil, false
}

func validApprovalValue(kind string, old, value any) bool {
	switch next := value.(type) {
	case string:
		if _, ok := old.(string); !ok {
			return false
		}
		switch kind {
		case approvalFieldText:
			return !strings.ContainsAny(next, "\r\n")
		case "multiline":
			return true
		case approvalFieldEmailList:
			if strings.ContainsAny(next, "\r\n") {
				return false
			}
			recipients, err := mail.ParseAddressList(next)
			return err == nil && len(recipients) > 0
		}
	case []any:
		if _, ok := old.([]any); !ok || kind != approvalFieldEmailList || len(next) == 0 {
			return false
		}
		for _, item := range next {
			address, ok := item.(string)
			if !ok || strings.ContainsAny(address, "\r\n") {
				return false
			}
			if _, err := mail.ParseAddress(address); err != nil {
				return false
			}
		}
		return true
	}
	return false
}
