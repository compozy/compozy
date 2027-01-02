package session

import (
	"cmp"
	"encoding/json/v2"
	"fmt"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/uilocale"
)

const (
	SubagentCancelRequested = "requested"
	subagentCancelNone      = "none"
)

type SubagentLocation struct {
	Placement *hooks.SubagentPlacementPayload
	Computer  *hooks.SubagentComputerPayload
	Code      *hooks.SubagentCodeReturnPayload
	Tree      *store.SubagentWorktreeState
	Dirty     int
}

func SubagentLocationFor(row *store.SessionSubagent, locale uilocale.Locale) SubagentLocation {
	var view SubagentLocation
	var p store.ComputerPlacement
	if row.PlacementJSON != "" && json.Unmarshal([]byte(row.PlacementJSON), &p) == nil && p.Reason != "" {
		reason := p.Reason
		if reason == "local_pressure" && p.Cause == "memory_busy" {
			reason = "local_memory"
		}
		if reason == "local_checkout_state" {
			switch p.Cause {
			case "no_origin", "lfs_changes", "submodule_changes":
				reason = p.Cause
			}
		}
		message := locale.Format(
			"native_placement_"+reason,
			map[string]string{
				"occupied": locale.Number(int64(p.Occupied)),
				"limit":    locale.Number(int64(p.Limit)),
				"computer": p.Computer,
			},
		)
		view.Placement = &hooks.SubagentPlacementPayload{Reason: p.Reason, Cause: p.Cause, Message: message}
	}
	var f struct {
		hooks.SubagentComputerPayload
		ComputerID string                           `json:"computer_id"`
		Stop       string                           `json:"stop"`
		Skills     []string                         `json:"absent_skills"`
		Servers    []string                         `json:"absent_mcp_servers"`
		Code       *hooks.SubagentCodeReturnPayload `json:"code_return"`
		Tree       *store.SubagentWorktreeState     `json:"worktree"`
		Dirty      int                              `json:"uncommitted_files"`
	}
	if row.RemoteJSON == "" || json.Unmarshal([]byte(row.RemoteJSON), &f) != nil || f.ComputerID == "" {
		return view
	}
	c := &f.SubagentComputerPayload
	c.ID = f.ComputerID
	c.Start = cmp.Or(c.Start, fileReturnPending)
	c.Cancel = subagentCancelNone
	if f.Stop == SubagentCancelRequested && row.SettledAt == nil {
		c.Cancel = f.Stop
	}
	if len(f.Skills)+len(f.Servers) > 0 {
		c.Absent = &hooks.SubagentAbsentPayload{
			Skills:          append([]string{}, f.Skills[:min(20, len(f.Skills))]...),
			SkillsTotal:     len(f.Skills),
			MCPServers:      append([]string{}, f.Servers[:min(20, len(f.Servers))]...),
			MCPServersTotal: len(f.Servers),
		}
	}
	view.Computer = c
	view.Code = f.Code
	view.Tree = f.Tree
	view.Dirty = f.Dirty
	return view
}

func (v SubagentLocation) ResultHint() string {
	if v.Computer == nil {
		return ""
	}
	c := v.Computer
	return fmt.Sprintf(
		"Read the full answer with compozy__session_history on %s, workspace=%s, computer=%s, type=agent_message, limit=1.",
		c.SessionID,
		c.WorkspaceID,
		c.Name,
	)
}
