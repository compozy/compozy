package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

type MoveSessionSummary struct {
	PermissionMode   config.PermissionMode         `json:"permission_mode,omitempty"`
	Title            string                        `json:"title"`
	AgentName        string                        `json:"agent_name"`
	Folder           string                        `json:"folder,omitempty"`
	PermissionPolicy store.SessionPermissionPolicy `json:"permission_policy"`
	Runtime          MoveRuntime                   `json:"runtime"`
}

type MoveSourceInspection struct {
	ChainRoot                MoveIdentity
	Session                  MoveSessionSummary
	RepositoryKey, OriginURL string
	Checkout                 worktree.Worktree
	Git                      worktree.MoveEstimate
	Ignored                  *worktree.IgnoredMoveInventory
	Writers                  []MoveWriter
	Monitors                 []MoveMonitor
	Request                  *store.SessionMoveRequest
}

type moveSourceSnapshot struct {
	AccountID                string
	Session                  MoveSessionSummary
	RepositoryKey, OriginURL string
	Checkout                 worktree.Worktree
	WasActive                bool
	ProviderStopRequested    bool
	AbortSettled             bool `json:"abort_settled,omitempty"`
	SnapshotRefsDropped      bool `json:"snapshot_refs_dropped,omitempty"`
	Capture                  worktree.MoveCapture
	Attempts                 []moveExport
}

type moveWriters struct {
	Current          []MoveWriter
	Confirmed        []MoveWriter
	Stopped          []MoveWriter
	AcceptedRevision int64 `json:",omitzero"`
}

func (s *MoveService) Inspect(ctx context.Context, id, requestID string) (MoveSourceInspection, error) {
	// A preview only reads the source. Share admission with normal operations,
	// including child prompts. Admit takes exclusive ownership and inspects again.
	ctx, release, err := s.manager.admitMove(ctx, id, false, false)
	if err != nil {
		return MoveSourceInspection{}, err
	}
	defer release()
	var request *store.SessionMoveRequest
	if requestID != "" {
		row, err := s.pendingMoveRequest(ctx, id, requestID)
		if err != nil {
			return MoveSourceInspection{}, err
		}
		request = &row
	}
	inspection, _, err := s.inspect(ctx, id, nil)
	inspection.Request = request
	return inspection, err
}

func (s *MoveService) inspect(ctx context.Context, id string, known []string) (MoveSourceInspection, *Info, error) {
	info, err := s.manager.Status(ctx, id)
	if err != nil {
		return MoveSourceInspection{}, nil, err
	}
	if info.ComputerMove != nil {
		if err := checkMoveOperation(info.ComputerMove, moveWrite); err != nil {
			return MoveSourceInspection{}, nil, err
		}
	}
	if err := s.checkSourceEligibility(ctx, info); err != nil {
		return MoveSourceInspection{}, nil, err
	}
	if err := s.checkMoveSourceQueue(ctx, info.ID); err != nil {
		return MoveSourceInspection{}, nil, err
	}
	path, err := s.env.SourceWorkspace(ctx, info)
	if err != nil {
		return MoveSourceInspection{}, nil, err
	}
	checkout := worktree.Worktree{Path: path, WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID}
	if info.WorktreeID != "" {
		bound, err := s.worktrees.Get(ctx, info.WorkspaceID, info.WorktreeID)
		if err != nil {
			return MoveSourceInspection{}, nil, err
		}
		checkout = *bound
	}
	estimate, err := s.worktrees.EstimateMove(ctx, checkout, s.options.MaxBundleBytes, known)
	if err != nil {
		return MoveSourceInspection{}, nil, err
	}
	origin, err := s.worktrees.MoveOrigin(ctx, checkout.Path)
	if err != nil {
		return MoveSourceInspection{}, nil, err
	}
	repository, err := worktree.NormalizeRepoKey(origin)
	if err != nil {
		return MoveSourceInspection{}, nil, err
	}
	origin, err = worktree.PublicMoveOrigin(origin)
	if err != nil {
		return MoveSourceInspection{}, nil, err
	}
	ignored, err := s.worktrees.CountMoveIgnored(ctx, checkout, s.options.IgnoredRegenerable)
	if err != nil {
		return MoveSourceInspection{}, nil, err
	}
	writers, err := s.env.ListWriters(ctx, info)
	if err != nil {
		return MoveSourceInspection{}, nil, err
	}
	var monitors []MoveMonitor
	if s.env.ListMonitors != nil {
		monitors, err = s.env.ListMonitors(ctx, info.ID)
		if err != nil {
			return MoveSourceInspection{}, nil, err
		}
	}
	session, err := s.manager.moveSessionSummary(ctx, info, path)
	if err != nil {
		return MoveSourceInspection{}, nil, err
	}
	return MoveSourceInspection{
		ChainRoot:     moveInspectionChainRoot(info),
		Session:       session,
		RepositoryKey: repository,
		OriginURL:     origin,
		Checkout:      checkout,
		Git:           estimate,
		Ignored:       ignored,
		Writers:       writers,
		Monitors:      monitors,
	}, info, nil
}

