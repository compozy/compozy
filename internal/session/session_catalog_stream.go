package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/acp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/store"
)

const (
	sessionCatalogSubscriberBuffer = 64
	sessionCatalogReplayLimit      = 32
)

var ErrCatalogScopeInvalid = errors.New("session: catalog scope is invalid")

// CatalogScope selects one explicit workspace or the labeled aggregate stream.
type CatalogScope struct {
	ReadScope                    store.ReadScope
	WorkspaceID                  string
	AllWorkspaces                bool
	Replay                       bool
	ReplayAfter                  int64
	ExcludeOperatorNotifications bool
}

func (s CatalogScope) Validate() error {
	if err := s.ReadScope.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrCatalogScopeInvalid, err)
	}
	hasWorkspace := strings.TrimSpace(s.WorkspaceID) != ""
	if hasWorkspace == s.AllWorkspaces {
		return fmt.Errorf("%w: choose exactly one workspace or all workspaces", ErrCatalogScopeInvalid)
	}
	if s.ReplayAfter < 0 || (!s.Replay && s.ReplayAfter != 0) {
		return fmt.Errorf("%w: replay cursor must be a supplied non-negative sequence", ErrCatalogScopeInvalid)
	}
	return nil
}

func (s CatalogScope) matches(event CatalogEvent) bool {
	if s.ExcludeOperatorNotifications &&
		(event.Name == CatalogEventNameOperatorNotification || event.Name == CatalogEventNameMCPAuthGrantRejected) {
		return false
	}
	if event.Kind == CatalogEventWorkspaceLayout {
		// The workspace layout spans every workspace, so only aggregate
		// subscribers of the owning profile reconcile it.
		return s.AllWorkspaces && s.ReadScope.Matches(event.ProfileID)
	}
	if event.Kind == CatalogEventHistoryCleanup || event.Kind == CatalogEventLabelCatalog {
		// One cleanup run serves the whole profile, whichever list watches it.
		return s.ReadScope.Matches(event.ProfileID)
	}
	workspaceMatches := (s.WorkspaceID == workspaceaccess.UserSelector && event.WorkspaceID == "") || s.AllWorkspaces ||
		strings.TrimSpace(event.WorkspaceID) == strings.TrimSpace(s.WorkspaceID)
	return workspaceMatches && s.ReadScope.Matches(event.ProfileID)
}

// CatalogEventName identifies one named SSE delivery on the catalog stream.
type CatalogEventName string

const (
	CatalogEventNameMessage              CatalogEventName = "session.message"
	CatalogEventNameSide                 CatalogEventName = "session_side_changed"
	CatalogEventNameChanged              CatalogEventName = "session_catalog_changed"
	CatalogEventNameAttention            CatalogEventName = "session_attention_changed"
	CatalogEventNameOperatorNotification CatalogEventName = "operator_notification"
	CatalogEventNameMCPAuthGrantRejected CatalogEventName = "mcp_auth_grant_rejected"
)

// CatalogEventKind identifies a durable session-catalog mutation.
type CatalogEventKind string

const (
	// CatalogEventUpserted reports a created or changed catalog row.
	CatalogEventUpserted CatalogEventKind = "upserted"
	// CatalogEventDeleted reports a removed catalog row.
	CatalogEventDeleted CatalogEventKind = "deleted"
	// CatalogEventLayout reports a workspace folder or manual-order change.
	// It carries no session id: clients reread folders and the catalog.
	CatalogEventLayout CatalogEventKind = "layout"
	// CatalogEventWorkspaceLayout reports a workspace folder or manual
	// workspace-order change. It names only the owning profile: All-projects
	// clients reread the workspace layout.
	CatalogEventWorkspaceLayout CatalogEventKind = "workspace_layout"
	// CatalogEventHistoryCleanup reports progress or the end of a profile's
	// archived-history cleanup. It names only the owning profile: clients reread
	// the cleanup run.
	CatalogEventHistoryCleanup CatalogEventKind = "history_cleanup"
	CatalogEventLabelCatalog   CatalogEventKind = "label_catalog"
)

