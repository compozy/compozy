package terminal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/credential"
)

type RelaunchAuthority struct {
	Agent   string
	Policy  string
	Allowed bool
}

type RelaunchPolicy func(context.Context, RunRef, string) (RelaunchAuthority, error)

func WithRelaunchPolicy(resolve RelaunchPolicy) Option {
	return func(m *Service) error { m.relaunchPolicy = resolve; return nil }
}

// A recovered owner identifies a session but cannot act for a prompt.
func (a Actor) IsRelaunch() bool { return a.relaunch }

func (m *Service) authority(ctx context.Context, req ExecRequest) (RelaunchAuthority, error) {
	var ref RunRef
	var owner string
	if req.previous != nil {
		ref, owner = req.previous.RunRef, req.previous.SessionID
		if req.previous.OwnerKind == remoteOwnerKind {
			return RelaunchAuthority{}, ErrApprovalRequired
		}
	} else {
		ref.WorkspaceID, ref.ProfileID = req.WS, req.Actor.ProfileID
		owner = req.Actor.SessionID
		if req.Actor.Kind == ActorKindRemoteAgent {
			return RelaunchAuthority{}, ErrApprovalRequired
		}
	}
	if owner == "" {
		return RelaunchAuthority{Allowed: true}, nil
	}
	if m.relaunchPolicy == nil {
		return RelaunchAuthority{}, ErrApprovalRequired
	}
	return m.relaunchPolicy(ctx, ref, owner)
}

func restartApprovalDigest(req ExecRequest, authority RelaunchAuthority, settings Settings) (string, error) {
	value, err := json.Marshal(struct {
		Scope, Profile, Cwd, Worktree string
		Argv                          []string
		Env                           map[string]string `json:",omitempty"`
		Credentials                   []credential.FieldBinding
		Ready                         *ReadyCheck
		Visible                       bool
		Authority                     RelaunchAuthority
		Inspection                    [][]string
	}{req.WS, req.Actor.ProfileID, req.Cwd, req.Worktree, append([]string{strings.TrimSpace(req.Command)}, req.Args...),
		req.Env, req.Credentials, req.Ready, req.Visible, authority, settings.Inspection})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:]), nil
}

func (m *Service) authorizeRelaunch(
	ctx context.Context, req *ExecRequest, owner Actor, settings Settings, roots []string,
) error {
	operator := req.operatorCredentialRun()
	if !req.Restartable && !operator {
		return nil
	}
	authority, err := m.authority(ctx, *req)
	if err != nil {
		if operator {
			return credentialOwnerError(err)
		}
		return err
	}
	digest, err := restartApprovalDigest(*req, authority, settings)
	if err != nil {
		return err
	}
	req.approvedDigest = digest
	if !req.automatic && !operator {
		return nil
	}
	if req.automatic && !settings.Relaunch {
		return unavailableRun(disabledRestartReason)
	}
	if req.previous == nil || req.previous.OwnerKind == sessionOwnerKind && owner.ID != authority.Agent {
		return ErrPolicyDenied
	}
	classification := ClassifyExec(*req, roots, settings.Inspection)
	if classification.Verdict == CommandVerdictDenied {
		return ErrPolicyDenied
	}
	needsApproval := authority.needsApproval(classification) && digest != req.previous.ApprovedDigest
	if operator {
		return m.authorizeCredentialRun(ctx, req, authority, classification, needsApproval)
	}
	if needsApproval {
		return ErrApprovalRequired
	}
	if classification.Reason == ApprovalInspection {
		req.Approval = ApprovalInspection
	} else if req.Actor.IsAgent() {
		req.Approval = approvalOnce
	}
	return nil
}

func (a RelaunchAuthority) needsApproval(classification CommandClassification) bool {
	return !a.Allowed || classification.Reason == commandReasonIrreversible ||
		classification.Reason == commandReasonUnclassifiable
}
