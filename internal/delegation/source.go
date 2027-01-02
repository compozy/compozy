package delegation

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	admitting = "admitting"
	sending   = "sending"
	returning = "returning"
	unknown   = "unknown"
	removed   = "removed"
	offline   = "offline"
	connected = "connected"
	confirmed = "confirmed"
)

type Sender interface {
	Send(context.Context, string, string, *Call, string) (Answer, error)
}
type ParentReader interface {
	StoredStatus(context.Context, string) (*session.Info, error)
	EffectiveMCPAuthority(context.Context, string) (store.SessionPermissionPolicy, error)
}
type Probe func(context.Context, *Grant, *Request, *computers.PlacementDecision, string, func(string) bool) error

type Source struct {
	Probe       Probe
	DB          Journals
	Client      Sender
	Roster      session.RemoteRoster
	Parents     ParentReader
	Reach       func(context.Context, *session.Info, string) bool
	Trees       *worktree.Service
	Slots       Slots
	Home        string
	BundleLimit int64
	Now         func() time.Time
	locks       locks
	starts      locks
	workers     sync.Map
	transfers   sync.Map
	retry       retries
}

var _ session.RemoteDelegator = (*Source)(nil)

type sourceRequest struct {
	CreatedAt          string
	Wire               Request
	Checkout, PackPath string
	ProjectRoot        string
	Local              session.SubagentCaller
	Choice             computers.PlacementDecision
	Dirty              int
}

type attempt struct {
	Computer, Reason string
	Pending          bool
}
type transfer struct {
	Released   bool
	Unanswered int
	Decision   computers.PlacementDecision
	Prepared   *worktree.SubagentPreparation
	Bundle     worktree.GitBundle
	Files      Part
}
type sendEntry struct {
	contact  string
	row      store.SourceDelegation
	req      sourceRequest
	grant    Grant
	transfer transfer
	attempts []attempt
}

// NewRemoteTarget keeps the placement package outside the session dependency graph.
func NewRemoteTarget(
	decision computers.PlacementDecision,
	profile, branch string,
	named bool,
) (*session.RemoteTarget, error) {
	raw, err := encode(&decision)
	if err != nil {
		return nil, err
	}
	return &session.RemoteTarget{DecisionJSON: raw, Profile: profile, Branch: branch, Named: named}, nil
}

func (s *Source) Plan(
	ctx context.Context, row *store.SessionSubagent, to *session.RemoteTarget,
) (session.DelegationPlan, error) {
	var d computers.PlacementDecision
	if err := decode(to.DecisionJSON, &d); err != nil {
		return session.DelegationPlan{}, err
	}
	id := string(d.Chosen.ComputerID)
	if to.Named && id == "" || d.Chosen.ComputerID == computers.LocalID {
		return session.DelegationPlan{}, errInvalid
	}
	g, parent, err := s.admissionGrant(ctx, row, &to.Request, id, d.Chosen.Name)
	if err != nil {
		return constrainedPlan(row, to, d.Chosen.Name, err)
	}
	delegationID := "del-" + rand.Text()
	fixed, err := s.snapshot(ctx, row, parent, to, d, delegationID)
	if ctx.Err() != nil {
		return session.DelegationPlan{}, ctx.Err()
	}
	if err != nil {
		return constrainedPlan(row, to, d.Chosen.Name, err)
	}
	if s.Probe == nil {
		return session.DelegationPlan{}, NotReady(d.Chosen.Name, string(computers.NoAnswer))
	}
	if err := s.Probe(ctx, &g, &fixed.Wire, &fixed.Choice, fixed.ProjectRoot, to.Reach); err != nil {
		return session.DelegationPlan{}, err
	}
	return s.planChoice(row, &fixed, &g, delegationID)
}

var errLocalOnly = errors.New("delegation: the parent or project requires local execution")

func constrainedPlan(
	row *store.SessionSubagent,
	to *session.RemoteTarget,
	name string,
	cause error,
) (session.DelegationPlan, error) {
	refusal, _ := errors.AsType[*Refusal](cause)
	remote := refusal != nil && refusal.Code == notTransitive
	p, err := LocalConstraint(&to.Request, name, remote, false, errors.Is(cause, errLocalOnly), cause)
	if err != nil {
		return session.DelegationPlan{}, err
	}
	row.PlacementJSON, err = encode(&p)
	return session.DelegationPlan{}, err
}

