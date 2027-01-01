package globaldb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func upsertSessionParams(record *sessionCatalogRecord) (sqlcgen.UpsertSessionParams, error) {
	session := record.session
	session.SelectedRuntime = store.NormalizeSessionRuntimeSelection(session.SelectedRuntime)
	speedResolutionJSON, acpOptionsJSON, selectedACPOptionsJSON, err :=
		sessionCatalogRuntimeProjections(&(session))
	if err != nil {
		return sqlcgen.UpsertSessionParams{
			InitiatorKind: session.InitiatorKind, InitiatorID: session.InitiatorID}, err
	}
	runtimeRecoveryJSON, err := encodeSessionRuntimeRecovery(session.RuntimeRecoveryValue())
	if err != nil {
		return sqlcgen.UpsertSessionParams{
			InitiatorKind: session.InitiatorKind, InitiatorID: session.InitiatorID}, err
	}
	params := newSessionUpsertParams(
		&(session),
		speedResolutionJSON,
		runtimeRecoveryJSON,
		acpOptionsJSON,
		selectedACPOptionsJSON,
		record.activityJSON,
	)
	if session.ComputerPlacement.Reason != "" {
		data, err := json.Marshal(session.ComputerPlacement)
		if err != nil {
			return sqlcgen.UpsertSessionParams{}, fmt.Errorf("store: encode placement: %w", err)
		}
		params.PlacementJson = string(data)
	}
	applySessionCatalogLineage(&params, record)
	if err := applySessionRegistrationAnnotation(&params, &session); err != nil {
		return sqlcgen.UpsertSessionParams{}, err
	}
	return params, nil
}

func newSessionUpsertParams(
	sessionInput *store.SessionInfo,
	speedResolutionJSON string,
	runtimeRecoveryJSON string,
	acpOptionsJSON string,
	selectedACPOptionsJSON string,
	activityJSON string,
) sqlcgen.UpsertSessionParams {
	session := *sessionInput

	return sqlcgen.UpsertSessionParams{
		InitiatorKind:            session.InitiatorKind,
		InitiatorID:              session.InitiatorID,
		StartedByKind:            session.StartedBy.Kind,
		StartedByComputerID:      session.StartedBy.ComputerID,
		StartedByName:            session.StartedBy.ComputerName,
		StartedBySessionID:       session.StartedBy.SessionID,
		StartedByWorkspaceID:     session.StartedBy.WorkspaceID,
		StartedByProfileID:       session.StartedBy.ProfileID,
		StartedByTitle:           session.StartedBy.Title,
		EffectiveWorkspaceAccess: session.EffectiveWorkspaceAccess,
		ProfileID:                session.ProfileID,
		ID:                       session.ID,
		Name:                     nullableSessionString(session.Name),
		AgentName:                session.AgentName,
		Provider:                 strings.TrimSpace(session.Provider),
		Model:                    strings.TrimSpace(session.Model),
		ReasoningEffort:          strings.TrimSpace(session.ReasoningEffort),
		Speed:                    string(session.Speed),
		AcpOptionsJson:           acpOptionsJSON,
		SpeedResolutionJson:      speedResolutionJSON,
		RuntimeStatus:            string(session.RuntimeStatus),
		RuntimeTransition:        string(session.RuntimeTransition),
		RuntimeFailure:           strings.TrimSpace(session.RuntimeFailure),
		RuntimeGeneration:        session.RuntimeGeneration,
		RuntimeRecoveryJson:      runtimeRecoveryJSON,
		SelectedProvider:         selectedRuntimeProvider(session.SelectedRuntime),
		SelectedModel:            selectedRuntimeModel(session.SelectedRuntime),
		SelectedReasoningEffort:  selectedRuntimeReasoningEffort(session.SelectedRuntime),
		SelectedSpeed:            selectedRuntimeSpeed(session.SelectedRuntime),
		SelectedAcpOptionsJson:   selectedACPOptionsJSON,
		RuntimeSelectionRevision: session.RuntimeSelectionRevision,
		WorkspaceID:              session.WorkspaceID,
		WorktreeID:               nullableSessionString(session.WorktreeID),
		SessionType:              store.NormalizeSessionType(session.SessionType),
		State:                    session.State,
		AcpSessionID:             nullableSessionStringPointer(session.ACPSessionID),
		StopActor:                nullableSessionString(session.StopActor),
		StopSeq:                  session.StopSeq,
		StopReason:               nullableSessionString(string(session.StopReason)),
		StopEscalated:            session.StopEscalated,
		StopVerificationFailed:   session.StopVerificationFailed,
		StopDetail:               nullableSessionString(session.StopDetail),
		FailureKind:              nullableSessionFailureKind(session.Failure),
		FailureSummary:           sessionFailureSummary(session.Failure),
		CrashBundlePath:          sessionCrashBundlePath(session.Failure),
		SubprocessPid:            int64(sessionLivenessPID(session.Liveness)),
		SubprocessStartedAt:      nullableSessionLivenessStartedAt(session.Liveness),
		LastUpdateAt:             nullableSessionLivenessLastUpdateAt(session.Liveness),
		StallState:               sessionLivenessStallState(session.Liveness),
		StallReason:              sessionLivenessStallReason(session.Liveness),
		ActivityJson:             activityJSON,
		TranscriptEpoch:          session.TranscriptEpoch,
		SoulSnapshotID: nullableSessionString(
			session.SoulSnapshotID,
		),
		SoulDigest:       strings.TrimSpace(session.SoulDigest),
		ParentSoulDigest: strings.TrimSpace(session.ParentSoulDigest),
		CreatedAt: store.FormatTimestamp(
			session.CreatedAt,
		),
		UpdatedAt: store.FormatTimestamp(session.UpdatedAt),
	}
}

