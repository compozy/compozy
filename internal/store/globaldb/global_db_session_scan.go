package globaldb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

type sessionInfoRow struct {
	interruption                        sql.NullString
	annotation                          sessionAnnotationColumns
	annotationIntent                    sql.NullString
	session                             store.SessionInfo
	name                                sql.NullString
	worktreeID                          sql.NullString
	acpOptionsJSON                      string
	speedResolutionJSON                 string
	runtimeRecoveryJSON                 string
	selectedProvider                    string
	selectedModel                       string
	selectedReasoning                   string
	selectedSpeed                       string
	selectedACPOptionsJSON              string
	sessionType                         string
	parentSessionID                     sql.NullString
	rootSessionID                       sql.NullString
	spawnDepth                          int
	spawnRole                           sql.NullString
	ttlExpiresAt                        sql.NullString
	autoStopOnParent                    bool
	notifyCreator                       bool
	spawnBudgetJSON                     string
	permissionPolicyJSON                string
	lineageKind                         string
	originMessageID                     sql.NullString
	originAgentName                     string
	archivedAt                          sql.NullString
	acpSessionID                        sql.NullString
	stopActor                           sql.NullString
	stopReason                          sql.NullString
	stopDetail                          sql.NullString
	failureKind                         sql.NullString
	failureSummary                      string
	crashBundlePath                     string
	subprocessPID                       int
	subprocessStartedAt                 sql.NullString
	lastUpdateAt                        sql.NullString
	stallState                          string
	stallReason                         string
	activityJSON                        string
	attachedTo                          string
	attachExpiresAt                     sql.NullString
	transcriptEpoch                     int64
	pendingCredentialCount              int
	pendingPermissionCount              int
	pendingClarifyCount                 int
	blockerRevision, blockerAckRevision int64
	attentionRevision                   int64
	lastSettledRevision                 int64
	lastSeenRevision                    int64
	lastSeenAt                          sql.NullString
	attentionChangedAt                  sql.NullString
	endedEarlyTurnID                    string
	soulSnapshotID                      sql.NullString
	soulDigest                          string
	parentSoulDigest                    string
	parkedAt                            sql.NullString
	parkReason                          string
	parkUntil                           sql.NullString
	laterReturnedAt                     sql.NullString
	laterPendingMessages                int
	failureSeenAt                       sql.NullString
	pinnedAt                            sql.NullString
	createdAtRaw                        string
	updatedAtRaw                        string
}

func scanSessionInfo(scanner rowScanner) (store.SessionInfo, error) {
	var reader sessionInfoScanner
	return reader.scan(scanner)
}

// Each result set owns its scan destinations. The decoded snapshot can
// outlive the next Scan, including pointers into optional fields.
type sessionInfoScanner struct {
	row  sessionInfoRow
	dest []any
}

func (s *sessionInfoScanner) scan(scanner rowScanner) (store.SessionInfo, error) {
	if s.dest == nil {
		s.dest = s.row.destinations()
	}
	s.row = sessionInfoRow{}
	if err := scanner.Scan(s.dest...); err != nil {
		return store.SessionInfo{}, fmt.Errorf("store: scan session info: %w", err)
	}
	row := s.row
	session := row.session
	if row.interruption.Valid {
		if err := json.Unmarshal([]byte(row.interruption.String), &session.Interruption); err != nil {
			return store.SessionInfo{}, fmt.Errorf("store: decode interruption: %w", err)
		}
		session.Interruption.SessionID = session.ID
	}
	session.StopActor = row.stopActor.String
	session.Annotation = row.annotation.value()
	session.AnnotationIntent = row.annotationIntent.String
	if row.name.Valid {
		session.Name = row.name.String
	}
	session.Provider = strings.TrimSpace(row.session.Provider)
	session.Model = strings.TrimSpace(row.session.Model)
	session.ReasoningEffort = strings.TrimSpace(row.session.ReasoningEffort)
	session.Speed = speedpkg.Speed(strings.TrimSpace(string(row.session.Speed)))
	if err := applySessionACPOptionsScan(&session, &row); err != nil {
		return store.SessionInfo{}, err
	}
	session.RuntimeStatus = row.session.RuntimeStatus
	session.RuntimeTransition = row.session.RuntimeTransition
	session.RuntimeFailure = strings.TrimSpace(row.session.RuntimeFailure)
	session.RuntimeGeneration = row.session.RuntimeGeneration
	if err := applySessionRuntimeScan(&session, &row); err != nil {
		return store.SessionInfo{}, err
	}
	if worktreeID := store.NullString(row.worktreeID); worktreeID != nil {
		session.WorktreeID = *worktreeID
	}
	session.SessionType = store.NormalizeSessionType(row.sessionType)
	lineage, err := scanSessionLineage(session.ID, &row)
	if err != nil {
		return store.SessionInfo{}, err
	}
	session.Lineage = lineage
	session.ACPSessionID = store.NullString(row.acpSessionID)
	if soulSnapshotID := store.NullString(row.soulSnapshotID); soulSnapshotID != nil {
		session.SoulSnapshotID = *soulSnapshotID
	}
	session.SoulDigest = strings.TrimSpace(row.soulDigest)
	session.ParentSoulDigest = strings.TrimSpace(row.parentSoulDigest)
	if reason := store.NullString(row.stopReason); reason != nil {
		session.StopReason = store.StopReason(*reason)
	}
	if detail := store.NullString(row.stopDetail); detail != nil {
		session.StopDetail = *detail
	}
	if err := populateSessionScanParts(&session, &row); err != nil {
		return store.SessionInfo{}, err
	}
	if err := session.ValidateScanned(); err != nil {
		return store.SessionInfo{}, err
	}
	return session, nil
}