func (s *MoveService) checkMoveSourceQueue(ctx context.Context, id string) error {
	if queue, ok := s.journal.(interface {
		HasUserQueueEntriesForMove(context.Context, string) (bool, error)
	}); ok {
		queued, err := queue.HasUserQueueEntriesForMove(ctx, id)
		if err != nil {
			return err
		}
		if queued {
			return moveError("move_queued_input")
		}
	}
	return nil
}

func (m *Manager) moveSessionSummary(
	ctx context.Context,
	info *Info,
	workspaceRoot string,
) (MoveSessionSummary, error) {
	folder, err := m.moveFolderName(ctx, info)
	if err != nil {
		return MoveSessionSummary{}, err
	}
	policy, err := sourceMovePermissionPolicy(ctx, info, workspaceRoot)
	if err != nil {
		return MoveSessionSummary{}, err
	}
	return MoveSessionSummary{
		Title:            info.Name,
		AgentName:        info.AgentName,
		Folder:           folder,
		PermissionPolicy: policy,
		PermissionMode:   config.PermissionMode(info.EffectivePermissions),
		Runtime: MoveRuntime{
			Provider:        info.Provider,
			Model:           info.Model,
			ReasoningEffort: info.ReasoningEffort,
			Speed:           info.Speed,
		},
	}, nil
}

func (s *MoveService) checkSourceEligibility(ctx context.Context, info *Info) error {
	if info.Type != SessionTypeUser || info.ArchivedAt != nil || info.ReplacedBySessionID != "" ||
		info.InstanceID != "" || info.StopVerificationFailed ||
		(info.InitiatorKind != "" && info.InitiatorKind != string(workspaceaccess.ActorHuman)) ||
		store.HierarchyParentSessionID(info.Lineage) != "" ||
		(info.State != StateActive && info.State != StateStopped) {
		return moveError("move_not_eligible")
	}
	if journal, ok := s.journal.(interface {
		CredentialMoveBusy(context.Context, string) (bool, error)
	}); ok {
		busy, err := journal.CredentialMoveBusy(ctx, info.ID)
		if err != nil {
			return err
		}
		if busy {
			return moveError("move_session_busy_interaction")
		}
	}
	if info.PendingCredentialCount > 0 || info.PendingPermissionCount > 0 || info.PendingClarifyCount > 0 ||
		info.PendingPermission ||
		len(info.PendingInteractions) > 0 {
		return moveError("move_session_busy_interaction")
	}
	stopped, err := s.checkMoveDescendants(ctx, info)
	if err != nil {
		return err
	}
	goal, err := s.env.HasActiveGoal(ctx, info)
	if err != nil {
		return err
	}
	if goal {
		return moveError("move_goal_active")
	}
	active, err := s.env.HasActiveExecution(ctx, info.ID)
	if err != nil {
		return err
	}
	if active {
		return moveError("move_task_claim")
	}
	return s.checkMoveCheckoutExclusive(ctx, info, stopped)
}

func (s *MoveService) checkMoveCheckoutExclusive(
	ctx context.Context, info *Info, stopped map[string]bool,
) error {
	if info.WorktreeID == "" {
		return nil
	}
	bound, err := s.manager.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		WorkspaceID: info.WorkspaceID, WorktreeID: info.WorktreeID, Archive: store.SessionArchiveExclude,
		// Read past the source and all stopped helpers to catch an unrelated binding.
		ReadScope: store.ReadScope{AllProfiles: true}, Limit: len(stopped) + 2,
	})
	if err != nil {
		return err
	}
	for i := range bound {
		if bound[i].ID == info.ID {
			continue
		}
		if !stopped[bound[i].ID] || bound[i].State != string(StateStopped) || bound[i].StopVerificationFailed {
			return moveError("move_worktree_shared")
		}
	}
	return nil
}

