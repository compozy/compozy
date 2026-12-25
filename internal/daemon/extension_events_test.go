package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	eventspkg "github.com/compozy/compozy/internal/events"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/notifications"
	"github.com/compozy/compozy/internal/retry"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestExtensionEventCallSitesUseCanonicalSafePayloads(t *testing.T) {
	t.Parallel()

	t.Run("Should emit exact secret keys plus the enable result count", func(t *testing.T) {
		t.Parallel()

		secret := "vault:extensions/global/kit/env/secret-material-must-not-leak"
		cases := []struct {
			name      string
			eventType string
			emit      func(*daemonExtensionService, actorpkg.Context) error
			want      map[string]any
		}{
			{
				name:      "Should emit the secrets-updated projection",
				eventType: eventspkg.ExtensionSecretsUpdated,
				emit: func(service *daemonExtensionService, actor actorpkg.Context) error {
					return service.recordExtensionSecretsUpdatedEvent(
						t.Context(),
						actor,
						extensionpkg.GlobalInstanceKey("kit"),
						contract.ExtensionSecretsPayload{BoundEnvKeys: []string{secret}},
					)
				},
				want: map[string]any{
					"extension_name": "kit", "workspace_id": "", "bound_count": float64(1),
				},
			},
			{
				name:      "Should emit the secrets-failed projection",
				eventType: eventspkg.ExtensionSecretsUpdateFailed,
				emit: func(service *daemonExtensionService, actor actorpkg.Context) error {
					return service.recordExtensionSecretsFailedEvent(
						t.Context(), actor, extensionpkg.InstanceKey{Name: "kit", WorkspaceID: "ws-1"},
					)
				},
				want: map[string]any{"extension_name": "kit", "workspace_id": "ws-1"},
			},
			{
				name:      "Should emit the enable-result projection",
				eventType: eventspkg.ExtensionEnabled,
				emit: func(service *daemonExtensionService, actor actorpkg.Context) error {
					return service.recordExtensionEnableEvents(
						t.Context(),
						actor,
						&contract.ExtensionEnableResult{
							Extension:         contract.ExtensionPayload{Name: "kit", LastError: secret},
							AutomationStarted: []string{"kit/alpha", "kit/beta"},
						},
					)
				},
				want: map[string]any{
					"extension_name": "kit", "automation_started_count": float64(2),
				},
			},
		}
		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()
				writer := &extensionEventRecorder{}
				service := &daemonExtensionService{
					eventWriter: writer,
					now:         func() time.Time { return time.Date(2026, 8, 2, 16, 0, 0, 0, time.UTC) },
				}
				actor, err := actorpkg.DeriveHumanContext("operator-1", actorpkg.OriginKindCLI, "cli")
				if err != nil {
					t.Fatalf("DeriveHumanActorContext() error = %v", err)
				}
				if err := testCase.emit(service, actor); err != nil {
					t.Fatalf("emit() error = %v", err)
				}
				got := writer.snapshot()
				if len(got) != 1 {
					t.Fatalf("event count = %d, want 1", len(got))
				}
				summary := got[0]
				if summary.Type != testCase.eventType {
					t.Fatalf("event type = %q, want %q", summary.Type, testCase.eventType)
				}
				if strings.Contains(string(summary.Content), secret) {
					t.Fatalf("event %s leaked secret material: %s", summary.Type, summary.Content)
				}
				var fields map[string]any
				if err := json.Unmarshal(summary.Content, &fields); err != nil {
					t.Fatalf("json.Unmarshal(%s) error = %v", summary.Type, err)
				}
				if !reflect.DeepEqual(fields, testCase.want) {
					t.Fatalf("event %s fields = %#v, want %#v", summary.Type, fields, testCase.want)
				}
			})
		}
	})

	t.Run("Should not emit a failure event for a deterministic validation refusal", func(t *testing.T) {
		t.Parallel()

		service, _ := newExtensionSecretsTestService(t, []string{"API_KEY"}, newExtensionSecretVaultFake())
		writer := &extensionEventRecorder{}
		service.eventWriter = writer
		actor, err := actorpkg.DeriveHumanContext("operator-1", actorpkg.OriginKindHTTP, "http")
		if err != nil {
			t.Fatalf("DeriveHumanActorContext() error = %v", err)
		}
		actor.ReadScope = store.ReadScope{ProfileID: store.DefaultProfileID}
		value := "secret-value"
		_, err = service.SetExtensionSecrets(
			testutil.Context(t),
			"kit",
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "UNDECLARED", Value: &value},
			}},
			actor,
		)
		if err == nil {
			t.Fatal("SetExtensionSecrets() error = nil, want validation refusal")
		}
		if !errors.Is(err, extensionpkg.ErrExtensionEnvBindingUndeclared) {
			t.Fatalf("SetExtensionSecrets() error = %v, want ErrExtensionEnvBindingUndeclared", err)
		}
		if events := writer.snapshot(); len(events) != 0 {
			t.Fatalf("validation refusal events = %#v, want none", events)
		}
	})

	t.Run("Should invalidate every workspace catalog after a global enable", func(t *testing.T) {
		t.Parallel()

		catalog := &recordingExtensionPaletteCatalog{}
		views := &recordingExtensionViewSessions{}
		service := &daemonExtensionService{
			eventWriter: &extensionEventRecorder{},
			paletteNotifier: &extensionPaletteNotifier{
				catalog: func() cmdpalette.Registry { return catalog },
				views:   func() cmdpalette.ViewSessionService { return views },
				workspaces: func(context.Context) ([]workspacepkg.Workspace, error) {
					return []workspacepkg.Workspace{{ID: "ws-a"}, {ID: "ws-b"}}, nil
				},
			},
		}
		actor, err := actorpkg.DeriveHumanContext("operator-1", actorpkg.OriginKindCLI, "cli")
		if err != nil {
			t.Fatalf("DeriveHumanActorContext() error = %v", err)
		}
		if err := service.recordExtensionEnableEvents(
			t.Context(), actor,
			&contract.ExtensionEnableResult{Extension: contract.ExtensionPayload{Name: "notes"}},
		); err != nil {
			t.Fatalf("recordExtensionEnableEvents() error = %v", err)
		}
		if !reflect.DeepEqual(catalog.workspaces, []cmdpalette.WorkspaceID{"ws-a", "ws-b"}) {
			t.Fatalf("notified workspaces = %#v, want ws-a and ws-b", catalog.workspaces)
		}
		if !reflect.DeepEqual(views.invalidations, []viewSessionInvalidation{
			{profileLens: cmdpalette.AggregateProfileLens(), workspace: "ws-a", extension: "notes"},
			{profileLens: cmdpalette.AggregateProfileLens(), workspace: "ws-b", extension: "notes"},
			{profileLens: cmdpalette.AggregateProfileLens(), extension: "notes"},
		}) {
			t.Fatalf("view invalidations = %#v, want notes in both workspaces and User scope", views.invalidations)
		}
	})

	t.Run("Should invalidate only the affected profile after profile enablement changes [IT-093]", func(t *testing.T) {
		t.Parallel()

		catalog := &recordingExtensionPaletteCatalog{}
		views := &recordingExtensionViewSessions{}
		notifier := &extensionPaletteNotifier{
			catalog: func() cmdpalette.Registry { return catalog },
			views:   func() cmdpalette.ViewSessionService { return views },
			workspaces: func(context.Context) ([]workspacepkg.Workspace, error) {
				return []workspacepkg.Workspace{{ID: "ws-a"}, {ID: "ws-b"}}, nil
			},
		}
		finance := cmdpalette.ScopedProfileLens("01ARZ3NDEKTSV4RRFFQ69G5FAV", "finance")
		if err := notifier.NotifyExtensionProfileChanged(
			t.Context(), "", "notes", finance,
		); err != nil {
			t.Fatalf("NotifyExtensionProfileChanged() error = %v", err)
		}
		if !reflect.DeepEqual(catalog.profileLenses, []cmdpalette.ProfileLens{finance, finance}) {
			t.Fatalf("catalog profile lenses = %#v, want finance only", catalog.profileLenses)
		}
		if !reflect.DeepEqual(views.invalidations, []viewSessionInvalidation{
			{profileLens: finance, workspace: "ws-a", extension: "notes"},
			{profileLens: finance, workspace: "ws-b", extension: "notes"},
			{profileLens: finance, extension: "notes"},
		}) {
			t.Fatalf("view invalidations = %#v, want finance in both workspaces and User scope", views.invalidations)
		}
	})

	t.Run("Should publish one supervisor notice when the profile becomes disabled", func(t *testing.T) {
		t.Parallel()
		outbox := &extensionNoticeRecorder{}
		recorder := &extensionEventRecorder{}
		sink := extensionPaletteLifecycleEventSink{
			primary: extensionLifecycleEventStoreSink{writer: recorder},
			outbox:  outbox,
		}
		event := extensionpkg.LifecycleEvent{
			Type:          eventspkg.ExtensionCrashLoopBackoff,
			ExtensionName: "notes",
			ProfileID:     "work",
		}
		if err := sink.RecordExtensionLifecycleEvent(t.Context(), event); err != nil {
			t.Fatal(err)
		}
		event.Type = eventspkg.ExtensionDisabled
		event.Reason = "restart_limit_reached"
		event.ConsecutiveFailures = 5
		if err := sink.RecordExtensionLifecycleEvent(t.Context(), event); err != nil {
			t.Fatal(err)
		}
		events := recorder.snapshot()
		if len(events) != 2 || events[1].ActorID != "supervisor" || events[1].ProfileID != "work" ||
			events[1].Type != eventspkg.ExtensionDisabled {
			t.Fatalf("events = %#v", events)
		}
		if len(outbox.notices) != 1 || outbox.notices[0].ProfileID != "work" || outbox.notices[0].Resource != "notes" {
			t.Fatalf("notices = %#v", outbox.notices)
		}
	})

	t.Run("Should invalidate only the failed profile on a workspace extension crash", func(t *testing.T) {
		t.Parallel()

		profile := cmdpalette.ScopedProfileLens("01ARZ3NDEKTSV4RRFFQ69G5FAV", "work")
		catalog := &recordingExtensionPaletteCatalog{}
		views := &recordingExtensionViewSessions{}
		sink := extensionPaletteLifecycleEventSink{notifier: &extensionPaletteNotifier{
			profileName: func(_ context.Context, id string) (string, error) {
				if id != string(profile.ID) {
					t.Fatalf("profile resolution = %s", id)
				}
				return profile.Name, nil
			},
			catalog: func() cmdpalette.Registry { return catalog },
			views:   func() cmdpalette.ViewSessionService { return views },
		}}
		if err := sink.RecordExtensionLifecycleEvent(t.Context(), extensionpkg.LifecycleEvent{
			Type: eventspkg.ExtensionCrashLoopBackoff, ExtensionName: "notes", WorkspaceID: "ws-a",
			ProfileID: string(profile.ID),
		}); err != nil {
			t.Fatalf("RecordExtensionLifecycleEvent(crash) error = %v", err)
		}
		if !reflect.DeepEqual(catalog.workspaces, []cmdpalette.WorkspaceID{"ws-a"}) {
			t.Fatalf("notified workspaces = %#v, want ws-a", catalog.workspaces)
		}
		if !reflect.DeepEqual(views.invalidations, []viewSessionInvalidation{{
			profileLens: profile, workspace: "ws-a", extension: "notes",
		}}) {
			t.Fatalf("view invalidations = %#v, want notes in ws-a", views.invalidations)
		}
	})

	t.Run("Should invalidate by ID before retrying failed crash profile name resolution", func(t *testing.T) {
		t.Parallel()
		lens := cmdpalette.ScopedProfileLens("01ARZ3NDEKTSV4RRFFQ69G5FAV", "work")
		catalog := &recordingExtensionPaletteCatalog{}
		views := &recordingExtensionViewSessions{}
		attempts := 0
		sink := extensionPaletteLifecycleEventSink{notifier: &extensionPaletteNotifier{
			profileRetry: retry.Policy{MaxAttempts: 2, Delay: func(retry.DelayInput) time.Duration { return 0 }},
			profileName: func(context.Context, string) (string, error) {
				attempts++
				if attempts == 1 {
					return "", errors.New("temporary profile lookup failure")
				}
				if len(views.invalidations) != 1 || len(catalog.workspaces) != 0 {
					t.Fatalf("retry ran before invalidating the view: %v, %v", views.invalidations, catalog.workspaces)
				}
				return lens.Name, nil
			},
			catalog: func() cmdpalette.Registry { return catalog },
			views:   func() cmdpalette.ViewSessionService { return views },
		}}
		err := sink.RecordExtensionLifecycleEvent(t.Context(), extensionpkg.LifecycleEvent{
			Type: eventspkg.ExtensionCrashLoopBackoff, ExtensionName: "notes", WorkspaceID: "ws-a",
			ProfileID: string(lens.ID),
		})
		if err != nil || attempts != 2 {
			t.Fatalf("crash notification = %v after %d profile lookups", err, attempts)
		}
		if !reflect.DeepEqual(views.invalidations, []viewSessionInvalidation{{
			profileLens: cmdpalette.ScopedProfileLens(lens.ID, ""), workspace: "ws-a", extension: "notes",
		}}) || !reflect.DeepEqual(catalog.profileLenses, []cmdpalette.ProfileLens{lens}) {
			t.Fatalf("invalidation or named catalog update = %v, %v", views.invalidations, catalog.profileLenses)
		}
	})
}