func applySessionRuntimeScan(session *store.SessionInfo, row *sessionInfoRow) error {
	if err := store.ValidateSessionRuntime(
		session.RuntimeStatus,
		session.RuntimeTransition,
		session.RuntimeFailure,
	); err != nil {
		return err
	}
	resolution, err := decodeSessionSpeedResolution(row.speedResolutionJSON)
	if err != nil {
		return err
	}
	session.SpeedResolution = resolution
	recovery, err := decodeSessionRuntimeRecovery(row.runtimeRecoveryJSON)
	if err != nil {
		return err
	}
	session.SetRuntimeRecovery(recovery)
	if err := store.ValidateSessionRuntimeRecovery(
		session.RuntimeStatus,
		session.RuntimeGeneration,
		session.RuntimeRecoveryValue(),
	); err != nil {
		return err
	}
	return nil
}

func decodeSessionRuntimeRecovery(raw string) (*store.SessionRuntimeRecovery, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var recovery store.SessionRuntimeRecovery
	if err := json.Unmarshal([]byte(trimmed), &recovery); err != nil {
		return nil, fmt.Errorf("store: decode session runtime recovery: %w", err)
	}
	return &recovery, nil
}

func decodeSessionSpeedResolution(raw string) (*speedpkg.Resolution, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var resolution speedpkg.Resolution
	if err := json.Unmarshal([]byte(trimmed), &resolution); err != nil {
		return nil, fmt.Errorf("store: decode session speed resolution: %w", err)
	}
	if err := speedpkg.ValidateResolution(resolution); err != nil {
		return nil, fmt.Errorf("store: validate session speed resolution: %w", err)
	}
	return &resolution, nil
}

func populateSessionScanParts(session *store.SessionInfo, row *sessionInfoRow) error {
	failure := store.SessionFailure{
		Summary:         strings.TrimSpace(row.failureSummary),
		CrashBundlePath: strings.TrimSpace(row.crashBundlePath),
	}
	if kind := store.NullString(row.failureKind); kind != nil {
		failure.Kind = store.FailureKind(*kind)
	}
	if !failure.IsZero() {
		if err := failure.Validate(); err != nil {
			return err
		}
		session.Failure = &failure
	}
	liveness, err := scanSessionLiveness(
		row.subprocessPID,
		row.subprocessStartedAt,
		row.lastUpdateAt,
		row.stallState,
		row.stallReason,
		row.activityJSON,
	)
	if err != nil {
		return err
	}
	session.Liveness = liveness
	var attachExpiresAt *time.Time
	if row.attachExpiresAt.Valid && strings.TrimSpace(row.attachExpiresAt.String) != "" {
		parsed, parseErr := store.ParseTimestamp(row.attachExpiresAt.String)
		if parseErr != nil {
			return fmt.Errorf("store: parse session attach expires at: %w", parseErr)
		}
		attachExpiresAt = &parsed
	}
	session.SetAttach(strings.TrimSpace(row.attachedTo), attachExpiresAt)
	session.TranscriptEpoch = row.transcriptEpoch
	if err := populateSessionAttentionScanParts(session, row); err != nil {
		return err
	}
	if row.archivedAt.Valid && strings.TrimSpace(row.archivedAt.String) != "" {
		archivedAt, parseErr := store.ParseTimestamp(row.archivedAt.String)
		if parseErr != nil {
			return fmt.Errorf("store: parse session archived at: %w", parseErr)
		}
		session.ArchivedAt = &archivedAt
	}
	if err := populateSessionLaterScanParts(session, row); err != nil {
		return err
	}
	if session.PinnedAt, err = parseOptionalLaterTimestamp(row.pinnedAt, "pinned at"); err != nil {
		return err
	}

	createdAt, updatedAt, err := parseSessionInfoTimestamps(row.createdAtRaw, row.updatedAtRaw)
	if err != nil {
		return err
	}
	session.CreatedAt = createdAt
	session.UpdatedAt = updatedAt
	return nil
}

