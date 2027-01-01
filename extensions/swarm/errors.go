package swarm

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
)

const (
	fieldLimit           = "limit"
	fieldName            = "name"
	fieldReason          = "reason"
	codeWorktreeNotFound = "worktree_not_found"
)

const (
	codeSwarmState             = "swarm_state"
	codeRuntimeUnavailable     = "runtime_unavailable"
	codeParentPolicyRestricted = "parent_policy_restricted"
)

type details = map[string]any

func failure(code, message string, data details) *sdk.RPCError {
	category := "tool_invalid_input"
	switch code {
	case "swarm_not_found":
		category = "tool_not_found"
	case "forbidden", "not_a_participant", codeParentPolicyRestricted, codeChildDepth, codeChildrenDisabled,
		codeChildBudget, codeChildWorktree, codeChildTools:
		category = "tool_denied"
	case codeRuntimeUnavailable, daemonStarting, daemonDraining, "add_timeout", "restart_timeout", "restart_incomplete":
		category = "tool_unavailable"
	case codeSwarmState, codeChildLimit,
		"restart_in_progress",
		"restart_interrupted",
		"limit_restarts",
		"member_has_helpers",
		"checkout_unavailable",
		"already_in_swarm",
		"session_annotated_by_other",
		"name_taken",
		"limit_live_members",
		"limit_lifetime_members":
		category = "tool_conflict"
	}
	return sdk.NewToolFailure(category, code, message, data)
}

func invalid(field, reason string) error {
	return failure("invalid_input", "Invalid "+field+": "+reason+".", details{"field": field, fieldReason: reason})
}

func tooLarge(field, unit string, limit, actual int) error {
	return failure("too_large", field+" exceeds the limit.", details{fieldLimit: limit, "actual": actual, "unit": unit})
}

func forbidden(required string) error {
	return failure("forbidden", "This action requires "+required+".", details{"required": required})
}

func invalidState(state string) error {
	return failure(codeSwarmState, "Swarm action unavailable in state "+state+".", details{"state": state})
}

func hostError(err error) (code, namespace string) {
	if rpc, ok := errors.AsType[*sdk.RPCError](err); ok {
		var payload struct {
			Code      string `json:"code"`
			Namespace string `json:"namespace"`
		}
		if json.Unmarshal(rpc.Data, &payload) == nil {
			return payload.Code, payload.Namespace
		}
	}
	return "", ""
}

func domainError(err error) string {
	if rpc, ok := errors.AsType[*sdk.RPCError](err); ok {
		var payload struct {
			Code string `json:"domain_code"`
		}
		if json.Unmarshal(rpc.Data, &payload) == nil {
			return payload.Code
		}
	}
	return ""
}

func requireRequestID(id string) error {
	if strings.TrimSpace(id) == "" || len(id) > 256 {
		return invalid("request_id", "provide an identifier of up to 256 bytes")
	}
	return nil
}

const (
	codeChildDepth       = "instance_child_depth"
	codeChildrenDisabled = "instance_children_disabled"
	codeChildBudget      = "instance_budget_exhausted"
	codeChildWorktree    = "instance_child_needs_worktree"
	codeChildLimit       = "instance_child_limit"
	codeChildTools       = "instance_child_tools_denied"
)

func instanceRefusal(code string, err error) error {
	switch code {
	case codeChildDepth:
		return failure(code, "Only the active main session of the agent can add members.", nil)
	case codeChildrenDisabled:
		return failure(code, "The operator disabled Swarm for always-on agents.", nil)
	case codeChildBudget:
		return failure(code, "The agent reached its spending limit. New turns cannot start.", nil)
	case codeChildWorktree:
		return failure(code, `Each member needs its own worktree. Use workspace "own".`, nil)
	case codeChildLimit:
		var counts struct {
			Live  int `json:"live"`
			Limit int `json:"limit"`
		}
		if rpc, ok := errors.AsType[*sdk.RPCError](
			err,
		); ok && json.Unmarshal(rpc.Data, &counts) == nil &&
			counts.Limit > 0 {
			return failure(
				code,
				fmt.Sprintf("The agent has %d live members. The limit is %d.", counts.Live, counts.Limit),
				details{"live": counts.Live, fieldLimit: counts.Limit},
			)
		}
		return failure(code, "The agent has no free member slots.", nil)
	case codeChildTools:
		return failure(
			code,
			"The agent must permit ext__swarm__* so that members can read assignments and report results.",
			nil,
		)
	default:
		return nil
	}
}
