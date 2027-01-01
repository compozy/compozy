package tools

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type Access string

const (
	AccessRead  Access = "read"
	AccessWrite Access = "write"
)

func AccessOf(d Descriptor) Access {
	if d.ReadOnly && !d.Destructive && !d.OpenWorld && !d.RequiresInteraction && d.Risk == RiskRead {
		return AccessRead
	}
	return AccessWrite
}

type CheckInPolicy struct {
	ObserveRead       func(int, ToolResult) `json:"-"`
	RequiredReads     []RequiredReadSpec
	Unbound           bool
	Mode              string
	AuthorityApproved bool
	NoMainSession     bool
	Disabled          bool
	OccurrenceID      string
	InstanceID        string
	AllowWrites       []string
	MaxToolCalls      int
	MaxWriteCalls     int
	Ceiling           func(Descriptor, json.RawMessage) bool                  `json:"-"`
	RunsUnattended    func(context.Context, Descriptor, json.RawMessage) bool `json:"-"`
}

func (p *CheckInPolicy) AllowsApprovedWrites() bool {
	return p.Mode == "run" || p.Mode == "check"
}

func (d Descriptor) CheckInWritable() bool {
	return AccessOf(d) == AccessWrite && (d.Backend.Kind == BackendMCP || IsCheckInWritable(d.ID))
}

func IsCheckInWritable(id ToolID) bool { return id == ToolIDNotify }
func (p *CheckInPolicy) denial(ctx context.Context, d Descriptor, input json.RawMessage) ReasonCode {
	if p.Unbound {
		return ReasonPolicyDenied
	}
	if (!p.AllowsApprovedWrites() || strings.HasPrefix(d.ID.String(), "compozy__browser_")) &&
		AccessOf(d) == AccessWrite {
		return ReasonCheckInWriteNotAllowed
	}
	if p.NoMainSession {
		return ReasonCheckInNoMainSession
	}
	if d.ID == ToolIDClarify || d.RequiresInteraction {
		return ReasonCheckInToolNotWritable
	}
	if p.Disabled &&
		(AccessOf(d) != AccessRead || d.Source.Kind != SourceBuiltin ||
			strings.HasPrefix(string(d.ID), "compozy__terminal_")) {
		return ReasonPolicyDenied
	}
	if p.Ceiling != nil && !p.Ceiling(d, input) {
		return ReasonPolicyDenied
	}
	if AccessOf(d) == AccessRead {
		return ""
	}
	return p.writeDenial(ctx, d, input)
}

func (p *CheckInPolicy) writeDenial(ctx context.Context, d Descriptor, input json.RawMessage) ReasonCode {
	if d.Backend.Kind != BackendMCP && !IsCheckInWritable(d.ID) {
		return ReasonCheckInToolNotWritable
	}
	matched := checkInWriteMatches(d.ID, p.AllowWrites)
	if !p.AuthorityApproved || !matched {
		return ReasonCheckInWriteNotAllowed
	}
	if p.RunsUnattended == nil || !p.RunsUnattended(ctx, d, input) {
		return ReasonCheckInWriteNeedsApproval
	}
	return ""
}

type CheckInAttempt struct {
	MatchedReadIDs []string
	OccurrenceID   string
	ToolID         ToolID
	Backend        BackendKind
	MCPServer      string
	Access         Access
	DenyReason     string
	InputDigest    string
	ArgsPreview    string
}
type CheckInDecision struct {
	Seq     int
	Allowed bool
	Reason  string
}
type CheckInRecorder interface {
	Begin(context.Context, CheckInAttempt, CheckInPolicy) (CheckInDecision, error)
	Finish(context.Context, string, int, string, string, time.Duration) error
}

func checkInWriteMatches(id ToolID, selectors []string) bool {
	for _, selector := range selectors {
		if selector == string(id) {
			return true
		}
		if strings.HasPrefix(selector, "mcp__") && strings.HasSuffix(selector, "__*") &&
			strings.HasPrefix(string(id), strings.TrimSuffix(selector, "*")) {
			return true
		}
	}
	return false
}