// CatalogEvent identifies the workspace-scoped catalog snapshot to reconcile.
type CatalogEvent struct {
	Message                  *store.SessionMessageReceipt `json:"-"`
	DeletedSession           *Info
	InstanceID               string
	NameChanged              bool
	ActivityOnly             bool
	Archived                 bool
	ExecutionLocationChanged bool
	Sequence                 int64
	Name                     CatalogEventName
	Kind                     CatalogEventKind
	ProfileID                string
	ProfileName              string
	WorkspaceID              string
	SessionID                string
	SideSessionID            string
	Attention                *AttentionEvent
	OperatorNotification     *OperatorNotification
	MCPAuthGrantRejection    *mcpauth.GrantRejection
	// TurnProgress marks a wake for the tools or the progress of a running turn. Unlike
	// ActivityOnly, it never covers a request to the operator, and subscribers receive it.
	TurnProgress bool
}

type sessionCatalogBroadcaster struct {
	mu           sync.Mutex
	subscribers  map[*sessionCatalogSubscriber]struct{}
	nextSequence int64
	replay       []CatalogEvent
	replayStart  int
}

type sessionCatalogSubscriber struct {
	ch        chan CatalogEvent
	scope     CatalogScope
	closeOnce sync.Once
}

func newSessionCatalogBroadcaster() *sessionCatalogBroadcaster {
	return &sessionCatalogBroadcaster{subscribers: make(map[*sessionCatalogSubscriber]struct{})}
}

func (b *sessionCatalogBroadcaster) subscribe(
	ctx context.Context,
	scope CatalogScope,
) (<-chan CatalogEvent, func(), error) {
	if ctx == nil {
		return nil, nil, errors.New("session: catalog stream context is required")
	}
	if err := scope.Validate(); err != nil {
		return nil, nil, err
	}
	subscriber := &sessionCatalogSubscriber{
		ch:    make(chan CatalogEvent, sessionCatalogSubscriberBuffer),
		scope: scope,
	}
	b.mu.Lock()
	if scope.Replay {
		for i := range b.replay {
			event := b.replay[(b.replayStart+i)%len(b.replay)]
			if event.Sequence > scope.ReplayAfter && scope.matches(event) {
				subscriber.ch <- event
			}
		}
	}
	b.subscribers[subscriber] = struct{}{}
	b.mu.Unlock()

	cancel := sync.OnceFunc(func() {
		b.mu.Lock()
		delete(b.subscribers, subscriber)
		b.mu.Unlock()
		subscriber.close()
	})
	return subscriber.ch, cancel, nil
}

func (b *sessionCatalogBroadcaster) publish(event CatalogEvent) int {
	if strings.TrimSpace(event.ProfileID) == "" {
		return 0
	}
	if event.InstanceID == "" && strings.TrimSpace(event.SessionID) == "" &&
		event.Name != CatalogEventNameMCPAuthGrantRejected &&
		event.Kind != CatalogEventWorkspaceLayout && event.Kind != CatalogEventHistoryCleanup &&
		event.Kind != CatalogEventLabelCatalog &&
		event.Kind != CatalogEventLayout {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextSequence++
	event.Sequence = b.nextSequence
	// Attention edges and grant rejections are live-only; durable attention state
	// lives in the bell and catalog. Explicit operator notices stay in the bounded
	// replay ring so a client resuming from Last-Event-ID recovers notices missed
	// during a brief disconnect (the client deduplicates by notification_id).
	if event.Name != CatalogEventNameMCPAuthGrantRejected &&
		event.Name != CatalogEventNameAttention {
		if len(b.replay) < sessionCatalogReplayLimit {
			b.replay = append(b.replay, event)
		} else {
			b.replay[b.replayStart] = event
			b.replayStart = (b.replayStart + 1) % sessionCatalogReplayLimit
		}
	}
	delivered := 0
	for subscriber := range b.subscribers {
		if !subscriber.scope.matches(event) {
			continue
		}
		select {
		case subscriber.ch <- event:
			delivered++
		default:
			delete(b.subscribers, subscriber)
			subscriber.close()
		}
	}
	return delivered
}

func (s *sessionCatalogSubscriber) close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() { close(s.ch) })
}

