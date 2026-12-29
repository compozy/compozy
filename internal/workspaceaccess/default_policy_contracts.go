package workspaceaccess

import (
	"context"
	"log/slog"
)

// Mode mirrors the effective permission modes without importing config.
type Mode string

const (
	ModeDenyAll      Mode = "deny-all"
	ModeApproveReads Mode = "approve-reads"
	ModeApproveEdits Mode = "approve-edits"
	ModeAuto         Mode = "auto"
	ModeApproveAll   Mode = "approve-all"
)

// SessionFacts describes the effective permission mode of a live session.
type SessionFacts struct {
	Confined        bool
	WorkspacePaths  []string
	Mode            Mode
	WorkspaceAccess string
	ProfileID       string
	WorkspaceID     string
}
type SessionFactsSource interface {
	SessionFacts(ctx context.Context, sessionID string) (SessionFacts, error)
}

// Consent is a session-lifetime answer captured from an ACP prompt.
type Consent string

const (
	ConsentAllow  Consent = "allow"
	ConsentReject Consent = "reject"
)

// SessionConsentCache stores one answer per live session and place.
type SessionConsentCache interface {
	ConsentFor(ctx context.Context, sessionID, place string) (Consent, bool)
	PutConsent(ctx context.Context, sessionID, place string, consent Consent)
}

// AuditEmitter appends one best-effort record per decision.
type AuditEmitter interface {
	EmitWorkspaceAccess(ctx context.Context, record AccessRecord) error
}

// Deps contains every dependency required by DefaultPolicy.
type Deps struct {
	WorkspaceInFolders func(context.Context, string, []string) bool
	Facts              SessionFactsSource
	Consent            SessionConsentCache
	Audit              AuditEmitter
	Log                *slog.Logger
}