func (s *MoveService) checkMoveDescendants(ctx context.Context, info *Info) (map[string]bool, error) {
	tree, ok := s.manager.sessionCatalog.(store.SessionTreeStore)
	if !ok {
		return nil, errors.New("session: move requires session hierarchy")
	}
	descendants, err := tree.ListSessionDescendants(ctx, info.WorkspaceID, info.ID)
	if err != nil {
		return nil, err
	}
	stopped := make(map[string]bool)
	for i := range descendants {
		child := &descendants[i]
		if child.ArchivedAt != nil {
			continue
		}
		if child.State != string(StateStopped) || child.StopVerificationFailed ||
			(child.Lineage != nil && child.Lineage.Kind == store.LineageKindSide) {
			return nil, moveError("move_live_descendants")
		}
		// Cleanup still keeps the checkout while the stopped child has a binding.
		if child.SessionType == string(SessionTypeSpawned) && child.WorktreeID == info.WorktreeID {
			stopped[child.ID] = true
		}
	}
	return stopped, nil
}

func (s *MoveService) Admit(ctx context.Context, in MoveAdmitInput) (store.SessionMove, error) {
	if err := validateMoveAdmission(in); err != nil {
		return store.SessionMove{}, err
	}
	admitted, fingerprint, err := moveJSON(in.Admission)
	if err != nil {
		return store.SessionMove{}, err
	}
	s.keyRetirement.RLock()
	defer s.keyRetirement.RUnlock()
	ctx, release, err := s.manager.lockMoveAdmission(ctx, in.Source.SessionID, false)
	if err != nil {
		return store.SessionMove{}, err
	}
	defer release()
	row, found, err := s.journal.SessionMove(ctx, in.MoveID)
	if err != nil {
		return store.SessionMove{}, err
	}
	if found {
		if row.Role != store.MoveRoleSource || row.SourceSessionID != in.Source.SessionID ||
			row.SourceComputerID != in.Source.ComputerID ||
			row.RequestFingerprint != fingerprint {
			return store.SessionMove{}, ErrMoveConflict
		}
		err := s.touchMoveController(ctx, &row, in.ControllerID)
		return row, err
	}
	row, err = s.newSourceMove(ctx, &in, admitted, fingerprint)
	if err != nil {
		return store.SessionMove{}, err
	}
	if err := s.insertAdmittedMove(ctx, &row, in.Admission.RequestID); err != nil {
		return store.SessionMove{}, err
	}
	s.manager.publishMoveTransition(ctx, &row, events.SessionMoveRequested)
	if in.Admission.RequestID != "" {
		if updated, err := s.manager.Status(ctx, row.SessionID); err == nil {
			s.manager.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, updated))
		}
	}
	if row.Phase == store.MoveFreezing {
		s.scheduleFreeze(row.MoveID)
	}
	return row, nil
}

func (s *MoveService) newSourceMove(
	ctx context.Context, in *MoveAdmitInput, admitted []byte, fingerprint string,
) (store.SessionMove, error) {
	if in.Admission.RequestID != "" {
		if _, err := s.pendingMoveRequest(ctx, in.Source.SessionID, in.Admission.RequestID); err != nil {
			return store.SessionMove{}, err
		}
	}
	inspection, info, err := s.inspect(ctx, in.Source.SessionID, in.Admission.KnownCommits)
	if err != nil {
		return store.SessionMove{}, err
	}
	busy, err := s.moveInputBusy(ctx, info)
	if err != nil {
		return store.SessionMove{}, err
	}
	if err := checkMoveAdmissionInspection(&inspection, &in.Admission); err != nil {
		return store.SessionMove{}, err
	}
	kid, err := s.env.SourceKeyID(ctx, in.Source, in.AccountID)
	if err != nil {
		return store.SessionMove{}, err
	}
	now := s.manager.now()
	row := store.SessionMove{
		MoveID:              in.MoveID,
		Role:                store.MoveRoleSource,
		SessionID:           info.ID,
		WorkspaceID:         info.WorkspaceID,
		ProfileID:           info.ProfileID,
		Protocol:            in.Admission.Protocol,
		Phase:               store.MoveFreezing,
		PhaseEnteredAt:      now,
		DeadlineAt:          now.Add(s.options.PhaseTimeout),
		CreatedAt:           now,
		UpdatedAt:           now,
		Generation:          1,
		WritersRevision:     1,
		SetupAllowanceMS:    in.Admission.SetupAllowanceMS,
		AdmittedJSON:        string(admitted),
		RequestFingerprint:  fingerprint,
		ChainRootComputerID: in.Source.ComputerID,
		ChainRootSessionID:  info.ID,
		SourceComputerID:    in.Source.ComputerID,
		SourceComputerName:  in.Source.Name,
		SourceSessionID:     info.ID,
		TargetComputerID:    in.Admission.Target.ComputerID,
		TargetComputerName:  in.Admission.Target.Name,
		SourceSigningKID:    kid,
	}
	if busy {
		row.Phase, row.PendingReason, row.DeadlineAt = store.MovePending, movePendingTurn, time.Time{}
	}
	if err := s.manager.inheritMoveChain(info, &row); err != nil {
		return store.SessionMove{}, err
	}
	setMoveController(&row, in.ControllerID, now)
	if in.Grant.Local {
		row.GrantJSON = moveLocalComputerJSON
	} else if row.GrantJSON, err = moveJSONText(in.Grant); err != nil {
		return store.SessionMove{}, err
	}
	snapshot := moveSourceSnapshot{
		AccountID: in.AccountID, Session: inspection.Session, RepositoryKey: inspection.RepositoryKey,
		OriginURL: inspection.OriginURL, Checkout: inspection.Checkout, WasActive: info.State == StateActive,
	}
	row.SnapshotJSON, err = moveJSONText(snapshot)
	if err != nil {
		return store.SessionMove{}, err
	}
	row.WritersJSON, err = moveJSONText(moveWriters{Confirmed: in.Admission.ConfirmedWriters})
	if err != nil {
		return store.SessionMove{}, err
	}
	return row, nil
}