func (row *sessionInfoRow) destinations() []any {
	return append(row.identityAndRuntimeDestinations(),
		&row.session.WorkspaceID,
		&row.worktreeID,
		&row.sessionType,
		&row.parentSessionID,
		&row.rootSessionID,
		&row.spawnDepth,
		&row.spawnRole,
		&row.ttlExpiresAt,
		&row.autoStopOnParent,
		&row.notifyCreator,
		&row.spawnBudgetJSON,
		&row.permissionPolicyJSON,
		&row.lineageKind,
		&row.originMessageID,
		&row.originAgentName,
		&row.session.State,
		&row.archivedAt,
		&row.acpSessionID,
		&row.stopActor,
		&row.session.StopSeq,
		&row.stopReason,
		&row.session.StopEscalated,
		&row.session.StopVerificationFailed,
		&row.stopDetail,
		&row.interruption,
		&row.session.WaitingForQuota,
		&row.failureKind,
		&row.failureSummary,
		&row.crashBundlePath,
		&row.subprocessPID,
		&row.subprocessStartedAt,
		&row.lastUpdateAt,
		&row.stallState,
		&row.stallReason,
		&row.activityJSON,
		&row.attachedTo,
		&row.attachExpiresAt,
		&row.transcriptEpoch,
		&row.pendingCredentialCount,
		&row.pendingPermissionCount,
		&row.pendingClarifyCount,
		&row.blockerRevision,
		&row.blockerAckRevision,
		&row.attentionRevision,
		&row.lastSettledRevision,
		&row.lastSeenRevision,
		&row.lastSeenAt,
		&row.attentionChangedAt,
		&row.endedEarlyTurnID,
		&row.soulSnapshotID,
		&row.soulDigest,
		&row.parentSoulDigest,
		&row.parkedAt,
		&row.parkReason,
		&row.parkUntil,
		&row.laterReturnedAt,
		&row.laterPendingMessages,
		&row.failureSeenAt,
		&row.pinnedAt,
		&row.annotation.namespace,
		&row.annotation.key,
		&row.annotation.kind,
		&row.annotation.name,
		&row.annotation.fold,
		&row.annotation.outcome,
		&row.annotation.left,
		&row.annotationIntent,
		&row.createdAtRaw,
		&row.updatedAtRaw,
		&row.session.VerdictOnly,
	)
}

func (row *sessionInfoRow) identityAndRuntimeDestinations() []any {
	return []any{
		&row.session.InstanceID,
		&row.session.InitiatorKind,
		&row.session.InitiatorID,
		&row.session.StartedBy.Kind,
		&row.session.StartedBy.ComputerID,
		&row.session.StartedBy.ComputerName,
		&row.session.StartedBy.SessionID,
		&row.session.StartedBy.WorkspaceID,
		&row.session.StartedBy.ProfileID,
		&row.session.StartedBy.Title,
		&row.session.EffectiveWorkspaceAccess,
		&row.session.ID,
		&row.session.ProfileID,
		&row.name,
		&row.session.AgentName,
		&row.session.Provider,
		&row.session.Model,
		&row.session.ReasoningEffort,
		&row.session.Speed,
		&row.acpOptionsJSON,
		&row.speedResolutionJSON,
		&row.session.RuntimeStatus,
		&row.session.RuntimeTransition,
		&row.session.RuntimeFailure,
		&row.session.RuntimeGeneration,
		&row.runtimeRecoveryJSON,
		&row.selectedProvider,
		&row.selectedModel,
		&row.selectedReasoning,
		&row.selectedSpeed,
		&row.selectedACPOptionsJSON,
		&row.session.RuntimeSelectionRevision,
	}
}

func scanSessionLineage(sessionID string, row *sessionInfoRow) (*store.SessionLineage, error) {
	budget, err := store.DecodeSessionSpawnBudget(row.spawnBudgetJSON)
	if err != nil {
		return nil, err
	}
	lineage := store.SessionLineage{
		ParentSessionID:  sessionNullString(row.parentSessionID),
		RootSessionID:    sessionNullString(row.rootSessionID),
		SpawnDepth:       row.spawnDepth,
		SpawnRole:        sessionNullString(row.spawnRole),
		Kind:             store.LineageKind(row.lineageKind),
		OriginMessageID:  sessionNullString(row.originMessageID),
		OriginAgentName:  row.originAgentName,
		AutoStopOnParent: row.autoStopOnParent,
		NotifyCreator:    row.notifyCreator,
		SpawnBudget:      budget,
	}
	if row.ttlExpiresAt.Valid && strings.TrimSpace(row.ttlExpiresAt.String) != "" {
		parsed, parseErr := store.ParseTimestamp(row.ttlExpiresAt.String)
		if parseErr != nil {
			return nil, fmt.Errorf("store: parse session ttl expires at: %w", parseErr)
		}
		lineage.TTLExpiresAt = &parsed
	}
	return store.DecodeCatalogSessionLineage(sessionID, row.sessionType, lineage, row.permissionPolicyJSON)
}
