package daemon

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/notifications"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	browserLoginImportKind  = "login-import"
	browserLoginRemovalKind = "login-remove"
	// browserLoginResource opens the login settings from a notice. The Journal needs a tab, and an import has
	// none, so its entries also have this ID.
	browserLoginResource = "browser_logins"

	// The app translates a notice of the logins from its action.
	browserLoginImported      = "import"
	browserLoginSourceChanged = "source_change"
)

func (s *bootState) browserLoginService() core.BrowserLoginService {
	if s == nil || s.browser == nil || s.browser.logins == nil {
		return nil
	}
	return s.browser.logins
}

// startBrowserLogins connects the import to the browser. A daemon without the global database has no import.
func (s *bootState) startBrowserLogins(
	ctx context.Context,
	b *browserRuntime,
	parts *browserLogins,
	sources map[string]importer.Source,
	journal *browserJournal,
) {
	if parts == nil {
		return
	}
	reports := browserLoginReports{
		outbox: sessionOperatorNoticeOutboxDependency(s.registry), journal: journal, logger: s.logger, now: time.Now,
	}
	b.logins = importer.New(ctx, importer.Config{
		Sources:      sources,
		Records:      parts.store,
		Destinations: b.Manager,
		SignIns:      b.Manager,
		RecordKey:    parts.key,
		Gate:         parts.gate,
		KeyAnswer:    browserLoginKeyAnswer{parts.gate.metadata},
		Enabled: func() bool {
			cfg := s.browserConfig()
			return cfg.Enabled && cfg.CookieImportEnabled
		},
		Report: reports.report,
		Logger: s.logger,
	})
	b.logins.StartSync()
}

// disableKeychainPrompts turns the interaction of the Keychain off for the process, before any feature reads it.
func disableKeychainPrompts(ctx context.Context, system *macsec.System, logger *slog.Logger) {
	if err := system.DisablePrompts(ctx); err != nil && !errors.Is(err, macsec.ErrUnsupported) {
		logger.WarnContext(
			ctx,
			"Cannot turn off the Keychain prompts. Each later read turns them off again.",
			"error",
			err,
		)
	}
}

// loginImportSummary gives the coarse state to an agent and to the local operator only.
func (b *browserRuntime) loginImportSummary(
	ctx context.Context,
	a browser.Actor,
	remote bool,
) (*browser.LoginImportSummary, error) {
	local := a.Kind == browser.ActorAgent || a.Kind == browser.ActorHuman && a.IsOperator
	if b.logins == nil || remote || !local {
		return nil, nil
	}
	return b.logins.Summary(ctx, a.ProfileID)
}

// browserLoginKeyAnswer keeps the answer of macOS for the home, because the key of a browser belongs to the macOS user.
type browserLoginKeyAnswer struct{ metadata browserLoginMetadata }

func (k browserLoginKeyAnswer) KeyGranted(ctx context.Context, source string) (bool, error) {
	granted, _, err := readBrowserLoginFact(ctx, k.metadata, browserLoginKeyFact(source))
	return granted, err
}

func (k browserLoginKeyAnswer) SetKeyGranted(ctx context.Context, source string, granted bool) error {
	return writeBrowserLoginFact(ctx, k.metadata, browserLoginKeyFact(source), granted)
}

// browserLoginReports makes each import visible, also one that a program started as the operator (ADR-005).
type browserLoginReports struct {
	outbox  session.OperatorNoticeOutbox
	journal *browserJournal
	logger  *slog.Logger
	now     func() time.Time
}

func (r browserLoginReports) report(ctx context.Context, event importer.Event) {
	kind := browserLoginImportKind
	if event.Kind == importer.EventRemoved {
		kind = browserLoginRemovalKind
	}
	if err := r.record(ctx, event, kind); err != nil {
		r.logger.WarnContext(ctx, "Cannot write the login import in the Journal.", "error", err)
	}
	if event.Kind == importer.EventRemoved {
		return
	}
	if err := r.notify(ctx, event); err != nil {
		r.logger.WarnContext(ctx, "Cannot store the notice of the login import.", "error", err)
	}
}

// record writes in the User scope, because the logins belong to the CompozyOS profile and not to a project.
// The app has a label for the kind, so the entry has no summary.
func (r browserLoginReports) record(ctx context.Context, event importer.Event, kind string) error {
	tab := &browser.TabSnapshot{TabID: browserLoginResource, BrowserProfile: importer.DefaultDestination}
	return r.journal.Record(ctx, browser.Actor{
		Kind: browser.ActorHuman, ID: event.CallerID, ProfileID: event.ProfileID,
		WorkspaceID: workspaceaccess.UserSelector,
	}, tab, nil, browser.JournalEntry{
		Kind: kind, TabTitle: "Browser logins", CreatedAt: r.now().UTC(),
	})
}

// notify adds the facts that the app translates. The title and the body are for an app that does not know them.
func (r browserLoginReports) notify(ctx context.Context, event importer.Event) error {
	if r.outbox == nil {
		return errors.New("the notice outbox is unavailable")
	}
	id, err := store.NewID("onot") //nolint:misspell // Preserve the existing opaque notice ID prefix.
	if err != nil {
		return err
	}
	action, title := browserLoginImported, "Browser logins imported"
	if event.Kind == importer.EventSourceChanged {
		action, title = browserLoginSourceChanged, "Logins imported from a different source"
	}
	return r.outbox.EnqueueOperatorNotice(ctx, notifications.OperatorNotice{
		Kind: "browser_login_import", Action: action, Resource: browserLoginResource,
		NotificationID: id, ProfileID: event.ProfileID, Title: title,
		Body: "Agents can use these accounts. To remove them, open Settings, Browser.", At: r.now().UTC(),
	})
}
