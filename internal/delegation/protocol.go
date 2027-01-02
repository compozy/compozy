// Package delegation owns the private daemon-to-daemon subagent protocol.
package delegation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	PeerPath   = "/api/remote/delegations/"
	admit      = "admit"
	prepare    = "prepare"
	payload    = "payload"
	start      = "start"
	follow     = "follow"
	cancelOp   = "cancel"
	bundlePart = "bundle"
	filesPart  = "files"
	reserved   = "reserved"
	received   = "received"
	starting   = "starting"
	running    = "running"
	settled    = "settled"
	closed     = "closed"
	Automatic  = "automatic"
	Named      = "named"
	AllFull    = "all_full"
)

var (
	errInvalid  = errors.New("delegation: invalid request")
	errMissing  = errors.New("delegation: a required part is missing")
	errDenied   = errors.New("delegation: the grant does not permit this operation")
	errCanceled = errors.New("delegation: the source canceled this request")
	validID     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
)

type Bound struct {
	Mode  store.PermissionIntent
	Names []string
}
type Grant struct {
	// Attribution is fixed at admission. A parent rename never changes request identity or authority.
	Title                                    string `json:",omitzero"`
	SessionID, WorkspaceID, ProfileID, Agent string
	Depth                                    int
	Level                                    config.PermissionMode
	Approvals                                string
	Tools, Skills, MCPServers                Bound
}

func (b *Bound) valid() bool {
	if b.Mode != store.PermissionInherit && b.Mode != store.PermissionList {
		return false
	}
	for _, name := range b.Names {
		if name == "" || strings.ContainsAny(name, "*?[]\\\x00") {
			return false
		}
	}
	return true
}
func (g *Grant) valid() bool {
	return g.SessionID != "" && g.WorkspaceID != "" && g.ProfileID != "" && g.Agent != "" && g.Depth > 0 &&
		g.Level.Rank() >= 0 &&
		approvalRank(g.Approvals) >= 0 &&
		g.Tools.valid() &&
		g.Skills.valid() &&
		g.MCPServers.valid()
}
func approvalRank(value string) int {
	return slices.Index(
		[]string{remoteproto.CallerApprovalsNone, remoteproto.CallerApprovalsOnce, remoteproto.CallerApprovalsAny},
		value,
	)
}
func (g *Grant) narrow(current *Grant) error {
	if !g.valid() || !current.valid() || g.SessionID != current.SessionID || g.WorkspaceID != current.WorkspaceID ||
		g.ProfileID != current.ProfileID || g.Agent != current.Agent || g.Depth != current.Depth {
		return errDenied
	}
	if current.Level.Rank() < g.Level.Rank() {
		g.Level = current.Level
	}
	if approvalRank(current.Approvals) < approvalRank(g.Approvals) {
		g.Approvals = current.Approvals
	}
	for _, pair := range [][2]*Bound{
		{&g.Tools, &current.Tools},
		{&g.Skills, &current.Skills},
		{&g.MCPServers, &current.MCPServers},
	} {
		b, limit := pair[0], pair[1]
		names := make([]string, 0, len(b.Names))
		for _, name := range b.Names {
			if slices.Contains(limit.Names, name) {
				names = append(names, name)
			} else if b.Mode == store.PermissionList {
				return errDenied
			}
		}
		b.Names = names
	}
	return nil
}

type Request struct {
	Role                           string `json:",omitzero"`
	TaskChars                      int32  `json:",omitzero"`
	RepositoryKey, Profile, Choice string
	Runtime                        session.SubagentTarget
	Title, Task, Branch, Head      string
	Candidates, ProjectSkills      []string
	Pack                           worktree.FilePack
	Attempt                        int
}
type Admission struct {
	Request Request
	Grant   Grant
}
type Part struct {
	Kind, Digest string
	Size         int64
}
type Call struct {
	Export    string
	Received  []string
	ID        string
	Admission *Admission
	Grant     *Grant
	Part      *Part
	Cursors   map[string]int64
}
type State struct {
	Failure                                                      *hooks.SubagentFailurePayload `json:",omitempty"`
	ID, Phase, SessionID, WorkspaceID, WaitingFor, Status, Error string
	Revision                                                     int64
	AccountLabel                                                 string
	AbsentSkills, AbsentMCPServers                               []string
}
type Answer struct {
	Part          *Part
	path, body    string
	Limit         int64
	Prepared      *worktree.SubagentPreparation
	State         *State
	Changes       []State
	Refusal, Name string
}
type Check struct {
	WorkspaceID, ProfileID, AccountLabel string
	AbsentSkills, AbsentMCPServers       []string
	Setup                                bool
	Limit                                int
}
type Checker func(context.Context, *Admission, string) (Check, error)

func (a *Admission) digest() (string, error) {
	identity := *a
	identity.Grant = Grant{
		SessionID:   a.Grant.SessionID,
		WorkspaceID: a.Grant.WorkspaceID,
		ProfileID:   a.Grant.ProfileID,
		Agent:       a.Grant.Agent,
		Depth:       a.Grant.Depth,
	}
	raw, err := json.Marshal(&identity, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	return digest(raw), nil
}
func digest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func encode(v any) (string, error) {
	b, err := json.Marshal(v, json.Deterministic(true))
	return string(b), err
}
func decode(s string, v any) error {
	if s == "" {
		return nil
	}
	return json.Unmarshal([]byte(s), v, json.RejectUnknownMembers(true))
}
func timestamp(now time.Time) string { return store.FormatTimestamp(now) }

type Journals interface {
	DelegationInputsToRelease(context.Context) ([]store.SourceDelegation, error)
	ExpiredTargetDelegations(context.Context, time.Time) ([]store.TargetDelegation, error)
	ReserveRemoteSubagent(
		context.Context,
		*store.SessionSubagent,
		*store.SourceDelegation,
	) (store.SessionSubagent, bool, error)
	AttachedDelegation(context.Context, string) (store.SourceDelegation, error)
	SourceDelegation(context.Context, string) (store.SourceDelegation, error)
	SourceDelegations(context.Context) ([]store.SourceDelegation, error)
	SaveSourceDelegation(
		context.Context,
		*store.SourceDelegation,
		*store.SourceDelegation,
		func(*store.SessionSubagent) error,
	) error
	TargetDelegation(context.Context, string, string) (store.TargetDelegation, error)
	TouchTargetDelegation(context.Context, string, string, string) error
	TargetDelegations(context.Context) ([]store.TargetDelegation, error)
	InsertTargetDelegation(context.Context, *store.TargetDelegation) error
	CancelSilentTargetDelegation(context.Context, *store.TargetDelegation, *store.TargetDelegation) error
	SaveTargetDelegation(context.Context, *store.TargetDelegation, *store.TargetDelegation) error
	PruneSourceDelegations(context.Context, time.Time) error
	DeleteExpiredTargetDelegation(context.Context, *store.TargetDelegation) error
}
