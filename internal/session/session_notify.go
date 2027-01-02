package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/notifications"
	redactpkg "github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	NotificationTitleMaxChars = 80
	NotificationBodyMaxChars  = 240
	NotificationRateWindow    = time.Second
)

var ErrInvalidNotification = errors.New("session: invalid operator notification")

type NotifyOutcome string

const (
	NotifyOutcomeHeldDaily      NotifyOutcome = "held-daily"
	NotifyOutcomeDelivered      NotifyOutcome = "delivered"
	NotifyOutcomeNoClient       NotifyOutcome = "no-client"
	NotifyOutcomeMutedWorkspace NotifyOutcome = "muted-workspace"
	NotifyOutcomeRateLimited    NotifyOutcome = "rate-limited"
)

const NotifyKindSuspiciousContent = "suspicious_content"
const NotifyKindHeartbeatSourceUnapproved = "heartbeat_source_unapproved"
const NotifyKindHeartbeatAuthorityUnapproved = "heartbeat_authority_unapproved"

type NotifyRequest struct {
	Kind               string
	Action             string
	Resource           string
	SessionID          string
	RateLimitSessionID string
	ProfileID          string
	WorkspaceID        string
	Title              string
	Body               string
}

type NotifyResult struct {
	Outcome      NotifyOutcome
	RetryAfterMS int64
}

type OperatorNotification = notifications.OperatorNotice

// AttentionWorkspaceMuteReader reads the typed profile/workspace mute relation.
type AttentionWorkspaceMuteReader interface {
	IsAttentionWorkspaceMuted(ctx context.Context, profileID string, workspaceID string) (bool, error)
}

// SetAttentionConfig applies the live notification policy.
func (m *Manager) SetAttentionConfig(cfg compozyconfig.AttentionConfig) error {
	if m == nil {
		return errors.New("session: manager is required")
	}
	m.notifyMu.Lock()
	m.notifyConfig = cfg
	m.notifyMu.Unlock()
	return nil
}

