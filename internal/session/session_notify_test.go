package session

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/observe/attention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
)

func TestPublishOperatorNotification(t *testing.T) {
	t.Parallel()

	t.Run("Should charge a forwarded Goal notice to its stored owner only [IT-009]", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		main := createSession(t, h.harness)
		repo := h.db.Instances()
		parent, err := repo.Adopt(ctx, agentinstance.Instance{
			ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: main.AgentName,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, main.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		owner, _, err := repo.AdmitCreate(ctx, agentinstance.Instance{
			ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: "reviewer",
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		lineage := &store.SessionLineage{
			Kind:            store.LineageKindProvenance,
			ParentSessionID: main.ID,
			RootSessionID:   main.ID,
			SpawnDepth:      1,
		}
		goal := &Info{ID: "sess-goal", ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
			Type: SessionTypeUser, Lineage: lineage, SpendInstanceID: owner.ID}
		if err := h.db.RegisterSession(ctx, &store.SessionInfo{
			ID:              goal.ID,
			ProfileID:       goal.ProfileID,
			WorkspaceID:     h.workspaceID,
			AgentName:       owner.AgentName,
			State:           "active",
			SessionType:     "user",
			RuntimeStatus:   store.SessionRuntimeUnbound,
			SpendInstanceID: owner.ID,
			Lineage:         lineage,
		}); err != nil {
			t.Fatal(err)
		}
		lookup := func(context.Context, string) (*Info, error) { return goal, nil }
		if _, err := ResolveOperatorNotificationTarget(ctx, lookup, goal, ""); !errors.Is(err, ErrInvalidNotification) {
			t.Fatal(err)
		}
		var total int
		if err := h.db.DB().
			QueryRowContext(ctx, "SELECT count(*) FROM agent_notices").
			Scan(&total); err != nil ||
			total != 0 {
			t.Fatal(total, err)
		}
		target, err := ResolveOperatorNotificationTarget(ctx, lookup, main.Info(), goal.ID)
		if err != nil {
			t.Fatal(err)
		}
		sender, _ := newNotifyTestManager()
		WithSessionPromptAdmissionStore(h.db)(sender)
		WithOperatorNoticeOutbox(h.db)(sender)
		result, err := sender.PublishOperatorNotification(ctx, NotifyRequest{
			SessionID:          target.ID,
			RateLimitSessionID: main.ID,
			ProfileID:          target.ProfileID,
			WorkspaceID:        target.WorkspaceID,
			Title:              "Review",
		})
		if err != nil || result.Outcome != NotifyOutcomeNoClient {
			t.Fatal(result, err)
		}
		notice, err := repo.Notice(ctx, owner.ID, "ntf_test")
		if err != nil || !notice.Counted || notice.InstanceID != owner.ID {
			t.Fatal(notice, err)
		}
		if err := h.db.DB().QueryRowContext(ctx, "SELECT count(*) FROM agent_notices WHERE instance_id=?", parent.ID).
			Scan(&total); err != nil || total != 0 {
			t.Fatal(total, err)
		}
	})
	t.Run("Should count a direct notice offline and keep the excess out of the bell [IT-009]", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		main := createSession(t, h.harness)
		other := createSession(t, h.harness)
		instance, err := h.db.Instances().Adopt(ctx, agentinstance.Instance{
			ProfileID:         store.DefaultProfileID,
			AgentName:         main.AgentName,
			WorkspaceID:       h.workspaceID,
			PermissionCeiling: "{}",
			CreatedByKind:     "human",
		}, main.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		h.db.SetNoticePolicy(func() int { return 1 }, nil)
		sender, advance := newNotifyTestManager()
		WithSessionPromptAdmissionStore(h.db)(sender)
		WithOperatorNoticeOutbox(h.db)(sender)
		sender.newNotificationID = func() (string, error) { return store.NewID("ntf") }
		req := NotifyRequest{ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, SessionID: main.ID,
			RateLimitSessionID: main.ID, Title: "First"}
		if result, err := sender.PublishOperatorNotification(
			ctx,
			req,
		); err != nil ||
			result.Outcome != NotifyOutcomeNoClient {
			t.Fatal(result, err)
		}
		advance(NotificationRateWindow)
		req.Title = "  Second  "
		req.Body = "token=ghp_abcdefghijklmnopqrstuv"
		if result, err := sender.PublishOperatorNotification(
			ctx,
			req,
		); err != nil ||
			result.Outcome != NotifyOutcomeHeldDaily {
			t.Fatal(result, err)
		}
		cards, err := h.db.Instances().ListDayCards(ctx, instance.ID, 1)
		if err != nil || len(cards) != 1 || len(cards[0].Sections) != 1 || cards[0].Sections[0].Title != "Second" ||
			cards[0].Sections[0].Body != "token=[REDACTED]" {
			t.Fatal(cards, err)
		}
		scope := attention.Scope{
			ProfileID:  store.DefaultProfileID,
			ActorKind:  "operator",
			ActorID:    "operator",
			Population: "bell",
		}
		notices, err := sender.ListUnreadOperatorNotices(ctx, scope)
		if err != nil || len(notices) != 1 || notices[0].Title != "First" {
			t.Fatal(notices, err)
		}
		req.SessionID, req.RateLimitSessionID = other.ID, other.ID
		if result, err := sender.PublishOperatorNotification(
			ctx,
			req,
		); err != nil ||
			result.Outcome != NotifyOutcomeNoClient {
			t.Fatal(result, err)
		}
	})
	t.Run("Should sanitize and deliver to a live catalog subscriber", func(t *testing.T) {
		t.Parallel()
		manager, _ := newNotifyTestManager()
		events, cancel, err := manager.SubscribeSessionCatalogEvents(
			testutil.Context(t),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
		)
		if err != nil {
			t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
		}
		defer cancel()

		result, err := manager.PublishOperatorNotification(
			testutil.Context(t),
			NotifyRequest{ProfileID: store.DefaultProfileID,
				SessionID: "sess-notify", WorkspaceID: "ws-notify",
				Title: "  Dependency\n audit done  ",
				Body:  "  No\t blockers. token=ghp_abcdefghijklmnopqrstuv ",
			},
		)
		if err != nil {
			t.Fatalf("PublishOperatorNotification() error = %v", err)
		}
		if result.Outcome != NotifyOutcomeDelivered || result.RetryAfterMS != 0 {
			t.Fatalf("PublishOperatorNotification() = %#v, want delivered", result)
		}
		event := <-events
		if event.Name != CatalogEventNameOperatorNotification || event.OperatorNotification == nil {
			t.Fatalf("catalog event = %#v, want operator notification", event)
		}
		if event.OperatorNotification.Title != "Dependency audit done" ||
			event.OperatorNotification.Body != "No blockers. token=[REDACTED]" {
			t.Fatalf("notification = %#v, want sanitized text", event.OperatorNotification)
		}
	})

	t.Run("Should rate-limit parent escalations by caller session across child targets", func(t *testing.T) {
		t.Parallel()
		manager, _ := newNotifyTestManager()
		_, cancel, err := manager.SubscribeSessionCatalogEvents(
			testutil.Context(t),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
		)
		if err != nil {
			t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
		}
		defer cancel()

		first, err := manager.PublishOperatorNotification(testutil.Context(t), NotifyRequest{
			ProfileID:          store.DefaultProfileID,
			SessionID:          "sess-child-1",
			RateLimitSessionID: "sess-parent",
			WorkspaceID:        "ws-notify",
			Title:              "Child 1 needs approval",
		})
		if err != nil || first.Outcome != NotifyOutcomeDelivered {
			t.Fatalf("first escalation = %#v, %v; want delivered", first, err)
		}
		second, err := manager.PublishOperatorNotification(testutil.Context(t), NotifyRequest{
			ProfileID:          store.DefaultProfileID,
			SessionID:          "sess-child-2",
			RateLimitSessionID: "sess-parent",
			WorkspaceID:        "ws-notify",
			Title:              "Child 2 needs approval",
		})
		if err != nil || second.Outcome != NotifyOutcomeRateLimited || second.RetryAfterMS <= 0 {
			t.Fatalf("second escalation = %#v, %v; want rate-limited on caller", second, err)
		}
	})

	t.Run("Should keep offline notices across restart with an internal watcher", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), "global.db")
		writer, err := globaldb.OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := writer.Close(context.Background()); err != nil {
				t.Errorf("close writer database: %v", err)
			}
		})
		sender, _ := newNotifyTestManager()
		WithOperatorNoticeOutbox(writer)(sender)
		watcher, cancel, err := sender.SubscribeSessionCatalogEvents(ctx, CatalogScope{
			ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, ExcludeOperatorNotifications: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		result, err := sender.PublishOperatorNotification(ctx, NotifyRequest{
			SessionID: "sess-offline", ProfileID: store.DefaultProfileID,
			Title: "  Needs help  ", Body: "token=ghp_abcdefghijklmnopqrstuv",
		})
		if err != nil || result.Outcome != NotifyOutcomeNoClient {
			t.Fatalf("offline publish = %#v, %v; want no-client", result, err)
		}
		sender.publishSessionCatalogEvent(CatalogEvent{
			Name: CatalogEventNameChanged, ProfileID: store.DefaultProfileID, SessionID: "sess-offline",
		})
		if event := <-watcher; event.Name != CatalogEventNameChanged {
			t.Fatalf("internal watcher received %q, want catalog wake", event.Name)
		}
		if err := writer.Close(ctx); err != nil {
			t.Fatal(err)
		}

		reader, err := globaldb.OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reader.Close(context.Background()); err != nil {
				t.Errorf("close reopened database: %v", err)
			}
		})
		receiver, _ := newNotifyTestManager()
		WithOperatorNoticeOutbox(reader)(receiver)
		scope := attention.Scope{
			ProfileID: store.DefaultProfileID, ActorKind: "operator", ActorID: "operator", Population: "bell",
		}
		notices, err := receiver.ListUnreadOperatorNotices(ctx, scope)
		if err != nil || len(notices) != 1 {
			t.Fatalf("reopened notices = %#v, %v; want one", notices, err)
		}
		notice := notices[0]
		if notice.SessionID != "sess-offline" || notice.WorkspaceID != "" ||
			notice.Title != "Needs help" || notice.Body != "token=[REDACTED]" {
			t.Fatalf("queued notice = %#v", notice)
		}
		snapshot, _, err := reader.CaptureAttentionSnapshot(ctx, scope, []string{notice.NotificationID})
		if err != nil {
			t.Fatal(err)
		}
		if err := reader.AcknowledgeAttentionSnapshot(ctx, scope, snapshot, notice.NotificationID); err != nil {
			t.Fatal(err)
		}
		notices, err = receiver.ListUnreadOperatorNotices(ctx, scope)
		if err != nil || len(notices) != 0 {
			t.Fatalf("acknowledged notices = %#v, %v; want none", notices, err)
		}
	})

	t.Run("Should allow an immediate retry after the outbox rejects a notice", func(t *testing.T) {
		t.Parallel()
		manager, _ := newNotifyTestManager()
		writeErr := errors.New("outbox unavailable")
		outboxErr := writeErr
		var notices []OperatorNotification
		WithOperatorNoticeOutbox(notifyWriteStub{
			enqueue: func(_ context.Context, notice OperatorNotification) error {
				if outboxErr != nil {
					return outboxErr
				}
				notices = append(notices, notice)
				return nil
			},
		})(manager)
		req := NotifyRequest{SessionID: "sess-retry", ProfileID: store.DefaultProfileID, Title: "Needs help"}
		if _, err := manager.PublishOperatorNotification(t.Context(), req); !errors.Is(err, writeErr) {
			t.Fatalf("first publish error = %v, want %v", err, writeErr)
		}

		outboxErr = nil
		result, err := manager.PublishOperatorNotification(t.Context(), req)
		if err != nil || result.Outcome != NotifyOutcomeNoClient || len(notices) != 1 {
			t.Fatalf("retried publish = %#v, %v; retained notices = %#v", result, err, notices)
		}
	})

	t.Run("Should preserve a newer rate slot when an older outbox write fails", func(t *testing.T) {
		t.Parallel()
		manager, advance := newNotifyTestManager()
		writeErr := errors.New("delayed outbox failure")
		firstWriteStarted := make(chan struct{})
		firstWriteCanFinish := make(chan struct{})
		releaseFirstWrite := sync.OnceFunc(func() { close(firstWriteCanFinish) })
		defer releaseFirstWrite()
		WithOperatorNoticeOutbox(notifyWriteStub{
			enqueue: func(_ context.Context, notice OperatorNotification) error {
				if notice.Title == "First" {
					close(firstWriteStarted)
					<-firstWriteCanFinish
					return writeErr
				}
				return nil
			},
		})(manager)
		first := NotifyRequest{SessionID: "sess-concurrent", ProfileID: store.DefaultProfileID, Title: "First"}
		firstResult := make(chan error, 1)
		go func() {
			_, err := manager.PublishOperatorNotification(t.Context(), first)
			firstResult <- err
		}()
		select {
		case <-firstWriteStarted:
		case err := <-firstResult:
			t.Fatalf("first publish returned before reaching the outbox: %v", err)
		}
		advance(NotificationRateWindow)
		second := first
		second.Title = "Second"
		result, err := manager.PublishOperatorNotification(t.Context(), second)
		if err != nil || result.Outcome != NotifyOutcomeNoClient {
			t.Fatalf("second publish = %#v, %v; want no-client", result, err)
		}
		releaseFirstWrite()
		if err := <-firstResult; !errors.Is(err, writeErr) {
			t.Fatalf("first publish error = %v, want %v", err, writeErr)
		}

		third := first
		third.Title = "Third"
		result, err = manager.PublishOperatorNotification(t.Context(), third)
		if err != nil || result.Outcome != NotifyOutcomeRateLimited {
			t.Fatalf("third publish = %#v, %v; want rate-limited", result, err)
		}
	})

	t.Run("Should reject a title above the post-sanitize cap without publishing", func(t *testing.T) {
		t.Parallel()
		manager, _ := newNotifyTestManager()
		events, cancel, err := manager.SubscribeSessionCatalogEvents(
			testutil.Context(t),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
		)
		if err != nil {
			t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
		}
		defer cancel()
		_, err = manager.PublishOperatorNotification(
			testutil.Context(t),
			NotifyRequest{ProfileID: store.DefaultProfileID,
				SessionID: "sess-cap", WorkspaceID: "ws-cap", Title: strings.Repeat("x", 81),
			},
		)
		if !errors.Is(err, ErrInvalidNotification) || !strings.Contains(err.Error(), "80") {
			t.Fatalf("PublishOperatorNotification() error = %v, want title cap", err)
		}
		select {
		case event := <-events:
			t.Fatalf("unexpected catalog event = %#v", event)
		default:
		}
	})

	t.Run("Should rate limit the second send from one session", func(t *testing.T) {
		t.Parallel()
		manager, advance := newNotifyTestManager()
		first, err := manager.PublishOperatorNotification(
			testutil.Context(t),
			NotifyRequest{ProfileID: store.DefaultProfileID,
				SessionID: "sess-rate", WorkspaceID: "ws-rate", Title: "First",
			},
		)
		if err != nil || first.Outcome != NotifyOutcomeNoClient {
			t.Fatalf("first notification = %#v, error = %v", first, err)
		}
		advance(100 * time.Millisecond)
		second, err := manager.PublishOperatorNotification(
			testutil.Context(t),
			NotifyRequest{ProfileID: store.DefaultProfileID,
				SessionID: "sess-rate", WorkspaceID: "ws-rate", Title: "Second",
			},
		)
		if err != nil {
			t.Fatalf("second notification error = %v", err)
		}
		if second.Outcome != NotifyOutcomeRateLimited || second.RetryAfterMS != 900 {
			t.Fatalf("second notification = %#v, want rate-limited/900ms", second)
		}
	})

	t.Run("Should reject an empty sanitized title", func(t *testing.T) {
		t.Parallel()
		manager, _ := newNotifyTestManager()
		_, err := manager.PublishOperatorNotification(
			testutil.Context(t),
			NotifyRequest{ProfileID: store.DefaultProfileID,
				SessionID: "sess-empty", WorkspaceID: "ws-empty", Title: " \n\t ",
			},
		)
		if !errors.Is(err, ErrInvalidNotification) || !strings.Contains(err.Error(), "title is required") {
			t.Fatalf("PublishOperatorNotification() error = %v, want required title", err)
		}
	})

	for _, kind := range []string{"", NotifyKindHeartbeatSourceUnapproved, NotifyKindSuspiciousContent} {
		t.Run("Should deliver User-scope "+cmp.Or(kind, "ordinary")+" notifications as unmuted", func(t *testing.T) {
			t.Parallel()
			manager, _ := newNotifyTestManager()
			mutes := openManagerInputQueueStore(t)
			manager.attentionWorkspaceMutes = mutes
			events, cancel, err := manager.SubscribeSessionCatalogEvents(
				testutil.Context(t),
				CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
			)
			if err != nil {
				t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
			}
			defer cancel()
			result, err := manager.PublishOperatorNotification(
				testutil.Context(t),
				NotifyRequest{Kind: kind, ProfileID: store.DefaultProfileID, SessionID: "sess-user", Title: "User"},
			)
			if err != nil || result.Outcome != NotifyOutcomeDelivered {
				t.Fatalf("PublishOperatorNotification() = %#v, %v; want delivered", result, err)
			}
			event := <-events
			if event.OperatorNotification == nil || event.OperatorNotification.WorkspaceID != "" ||
				event.OperatorNotification.SessionID != "sess-user" {
				t.Fatalf("catalog event = %#v, want User-scope notification", event)
			}
		})
	}

	t.Run("Should suppress muted workspaces while retaining the rate counter", func(t *testing.T) {
		t.Parallel()
		manager, advance := newNotifyTestManager()
		const workspaceID = "ws_0123456789abcdef"
		manager.attentionWorkspaceMutes = notifyMuteReader{
			profileID:   store.DefaultProfileID,
			workspaceID: workspaceID,
			muted:       true,
		}
		events, cancel, err := manager.SubscribeSessionCatalogEvents(
			testutil.Context(t),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
		)
		if err != nil {
			t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
		}
		defer cancel()
		first, err := manager.PublishOperatorNotification(
			testutil.Context(t),
			NotifyRequest{ProfileID: store.DefaultProfileID,
				SessionID: "sess-muted", WorkspaceID: workspaceID, Title: "Muted",
			},
		)
		if err != nil || first.Outcome != NotifyOutcomeMutedWorkspace {
			t.Fatalf("muted notification = %#v, error = %v", first, err)
		}
		advance(100 * time.Millisecond)
		second, err := manager.PublishOperatorNotification(
			testutil.Context(t),
			NotifyRequest{ProfileID: store.DefaultProfileID,
				SessionID: "sess-muted", WorkspaceID: workspaceID, Title: "Still muted",
			},
		)
		if err != nil || second.Outcome != NotifyOutcomeRateLimited {
			t.Fatalf("second muted notification = %#v, error = %v", second, err)
		}
		select {
		case event := <-events:
			t.Fatalf("unexpected muted catalog event = %#v", event)
		default:
		}
	})
}