func (s *Source) planChoice(
	row *store.SessionSubagent,
	fixed *sourceRequest,
	g *Grant,
	id string,
) (session.DelegationPlan, error) {
	d := &fixed.Choice
	if d.Chosen.ComputerID == computers.LocalID && d.Chosen.State == computers.Available {
		slot, err := s.Slots.ReserveSlot(
			session.SlotRequest{Owner: string(computers.LocalID), RequestID: id},
			d.Chosen.Limit,
		)
		if err == nil {
			plan := session.DelegationPlan{Slot: slot, Limit: d.Chosen.Limit, BaseRef: fixed.Wire.Head,
				Release: func() error { return s.Slots.ReleaseSlot(slot.Owner, slot.ID) }}
			if err := place(row, fixed, d); err != nil {
				return session.DelegationPlan{}, errors.Join(err, plan.Release())
			}
			return plan, nil
		}
		if !errors.Is(err, session.ErrAutomaticLimit) {
			return session.DelegationPlan{}, err
		}
		*d, err = computers.RetryPlacement(*d, computers.AutomaticLimitReached)
		if err != nil {
			return session.DelegationPlan{}, err
		}
	}
	if d.Chosen.ComputerID == computers.LocalID {
		return session.DelegationPlan{BaseRef: fixed.Wire.Head}, place(row, fixed, d)
	}
	return session.DelegationPlan{
		BaseRef: fixed.Wire.Head,
		Reserve: func(ctx context.Context, limits *session.SubagentPermissionNarrowing) (store.SessionSubagent, bool, error) {
			// The source hook can reduce the grant after selection and before the journal owns it.
			if err := g.restrict(&session.SubagentRequest{Narrowing: limits}); err != nil {
				return store.SessionSubagent{}, false, err
			}
			return s.reserve(ctx, row, fixed, g, id)
		},
	}, nil
}

func (s *Source) admissionGrant(
	ctx context.Context,
	row *store.SessionSubagent,
	req *session.SubagentRequest,
	id, name string,
) (Grant, *session.Info, error) {
	constraint, err := LocalConstraint(req, name, false, false, false, nil)
	if err != nil {
		return Grant{}, nil, err
	}
	if constraint.Reason != "" {
		return Grant{}, nil, errLocalOnly
	}
	g, parent, err := s.parentGrant(ctx, row.ParentSessionID)
	if errors.Is(err, errDenied) && id != "" {
		return Grant{}, nil, NotReady(name, notPermitted)
	}
	if err != nil {
		return Grant{}, nil, err
	}
	if parent.WorkspaceID != row.WorkspaceID || req.Caller.SessionID != parent.ID ||
		id != "" && !s.Reach(ctx, parent, id) {
		return Grant{}, nil, NotReady(name, notPermitted)
	}
	if err := g.restrict(req); err != nil {
		return Grant{}, nil, NotReady(name, notPermitted)
	}
	return g, parent, nil
}

func (s *Source) reserve(
	ctx context.Context,
	row *store.SessionSubagent,
	fixed *sourceRequest,
	g *Grant,
	delegationID string,
) (store.SessionSubagent, bool, error) {
	now := timestamp(s.Now())
	journal := store.SourceDelegation{
		DelegationID:  delegationID,
		SubagentID:    row.ID,
		Attached:      1,
		ComputerID:    string(fixed.Choice.Chosen.ComputerID),
		Phase:         admitting,
		LastContactAt: now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	var err error
	journal.RequestJSON, err = encode(fixed)
	if err != nil {
		return store.SessionSubagent{}, false, err
	}
	journal.GrantJSON, err = encode(g)
	if err != nil {
		return store.SessionSubagent{}, false, err
	}
	row.FileReturnJSON = ""
	if err := place(row, fixed, &fixed.Choice); err != nil {
		return store.SessionSubagent{}, false, err
	}
	unlock, err := s.locks.acquire(ctx, delegationID)
	if err != nil {
		return store.SessionSubagent{}, false, err
	}
	defer unlock()
	if err := s.trackInputPin(delegationID, fixed.ProjectRoot); err != nil {
		return store.SessionSubagent{}, false, err
	}
	var saved store.SessionSubagent
	var created bool
	err = s.Trees.PinSubagentCommit(ctx, fixed.ProjectRoot, delegationID, fixed.Wire.Head)
	if err == nil {
		saved, created, err = s.DB.ReserveRemoteSubagent(ctx, row, &journal)
	}
	if !created || err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		err = errors.Join(err, s.reconcileInputPin(cleanup, delegationID))
	}
	return saved, created, err
}