// SubscribeSessionCatalogEvents registers a request-owned catalog wake stream.
// The caller must invoke the returned cancel function on every exit.
func (m *Manager) SubscribeSessionCatalogEvents(
	ctx context.Context,
	scope CatalogScope,
) (<-chan CatalogEvent, func(), error) {
	if m == nil {
		return nil, nil, errors.New("session: manager is required")
	}
	m.catalogEventsMu.Lock()
	if m.catalogEvents == nil {
		m.catalogEvents = newSessionCatalogBroadcaster()
	}
	broadcaster := m.catalogEvents
	m.catalogEventsMu.Unlock()
	return broadcaster.subscribe(ctx, scope)
}

type catalogObserver struct {
	extension bool
	notify    func(CatalogEvent)
}

// AddSessionCatalogObserver installs a manager-lifetime observer for session and side chat changes.
func (m *Manager) AddSessionCatalogObserver(observe func(CatalogEvent)) {
	if observe == nil {
		return
	}
	m.catalogEventsMu.Lock()
	defer m.catalogEventsMu.Unlock()
	m.catalogObservers = append(m.catalogObservers, catalogObserver{notify: observe})
}

func (m *Manager) publishSessionCatalogEvent(event CatalogEvent) {
	m.publishSessionCatalogEventCount(event)
}

func (m *Manager) publishSessionCatalogEventCount(event CatalogEvent) int {
	if m == nil {
		return 0
	}
	m.statusSummaryGen.Add(1)
	m.catalogEventsMu.Lock()
	broadcaster := m.catalogEvents
	observers := m.catalogObservers
	m.catalogEventsMu.Unlock()
	published := 0
	if broadcaster != nil {
		catalogEvent := event
		catalogEvent.DeletedSession = nil
		catalogEvent.ActivityOnly = false
		published = broadcaster.publish(catalogEvent)
	}
	if event.SessionID != "" {
		for _, observer := range observers {
			if event.Name == CatalogEventNameChanged || (!observer.extension && event.Name == CatalogEventNameSide) {
				observer.notify(event)
			}
		}
	}
	return published
}

func (m *Manager) publishSessionCatalogWakeForEvent(session *Session, event acp.AgentEvent) {
	if session == nil || !catalogWakeEventType(event.Type) {
		return
	}
	change := sessionCatalogEventFromInfo(CatalogEventUpserted, session.IdentityInfo())
	// A new turn cancels the creator's sleep timer. Tool progress does not
	// change the session facts that the Browser needs.
	switch event.Type {
	case acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry, acp.EventTypeDone, acp.EventTypeError:
		change.ActivityOnly = false
	case acp.EventTypeToolCall, acp.EventTypeToolResult, acp.EventTypeRuntimeProgress:
		change.ActivityOnly = true
		change.TurnProgress = true
	default:
		change.ActivityOnly = true
	}
	m.publishSessionCatalogEvent(change)
}

// PublishHistoryCleanupChanged wakes every catalog subscriber of one profile
// to reread its archived-history cleanup run.
func (m *Manager) PublishHistoryCleanupChanged(profileID string) {
	m.publishSessionCatalogEvent(CatalogEvent{
		Name:      CatalogEventNameChanged,
		Kind:      CatalogEventHistoryCleanup,
		ProfileID: strings.TrimSpace(profileID),
	})
}

// PublishSessionCatalogChanged wakes catalog subscribers for one session whose
// daemon-owned projection (such as its active monitors) changed outside the
// session record. An unknown or deleted session publishes nothing.
func (m *Manager) PublishSessionCatalogChanged(ctx context.Context, sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	if session, ok := m.Get(strings.TrimSpace(sessionID)); ok {
		change := sessionCatalogEventFromInfo(CatalogEventUpserted, session.IdentityInfo())
		change.ActivityOnly = true
		m.publishSessionCatalogEvent(change)
		return
	}
	info, err := m.StoredStatus(ctx, sessionID)
	if err != nil || info == nil {
		return
	}
	change := sessionCatalogEventFromInfo(CatalogEventUpserted, info)
	change.ActivityOnly = true
	m.publishSessionCatalogEvent(change)
}