func newNotifyTestManager() (*Manager, func(time.Duration)) {
	now := time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC)
	manager := &Manager{
		catalogEvents:           newSessionCatalogBroadcaster(),
		notifyConfig:            compozyconfig.DefaultAttentionConfig(),
		attentionWorkspaceMutes: notifyMuteReader{},
		notifyLastBySession:     make(map[string]time.Time),
		newNotificationID:       func() (string, error) { return "ntf_test", nil },
		now:                     func() time.Time { return now },
	}
	return manager, func(delta time.Duration) { now = now.Add(delta) }
}

type notifyWriteStub struct {
	OperatorNoticeOutbox
	enqueue func(context.Context, OperatorNotification) error
}

func (s notifyWriteStub) EnqueueOperatorNotice(ctx context.Context, notice OperatorNotification) error {
	return s.enqueue(ctx, notice)
}

type notifyMuteReader struct {
	profileID   string
	workspaceID string
	muted       bool
}

func (r notifyMuteReader) IsAttentionWorkspaceMuted(
	_ context.Context,
	profileID string,
	workspaceID string,
) (bool, error) {
	return r.muted && profileID == r.profileID && workspaceID == r.workspaceID, nil
}

func TestApprovalExpiryNotification(t *testing.T) {
	t.Parallel()
	for _, muted := range []bool{false, true} {
		name := "Should publish every expiry with action and resource"
		if muted {
			name = "Should respect workspace mutes on expiry"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			manager, _ := newNotifyTestManager()
			manager.attentionWorkspaceMutes = notifyMuteReader{
				profileID:   store.DefaultProfileID,
				workspaceID: "ws-expiry",
				muted:       muted,
			}
			events, cancel, err := manager.SubscribeSessionCatalogEvents(t.Context(),
				CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true})
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			current := &Session{ID: "expiry", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-expiry"}
			event := (acp.AgentEvent{Type: acp.EventTypePermission, Action: "edit", Resource: "docs/guide.md",
				Decision: "reject_once"}).WithResolvedBy("timeout")
			for range 2 {
				manager.notifyManagedPromptEvent(t.Context(), current, nil, event)
				select {
				case received := <-events:
					if muted {
						t.Fatalf("muted expiry published: %+v", received)
					}
					notification := received.OperatorNotification
					if notification == nil || notification.Kind != "approval_expired" ||
						notification.Title != "Approval expired" || notification.Action != "edit" ||
						notification.Resource != "docs/guide.md" {
						t.Fatalf("expiry notification=%+v", notification)
					}
				default:
					if !muted {
						t.Fatal("expiry notification missing")
					}
				}
			}
		})
	}

	t.Run("Should suppress expiry notifications for child and subagent sessions", func(t *testing.T) {
		t.Parallel()
		manager, _ := newNotifyTestManager()
		events, cancel, err := manager.SubscribeSessionCatalogEvents(t.Context(),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true})
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		event := (acp.AgentEvent{
			Type: acp.EventTypePermission, Action: "edit", Resource: "docs/guide.md", Decision: "reject_once",
		}).WithResolvedBy("timeout")
		suppressed := []*Session{
			{
				ID: "child-expiry", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-expiry",
				Lineage: &store.SessionLineage{ParentSessionID: "parent-1", Kind: store.LineageKindSpawn},
			},
			{
				ID: "subagent-expiry", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-expiry",
				Lineage: &store.SessionLineage{
					ParentSessionID: "parent-1", Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole,
				},
			},
		}
		for _, current := range suppressed {
			manager.notifyManagedPromptEvent(t.Context(), current, nil, event)
		}
		select {
		case received := <-events:
			t.Fatalf("suppressed child/subagent expiry published: %+v", received)
		default:
		}
	})
}