type recordingExtensionPaletteCatalog struct {
	cmdpalette.Registry
	workspaces    []cmdpalette.WorkspaceID
	profileLenses []cmdpalette.ProfileLens
}

type viewSessionInvalidation struct {
	profileLens cmdpalette.ProfileLens
	workspace   cmdpalette.WorkspaceID
	extension   string
}

type recordingExtensionViewSessions struct {
	cmdpalette.ViewSessionService
	invalidations []viewSessionInvalidation
}

func (s *recordingExtensionViewSessions) InvalidateInstance(
	_ context.Context,
	profileLens cmdpalette.ProfileLens,
	workspace cmdpalette.WorkspaceID,
	extension string,
	_ uint64,
) error {
	s.invalidations = append(s.invalidations, viewSessionInvalidation{
		profileLens: profileLens,
		workspace:   workspace,
		extension:   extension,
	})
	return nil
}

func (c *recordingExtensionPaletteCatalog) NotifyCatalogChanged(
	_ context.Context,
	profileLens cmdpalette.ProfileLens,
	workspaceID cmdpalette.WorkspaceID,
) error {
	c.workspaces = append(c.workspaces, workspaceID)
	c.profileLenses = append(c.profileLenses, profileLens)
	return nil
}

type extensionEventRecorder struct {
	events     []store.EventSummary
	writeCalls int
	batchCalls int
}

func (r *extensionEventRecorder) WriteEventSummary(_ context.Context, summary store.EventSummary) error {
	r.writeCalls++
	summary.Content = append([]byte(nil), summary.Content...)
	r.events = append(r.events, summary)
	return nil
}

func (r *extensionEventRecorder) WriteEventSummaries(
	_ context.Context,
	summaries []store.EventSummary,
) error {
	r.batchCalls++
	for _, summary := range summaries {
		summary.Content = append([]byte(nil), summary.Content...)
		r.events = append(r.events, summary)
	}
	return nil
}

func (r *extensionEventRecorder) ListEventSummaries(
	context.Context,
	store.EventSummaryQuery,
) ([]store.EventSummary, error) {
	return r.snapshot(), nil
}

func (r *extensionEventRecorder) snapshot() []store.EventSummary {
	return append([]store.EventSummary(nil), r.events...)
}

type extensionNoticeRecorder struct {
	notices []notifications.OperatorNotice
}

func (r *extensionNoticeRecorder) EnqueueOperatorNotice(_ context.Context, n notifications.OperatorNotice) error {
	r.notices = append(r.notices, n)
	return nil
}