func (s *Source) snapshot(
	ctx context.Context,
	row *store.SessionSubagent,
	p *session.Info,
	to *session.RemoteTarget,
	d computers.PlacementDecision,
	delegationID string,
) (sourceRequest, error) {
	ws, err := s.Trees.DelegationWorkspace(ctx, p.WorkspaceID, p.ProfileID)
	if err != nil {
		return sourceRequest{}, err
	}
	if len(ws.AdditionalDirs) > 0 {
		return sourceRequest{}, errLocalOnly
	}
	var pack worktree.FilePack
	if err := decode(row.FilesJSON, &pack); err != nil {
		return sourceRequest{}, err
	}
	input, err := s.Trees.ResolvePackInput(
		ctx,
		p.WorkspaceID,
		p.ProfileID,
		p.WorktreeID,
		p.Workspace,
		cmp.Or(pack.Commit, to.Request.BaseRef, "HEAD"),
	)
	if err != nil {
		return sourceRequest{}, err
	}
	// Workspace, pack and base resolution above are required locally too.
	// The extra history and status checks below apply only to export.
	git, err := s.Trees.InspectSubagentSource(ctx, input.CheckoutRoot, input.Commit)
	if err != nil {
		if errors.Is(err, worktree.ErrRefInvalid) {
			return sourceRequest{}, err
		}
		return sourceRequest{}, errors.Join(errCheckoutLocal, err)
	}
	key, err := s.Trees.RepositoryKey(ctx, input.CheckoutRoot)
	if err := originConstraint(key, err); err != nil {
		return sourceRequest{}, err
	}
	if pack.Commit != "" && pack.Commit != git.Head {
		return sourceRequest{}, NotReady(d.Chosen.Name, "local_checkout_state")
	}
	fixed := sourceRequest{CreatedAt: timestamp(row.CreatedAt),
		Checkout:    input.CheckoutRoot,
		ProjectRoot: ws.Root,
		PackPath:    pack.Path,
		Local:       to.Request.Caller,
		Choice:      d,
		Dirty:       git.UncommittedFiles,
	}
	pack.Path = ""
	pack.Commit = git.Head
	fixed.Wire = Request{
		RepositoryKey: key,
		Profile:       to.Profile,
		Runtime:       to.Request.Target,
		Title:         row.Title,
		Role:          row.Role,
		TaskChars:     row.TaskChars,
		Task:          to.Prompt,
		Branch: cmp.Or(
			to.Branch,
			worktree.RunBranchName(ws.Worktrees.RunBranchNamespace, row.Title, delegationID),
		),
		Head:          git.Head,
		Pack:          pack,
		Candidates:    git.Candidates,
		ProjectSkills: to.ProjectSkills,
		Choice:        Automatic,
	}
	if to.Named {
		fixed.Wire.Choice = Named
	}
	return fixed, nil
}

func (s *Source) parentGrant(ctx context.Context, parent string) (Grant, *session.Info, error) {
	p, err := s.Parents.StoredStatus(ctx, parent)
	if err != nil {
		return Grant{}, nil, err
	}
	if p == nil || p.State != session.StateActive || p.ID != parent {
		return Grant{}, nil, session.ErrSubagentParentNotActive
	}
	remote, err := session.InRemoteSubagentTree(ctx, p, s.Parents.StoredStatus)
	if err != nil {
		return Grant{}, nil, err
	}
	if remote {
		return Grant{}, nil, &Refusal{Code: notTransitive}
	}
	if p.Type == session.SessionTypeTriage {
		return Grant{}, nil, errLocalOnly
	}
	if s.Reach == nil {
		return Grant{}, nil, errDenied
	}
	policy, err := s.Parents.EffectiveMCPAuthority(session.WithMCPAuthoritySession(ctx, p), parent)
	if err != nil {
		return Grant{}, nil, err
	}
	if policy.ConfinedToPaths() {
		return Grant{}, nil, errLocalOnly
	}
	depth := store.NormalizeSessionLineage(p.ID, p.Lineage).SpawnDepth + 1
	g := Grant{
		SessionID: p.ID, WorkspaceID: p.WorkspaceID, ProfileID: p.ProfileID,
		Title: p.Name, Agent: p.AgentName, Depth: depth,
		Level: config.PermissionMode(p.EffectivePermissions), Approvals: remoteproto.CallerApprovalsAny,
		Tools: Bound{store.PermissionInherit, policy.Tools}, Skills: Bound{store.PermissionInherit, policy.Skills},
		MCPServers: Bound{store.PermissionInherit, policy.MCPServers}}
	if p.InstanceID != "" {
		g.Approvals = remoteproto.CallerApprovalsNone
		if p.EffectiveSessionApproval == "workspace" {
			g.Approvals = remoteproto.CallerApprovalsOnce
		}
	}
	if !g.valid() {
		return Grant{}, nil, errDenied
	}
	return g, p, nil
}

func (g *Grant) restrict(req *session.SubagentRequest) error {
	if level := req.PermissionMode; level != "" && level != "inherit" {
		if level.Rank() < 0 || level.Rank() > g.Level.Rank() {
			return errDenied
		}
		g.Level = level
	}
	n := req.Narrowing
	if n == nil {
		return nil
	}
	if n.WorkspacePaths != nil {
		return errDenied
	}
	for b, names := range map[*Bound][]string{&g.Tools: n.Tools, &g.Skills: n.Skills, &g.MCPServers: n.MCPServers} {
		if names == nil {
			continue
		}
		for _, name := range names {
			if !slices.Contains(b.Names, name) {
				return errDenied
			}
		}
		b.Mode = store.PermissionList
		b.Names = slices.Clone(names)
	}
	return nil
}

func (s *Source) Owns(ctx context.Context, id string) (bool, error) {
	row, err := s.DB.AttachedDelegation(ctx, id)
	if errors.Is(err, store.ErrDelegationNotFound) {
		return false, nil
	}
	return row.Attached == 1 && row.Phase != closed, err
}

func loadSend(row store.SourceDelegation) (*sendEntry, error) {
	e := &sendEntry{row: row}
	err := errors.Join(
		decode(row.RequestJSON, &e.req),
		decode(row.GrantJSON, &e.grant),
		decode(row.BundleJSON, &e.transfer),
		decode(row.AttemptsJSON, &e.attempts),
	)
	if e.transfer.Decision.Chosen.ComputerID == "" {
		e.transfer.Decision = e.req.Choice
	}
	return e, err
}