func TestResolveOperatorNotificationTarget(t *testing.T) {
	t.Parallel()

	parent := &Info{ID: "sess-parent", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1"}
	sessions := map[string]*Info{
		"sess-parent": parent,
		"sess-child": {
			ID: "sess-child", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			Lineage: &store.SessionLineage{ParentSessionID: "sess-parent", Kind: store.LineageKindSpawn},
		},
		"sess-grandchild": {
			ID: "sess-grandchild", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			Lineage: &store.SessionLineage{ParentSessionID: "sess-child", Kind: store.LineageKindSpawn},
		},
		"sess-triage": {
			ID: "sess-triage", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			Type:    SessionTypeTriage,
			Lineage: &store.SessionLineage{ParentSessionID: "sess-parent", Kind: store.LineageKindSpawn},
		},
		"sess-other-ws": {
			ID: "sess-other-ws", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-2",
			Lineage: &store.SessionLineage{ParentSessionID: "sess-parent", Kind: store.LineageKindSpawn},
		},
		"sess-other-ws-child": {
			ID: "sess-other-ws-child", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			Lineage: &store.SessionLineage{ParentSessionID: "sess-other-ws", Kind: store.LineageKindSpawn},
		},
		"sess-cycle-a": {
			ID: "sess-cycle-a", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			Lineage: &store.SessionLineage{ParentSessionID: "sess-cycle-b", Kind: store.LineageKindSpawn},
		},
		"sess-cycle-b": {
			ID: "sess-cycle-b", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			Lineage: &store.SessionLineage{ParentSessionID: "sess-cycle-a", Kind: store.LineageKindSpawn},
		},
		"sess-subagent": {
			ID: "sess-subagent", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			Lineage: &store.SessionLineage{
				ParentSessionID: "sess-parent", Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole,
			},
		},
		"sess-side": {
			ID: "sess-side", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			Lineage: &store.SessionLineage{ParentSessionID: "sess-parent", Kind: store.LineageKindSide},
		},
		"sess-side-subagent": {
			ID: "sess-side-subagent", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
			Lineage: &store.SessionLineage{
				ParentSessionID: "sess-side", Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole,
			},
		},
	}
	lookup := func(_ context.Context, id string) (*Info, error) {
		info, ok := sessions[id]
		if !ok {
			return nil, ErrSessionNotFound
		}
		return info, nil
	}

	t.Run("Should allow root caller and public same-scope descendants", func(t *testing.T) {
		t.Parallel()
		for _, targetID := range []string{"", "sess-parent", "sess-child", "sess-grandchild"} {
			got, err := ResolveOperatorNotificationTarget(t.Context(), lookup, parent, targetID)
			if err != nil {
				t.Fatalf("ResolveOperatorNotificationTarget(%q) error = %v", targetID, err)
			}
			wantID := cmp.Or(targetID, parent.ID)
			if got.ID != wantID {
				t.Fatalf("ResolveOperatorNotificationTarget(%q) = %q, want %q", targetID, got.ID, wantID)
			}
		}
	})

	t.Run("Should reject child and subagent callers directly notifying operator", func(t *testing.T) {
		t.Parallel()
		for _, caller := range []*Info{sessions["sess-child"], sessions["sess-subagent"]} {
			_, err := ResolveOperatorNotificationTarget(t.Context(), lookup, caller, "")
			if !errors.Is(err, ErrInvalidNotification) {
				t.Fatalf("caller %q error = %v, want ErrInvalidNotification", caller.ID, err)
			}
		}
	})

	t.Run("Should reject non-public, cross-workspace, and cyclic targets", func(t *testing.T) {
		t.Parallel()
		for _, targetID := range []string{
			"sess-triage", "sess-other-ws", "sess-other-ws-child", "sess-cycle-a", "sess-missing",
			"sess-side", "sess-side-subagent",
		} {
			_, err := ResolveOperatorNotificationTarget(t.Context(), lookup, parent, targetID)
			if !errors.Is(err, ErrInvalidNotification) {
				t.Fatalf("target %q error = %v, want ErrInvalidNotification", targetID, err)
			}
		}
	})
}

func TestUserScopeSourceNotification(t *testing.T) {
	t.Run("Should leave the ordinary notification window unchanged for source notices", func(t *testing.T) {
		t.Parallel()
		manager, advance := newNotifyTestManager()
		req := NotifyRequest{
			Kind:        NotifyKindHeartbeatSourceUnapproved,
			SessionID:   "sess-source",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "ws-source",
			Title:       "Approval",
		}
		for range 2 {
			result, err := manager.PublishOperatorNotification(t.Context(), req)
			if err != nil || result.Outcome == NotifyOutcomeRateLimited {
				t.Fatalf("result=%+v err=%v", result, err)
			}
		}
		req.Kind = ""
		result, err := manager.PublishOperatorNotification(t.Context(), req)
		if err != nil || result.Outcome == NotifyOutcomeRateLimited {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		advance(100 * time.Millisecond)
		req.Kind = NotifyKindHeartbeatSourceUnapproved
		if _, err := manager.PublishOperatorNotification(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		advance(950 * time.Millisecond)
		req.Kind = ""
		result, err = manager.PublishOperatorNotification(t.Context(), req)
		if err != nil || result.Outcome == NotifyOutcomeRateLimited {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	})
	t.Run("Should allow user scoped source approval notices", func(t *testing.T) {
		t.Parallel()
		manager, _ := newNotifyTestManager()
		notice, err := manager.sanitizedOperatorNotification(
			NotifyRequest{
				Kind:      "heartbeat_source_unapproved",
				SessionID: "sess-source",
				ProfileID: "default",
				Title:     "Check-in script needs approval",
			},
		)
		if err != nil || notice.WorkspaceID != "" || notice.Kind != "heartbeat_source_unapproved" {
			t.Fatalf("notice=%+v err=%v", notice, err)
		}
	})
}