func applySessionCatalogLineage(params *sqlcgen.UpsertSessionParams, record *sessionCatalogRecord) {
	lineage := record.lineage
	params.ParentSessionID = nullableSessionString(lineage.ParentSessionID)
	params.RootSessionID = nullableSessionString(lineage.RootSessionID)
	params.SpawnDepth = int64(lineage.SpawnDepth)
	params.SpawnRole = nullableSessionString(lineage.SpawnRole)
	params.TtlExpiresAt = nullableSessionTimePointer(lineage.TTLExpiresAt)
	params.AutoStopOnParent = lineage.AutoStopOnParent
	params.NotifyCreator = lineage.NotifyCreator
	params.SpawnBudgetJson = record.spawnBudgetJSON
	params.PermissionPolicyJson = record.permissionPolicyJSON
	params.LineageKind = string(lineage.Kind)
	params.OriginMessageID = nullableSessionString(lineage.OriginMessageID)
	params.OriginAgentName = lineage.OriginAgentName
}

func sessionCatalogRuntimeProjections(
	sessionInput *store.SessionInfo,
) (string, string, string, error) {
	session := *sessionInput

	speedResolutionJSON, err := encodeSessionSpeedResolution(session.SpeedResolution)
	if err != nil {
		return "", "", "", err
	}
	acpOptionsJSON, err := encodeSessionACPOptions(session.ACPOptionsValue(), "session ACP options")
	if err != nil {
		return "", "", "", err
	}
	selectedACPOptionsJSON, err := encodeCanonicalSelectedRuntimeACPOptions(session.SelectedRuntime)
	if err != nil {
		return "", "", "", err
	}
	return speedResolutionJSON, acpOptionsJSON, selectedACPOptionsJSON, nil
}

func encodeSessionSpeedResolution(value *speedpkg.Resolution) (string, error) {
	if value == nil {
		return "", nil
	}
	if err := speedpkg.ValidateResolution(*value); err != nil {
		return "", fmt.Errorf("store: validate session speed resolution: %w", err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("store: encode session speed resolution: %w", err)
	}
	return string(encoded), nil
}

func encodeSessionRuntimeRecovery(value *store.SessionRuntimeRecovery) (string, error) {
	if value == nil {
		return "", nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("store: encode session runtime recovery: %w", err)
	}
	return string(encoded), nil
}

func nullableSessionString(value string) sql.NullString {
	return store.SQLNullString(value)
}

func nullableSessionStringPointer(value *string) sql.NullString {
	return store.SQLNullStringPointer(value)
}

func nullableSessionTime(value time.Time) sql.NullString {
	if value.IsZero() {
		return sql.NullString{}
	}
	return sql.NullString{String: store.FormatTimestamp(value), Valid: true}
}

func nullableSessionTimePointer(value *time.Time) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return nullableSessionTime(*value)
}

func nullableSessionFailureKind(failure *store.SessionFailure) sql.NullString {
	if failure == nil {
		return sql.NullString{}
	}
	return nullableSessionString(string(failure.Normalize().Kind))
}

func nullableSessionLivenessStartedAt(meta *store.SessionLivenessMeta) sql.NullString {
	if meta == nil || meta.SubprocessStartedAt == nil {
		return sql.NullString{}
	}
	return nullableSessionTime(*meta.SubprocessStartedAt)
}

func nullableSessionLivenessLastUpdateAt(meta *store.SessionLivenessMeta) sql.NullString {
	if meta == nil || meta.LastUpdateAt == nil {
		return sql.NullString{}
	}
	return nullableSessionTime(*meta.LastUpdateAt)
}