// ResolveOperatorNotificationTarget validates caller eligibility and an optional
// target_session_id for explicit operator notifications. Both HTTP and native MCP
// surfaces share this rule: child/subagent callers cannot notify the operator
// directly, and target_session_id must identify either the caller or a public
// hierarchy descendant in the same profile and workspace.
func ResolveOperatorNotificationTarget(
	ctx context.Context,
	lookup func(context.Context, string) (*Info, error),
	caller *Info,
	targetSessionID string,
) (*Info, error) {
	if caller == nil || strings.TrimSpace(caller.ID) == "" {
		return nil, fmt.Errorf("%w: caller session is required", ErrInvalidNotification)
	}
	if isChildOrSubagentSession(caller) {
		return nil, fmt.Errorf(
			"%w: child sessions cannot notify the operator directly; report to the parent session to escalate",
			ErrInvalidNotification,
		)
	}
	targetID := strings.TrimSpace(targetSessionID)
	if targetID == "" || targetID == caller.ID {
		return caller, nil
	}
	if lookup == nil {
		return nil, errors.New("session: session lookup is required")
	}
	target, err := lookup(ctx, targetID)
	if errors.Is(err, ErrSessionNotFound) {
		return nil, fmt.Errorf(
			"%w: target_session_id must be the caller session or a descendant",
			ErrInvalidNotification,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("session: lookup notification target %s: %w", targetID, err)
	}
	if !operatorNotificationTargetAllowed(caller, target) {
		return nil, fmt.Errorf(
			"%w: target_session_id must be the caller session or a descendant",
			ErrInvalidNotification,
		)
	}
	current := target
	visited := make(map[string]struct{})
	for current != nil && current.ID != "" {
		if _, seen := visited[current.ID]; seen {
			break
		}
		visited[current.ID] = struct{}{}
		if current.ID == caller.ID {
			return target, nil
		}
		if !operatorNotificationTargetAllowed(caller, current) {
			break
		}
		parentID := strings.TrimSpace(store.HierarchyParentSessionID(current.Lineage))
		if parentID == "" {
			break
		}
		if parentID == caller.ID {
			return target, nil
		}
		next, nextErr := lookup(ctx, parentID)
		if errors.Is(nextErr, ErrSessionNotFound) {
			break
		}
		if nextErr != nil {
			return nil, fmt.Errorf("session: lookup notification ancestor %s: %w", parentID, nextErr)
		}
		current = next
	}
	return nil, fmt.Errorf(
		"%w: target_session_id must be the caller session or a descendant",
		ErrInvalidNotification,
	)
}

func operatorNotificationTargetAllowed(caller, target *Info) bool {
	return target != nil &&
		target.ProfileID == caller.ProfileID &&
		target.WorkspaceID == caller.WorkspaceID &&
		isPublicSessionCatalogInfo(target) &&
		!isInternalVerificationSession(target)
}

// PublishOperatorNotification validates, rate-limits, and publishes one sanitized event.
func (m *Manager) PublishOperatorNotification(
	ctx context.Context,
	req NotifyRequest,
) (NotifyResult, error) {
	// Source and held item notices each follow a durable state change.
	return m.publishOperatorNotification(
		ctx,
		req,
		req.Kind != NotifyKindSuspiciousContent &&
			req.Kind != NotifyKindHeartbeatSourceUnapproved && req.Kind != NotifyKindHeartbeatAuthorityUnapproved,
	)
}

func (m *Manager) publishOperatorNotification(
	ctx context.Context, req NotifyRequest, rateLimit bool,
) (NotifyResult, error) {
	if m == nil {
		return NotifyResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return NotifyResult{}, errors.New("session: notification context is required")
	}
	if err := ctx.Err(); err != nil {
		return NotifyResult{}, fmt.Errorf("session: publish operator notification: %w", err)
	}
	notification, err := m.sanitizedOperatorNotification(req)
	if err != nil {
		return NotifyResult{}, err
	}
	muted, err := m.attentionWorkspaceMuted(ctx, notification.ProfileID, notification.WorkspaceID)
	if err != nil {
		return NotifyResult{}, fmt.Errorf("session: read attention workspace mute: %w", err)
	}
	rateLimitSessionID := strings.TrimSpace(req.RateLimitSessionID)
	if rateLimitSessionID == "" {
		rateLimitSessionID = notification.SessionID
	}
	m.notifyMu.Lock()
	if retryAfter := m.notificationRetryAfterLocked(
		rateLimitSessionID,
		notification.At,
	); rateLimit &&
		retryAfter > 0 {
		m.notifyMu.Unlock()
		result := NotifyResult{
			Outcome: NotifyOutcomeRateLimited, RetryAfterMS: retryAfter.Milliseconds(),
		}
		m.logNotificationOutcome(ctx, notification, result, 0)
		return result, nil
	}
	if rateLimit {
		m.notifyLastBySession[rateLimitSessionID] = notification.At
	}
	m.notifyMu.Unlock()
	if muted {
		result := NotifyResult{Outcome: NotifyOutcomeMutedWorkspace}
		m.logNotificationOutcome(ctx, notification, result, 0)
		return result, nil
	}

	// Only explicit notify calls have a caller. System notices follow their own durable events.
	if req.RateLimitSessionID != "" {
		held, err := m.reserveDirectNotice(ctx, notification)
		if err != nil {
			m.releaseNotificationRateSlot(rateLimitSessionID, notification.At)
			return NotifyResult{}, err
		}
		if held {
			result := NotifyResult{Outcome: NotifyOutcomeHeldDaily}
			m.logNotificationOutcome(ctx, notification, result, 0)
			return result, nil
		}
	}
	return m.deliverOperatorNotice(ctx, notification, rateLimitSessionID, rateLimit)
}

func (m *Manager) reserveDirectNotice(ctx context.Context, notification OperatorNotification) (bool, error) {
	repo, ok := m.promptAdmissionStore.(interface {
		ReserveDirectNotice(context.Context, OperatorNotification) (string, string, error)
	})
	if !ok {
		return false, nil
	}
	id, decision, err := repo.ReserveDirectNotice(ctx, notification)
	if err != nil {
		return false, err
	}
	if id != "" {
		m.PublishInstanceCatalogChanged(notification.ProfileID, notification.WorkspaceID, id)
	}
	return decision == agentinstance.NoticeHeldDaily, nil
}

func (m *Manager) deliverOperatorNotice(ctx context.Context, notification OperatorNotification,
	rateLimitSessionID string, rateLimit bool) (NotifyResult, error) {
	delivered := m.publishSessionCatalogEventCount(CatalogEvent{
		Name:                 CatalogEventNameOperatorNotification,
		ProfileID:            notification.ProfileID,
		WorkspaceID:          notification.WorkspaceID,
		SessionID:            notification.SessionID,
		OperatorNotification: &notification,
	})
	if delivered == 0 {
		if m.operatorNoticeOutbox != nil {
			if err := m.operatorNoticeOutbox.EnqueueOperatorNotice(ctx, notification); err != nil {
				if rateLimit {
					m.releaseNotificationRateSlot(rateLimitSessionID, notification.At)
				}
				return NotifyResult{}, fmt.Errorf("session: queue operator notification: %w", err)
			}
		}
		result := NotifyResult{Outcome: NotifyOutcomeNoClient}
		m.logNotificationOutcome(ctx, notification, result, 0)
		return result, nil
	}
	result := NotifyResult{Outcome: NotifyOutcomeDelivered}
	m.logNotificationOutcome(ctx, notification, result, delivered)
	return result, nil
}

func (m *Manager) releaseNotificationRateSlot(sessionID string, at time.Time) {
	m.notifyMu.Lock()
	defer m.notifyMu.Unlock()
	// A later send may have acquired the slot while the write was pending.
	if m.notifyLastBySession[sessionID].Equal(at) {
		delete(m.notifyLastBySession, sessionID)
	}
}

// attentionWorkspaceMuted reports whether the profile muted the owning workspace.
// The User scope has no workspace registration, so it cannot be workspace-muted.
func (m *Manager) attentionWorkspaceMuted(ctx context.Context, profileID, workspaceID string) (bool, error) {
	if m.attentionWorkspaceMutes == nil {
		return false, errors.New("session: attention workspace mute reader is required")
	}
	if workspaceaccess.ScopeTarget(workspaceID, profileID).Kind == workspaceaccess.TargetUser {
		return false, nil
	}
	return m.attentionWorkspaceMutes.IsAttentionWorkspaceMuted(ctx, profileID, workspaceID)
}

func (m *Manager) sanitizedOperatorNotification(req NotifyRequest) (OperatorNotification, error) {
	sessionID := strings.TrimSpace(req.SessionID)
	profileID := strings.TrimSpace(req.ProfileID)
	workspaceID := strings.TrimSpace(req.WorkspaceID)
	if sessionID == "" {
		return OperatorNotification{}, invalidNotification("session_id", "is required")
	}
	if profileID == "" {
		return OperatorNotification{}, invalidNotification("profile_id", "is required")
	}
	title := sanitizeNotificationText(req.Title)
	body := sanitizeNotificationText(req.Body)
	if title == "" {
		return OperatorNotification{}, invalidNotification("title", "is required")
	}
	if utf8.RuneCountInString(title) > NotificationTitleMaxChars {
		return OperatorNotification{}, invalidNotification(
			"title", fmt.Sprintf("must be at most %d characters", NotificationTitleMaxChars),
		)
	}
	if utf8.RuneCountInString(body) > NotificationBodyMaxChars {
		return OperatorNotification{}, invalidNotification(
			"body", fmt.Sprintf("must be at most %d characters", NotificationBodyMaxChars),
		)
	}
	notificationID, err := m.newNotificationID()
	if err != nil {
		return OperatorNotification{}, fmt.Errorf("session: generate operator notification id: %w", err)
	}
	notificationID = strings.TrimSpace(notificationID)
	if notificationID == "" {
		return OperatorNotification{}, errors.New("session: generated operator notification id is empty")
	}
	return OperatorNotification{
		Kind:   req.Kind,
		Action: notificationDetail(req.Action), Resource: notificationDetail(req.Resource),
		NotificationID: notificationID,
		SessionID:      sessionID, ProfileID: profileID, WorkspaceID: workspaceID,
		Title: title, Body: body, At: m.now().UTC(),
	}, nil
}

func (m *Manager) notificationRetryAfterLocked(sessionID string, now time.Time) time.Duration {
	last, exists := m.notifyLastBySession[sessionID]
	if !exists {
		return 0
	}
	retryAt := last.Add(NotificationRateWindow)
	if !now.Before(retryAt) {
		return 0
	}
	retryAfter := retryAt.Sub(now)
	return ((retryAfter + time.Millisecond - 1) / time.Millisecond) * time.Millisecond
}

func sanitizeNotificationText(value string) string {
	return strings.Join(strings.Fields(redactpkg.String(value)), " ")
}

func (m *Manager) logNotificationOutcome(
	ctx context.Context,
	notification OperatorNotification,
	result NotifyResult,
	deliveredSubscribers int,
) {
	logger := m.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.InfoContext(ctx, "session operator notification",
		"session_id", notification.SessionID,
		"workspace_id", notification.WorkspaceID,
		"outcome", result.Outcome,
		"retry_after_ms", result.RetryAfterMS,
		"delivered_subscribers", deliveredSubscribers,
	)
}

func invalidNotification(field string, detail string) error {
	return fmt.Errorf("%w: %s %s", ErrInvalidNotification, field, detail)
}

func notificationDetail(value string) string {
	value = sanitizeNotificationText(value)
	runes := []rune(value)
	if len(runes) > NotificationBodyMaxChars {
		return string(runes[:NotificationBodyMaxChars])
	}
	return value
}