func (m *Manager) inheritMoveChain(info *Info, row *store.SessionMove) error {
	if previous := info.ComputerMove; previous != nil && previous.Role == store.MoveRoleTarget &&
		previous.Phase == store.MoveActive {
		row.Generation = previous.Generation + 1
		row.ChainRootComputerID, row.ChainRootSessionID = previous.ChainRootComputerID, previous.ChainRootSessionID
	} else if info.Lineage != nil &&
		info.Lineage.Kind == store.LineageKindMove {
		previous, err := m.readMovedTranscript(info.ID)
		if err != nil {
			return err
		}
		row.Generation = previous.Generation + 1
		row.ChainRootComputerID, row.ChainRootSessionID = previous.ChainRoot.ComputerID, previous.ChainRoot.SessionID
	}
	return nil
}

func validateMoveAdmission(in MoveAdmitInput) error {
	if !validMoveID(in.MoveID) || in.AccountID == "" || in.Source.ComputerID == "" || in.Source.SessionID == "" ||
		in.Admission.Target.ComputerID == "" || in.Admission.Target.ProfileID == "" ||
		in.Admission.Target.WorkspaceID == "" ||
		in.Admission.TargetBranch == "" || in.Admission.SetupAllowanceMS < 0 ||
		in.Admission.SetupAllowanceMS > (1<<63-1)/1_000_000/2 {
		return moveError("move_not_eligible")
	}
	if _, err := remoteproto.MoveProtocol(in.Admission.Protocol); err != nil {
		return err
	}
	if in.Source.ComputerID == in.Admission.Target.ComputerID {
		return moveError("move_same_computer")
	}
	return validateMoveGrant(in.Grant, in.AccountID)
}

func decodeMoveSource(row *store.SessionMove) (moveSourceSnapshot, MoveAdmission, error) {
	var snapshot moveSourceSnapshot
	var admission MoveAdmission
	if err := json.Unmarshal([]byte(row.SnapshotJSON), &snapshot); err != nil {
		return snapshot, admission, err
	}
	err := json.Unmarshal([]byte(row.AdmittedJSON), &admission)
	return snapshot, admission, err
}

func (s *MoveService) moveDirectory(row *store.SessionMove) string {
	return filepath.Join(s.manager.homePaths.SessionsDir, row.SessionID, "moves", row.MoveID)
}

func (m *Manager) moveFolderName(ctx context.Context, info *Info) (string, error) {
	id, err := m.SessionFolderID(ctx, info.ID)
	if err != nil || id == "" {
		return "", err
	}
	folders, err := m.ListSessionFolders(
		ctx,
		store.SessionLayoutScope{ProfileID: info.ProfileID, WorkspaceID: info.WorkspaceID},
	)
	if err != nil {
		return "", err
	}
	for _, folder := range folders {
		if folder.ID == id {
			return folder.Name, nil
		}
	}
	return "", nil
}

func moveInspectionChainRoot(info *Info) MoveIdentity {
	if previous := info.ComputerMove; previous != nil {
		return MoveIdentity{
			ComputerID: previous.ChainRootComputerID,
			SessionID:  previous.ChainRootSessionID,
		}
	}
	return MoveIdentity{}
}