func sessionCatalogEventFromInfo(kind CatalogEventKind, info *Info) CatalogEvent {
	if info != nil && isSideLineage(info.Lineage) {
		return CatalogEvent{
			Name: CatalogEventNameSide, Kind: kind, ProfileID: info.ProfileID, WorkspaceID: info.WorkspaceID,
			SessionID: info.Lineage.ParentSessionID, SideSessionID: info.ID, Archived: info.ArchivedAt != nil,
		}
	}
	if !isPublicSessionCatalogInfo(info) {
		return CatalogEvent{}
	}
	return CatalogEvent{
		Name:        CatalogEventNameChanged,
		Kind:        kind,
		ProfileID:   strings.TrimSpace(info.ProfileID),
		WorkspaceID: strings.TrimSpace(info.WorkspaceID),
		SessionID:   strings.TrimSpace(info.ID),
		Archived:    info.ArchivedAt != nil,
	}
}

func catalogWakeEventType(eventType string) bool {
	switch eventType {
	case acp.EventTypePermission,
		acp.EventTypeClarify,
		acp.EventTypeDone,
		acp.EventTypeError,
		acp.EventTypeSyntheticReentry,
		acp.EventTypeToolCall,
		acp.EventTypeToolResult,
		acp.EventTypeRuntimeProgress,
		acp.EventTypeUserMessage:
		return true
	default:
		return false
	}
}

// PublishBrowserLoginAttention signals one committed child request to the parent.
// The child retains the pending interaction and its attention counters.
func (m *Manager) PublishBrowserLoginAttention(
	ctx context.Context,
	parent *Info,
	sourceSessionID string,
	at time.Time,
) {
	if !m.shouldPublishOperatorAttentionEvent(ctx, parent) {
		return
	}
	m.publishSessionCatalogEvent(sessionAttentionCatalogEvent(AttentionEvent{
		SessionID: parent.ID, SourceSessionID: sourceSessionID,
		ProfileID: parent.ProfileID, WorkspaceID: parent.WorkspaceID,
		From: BadgeForInfo(parent), To: BadgeWaitingForInput, Class: AttentionNeedsYou, At: at,
	}))
}

func sessionAttentionCatalogEvent(event AttentionEvent) CatalogEvent {
	cloned := event
	return CatalogEvent{
		Name:        CatalogEventNameAttention,
		ProfileID:   strings.TrimSpace(event.ProfileID),
		WorkspaceID: strings.TrimSpace(event.WorkspaceID),
		SessionID:   strings.TrimSpace(event.SessionID),
		Attention:   &cloned,
	}
}

// PublishInstanceMainChanged invalidates the session row using the committed instance identity.
func (m *Manager) PublishInstanceMainChanged(profileID, workspaceID, mainID string) {
	if mainID != "" {
		m.publishSessionCatalogEvent(CatalogEvent{
			Name: CatalogEventNameChanged, Kind: CatalogEventUpserted,
			ProfileID: profileID, WorkspaceID: workspaceID, SessionID: mainID,
		})
	}
}

func (m *Manager) PublishInstanceCatalogChanged(profileID, workspaceID, instanceID string) {
	m.publishSessionCatalogEvent(
		CatalogEvent{
			ProfileID:   profileID,
			WorkspaceID: workspaceID,
			InstanceID:  instanceID,
			Name:        "agent_instance.updated",
		},
	)
}

// PublishMCPAuthGrantRejected delivers a live notice to catalog subscribers without a session.
func (m *Manager) PublishMCPAuthGrantRejected(rejection mcpauth.GrantRejection) {
	m.publishSessionCatalogEvent(CatalogEvent{
		Name: CatalogEventNameMCPAuthGrantRejected, ProfileID: rejection.ProfileID,
		WorkspaceID: rejection.WorkspaceID, MCPAuthGrantRejection: &rejection,
	})
}
