package daemon

import (
	"context"
	"errors"
	"fmt"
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
	source importer.Source,
	journal *browserJournal,
) {
	if parts == nil {
		return
	}
	reports := browserLoginReports{
		outbox: sessionOperatorNoticeOutboxDependency(s.registry), journal: journal, logger: s.logger, now: time.Now,
	}
	b.logins = importer.New(ctx, importer.Config{
		Source:       source,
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

// browserLoginKeyAnswer keeps the answer of macOS for the home, because the Chrome key belongs to the macOS user.
type browserLoginKeyAnswer struct{ metadata browserLoginMetadata }

func (k browserLoginKeyAnswer) KeyGranted(ctx context.Context) (bool, error) {
	granted, _, err := readBrowserLoginFact(ctx, k.metadata, metadataBrowserLoginChromeKey)
	return granted, err
}

func (k browserLoginKeyAnswer) SetKeyGranted(ctx context.Context, granted bool) error {
	return writeBrowserLoginFact(ctx, k.metadata, metadataBrowserLoginChromeKey, granted)
}

// browserLoginReports makes each import visible, also one that a program started as the operator (ADR-005).
type browserLoginReports struct {
	outbox  session.OperatorNoticeOutbox
	journal *browserJournal
	logger  *slog.Logger
	now     func() time.Time
}

func (r browserLoginReports) report(ctx context.Context, event importer.Event) {
	sites := fmt.Sprintf("%d sites", event.Sites)
	if event.Sites == 1 {
		sites = "1 site"
	}
	// The app translates the kind and reads the number in the summary.
	entry := browser.JournalEntry{Kind: browserLoginImportKind, Summary: sites}
	title := "Chrome logins imported"
	switch event.Kind {
	case importer.EventSourceChanged:
		entry.Summary = sites + " from a different Chrome profile"
		title = "Logins imported from a different Chrome profile"
	case importer.EventRemoved:
		entry.Kind = browserLoginRemovalKind
		title = ""
	}
	if err := r.record(ctx, event, entry); err != nil {
		r.logger.WarnContext(ctx, "Cannot write the login import in the Journal.", "error", err)
	}
	if title == "" {
		return
	}
	body := "CompozyOS has the logins of " + sites + ". Agents can use them. To remove them, open Settings, Browser."
	if err := r.notify(ctx, event.ProfileID, title, body); err != nil {
		r.logger.WarnContext(ctx, "Cannot store the notice of the login import.", "error", err)
	}
}

// record writes in the User scope, because the logins belong to the CompozyOS profile and not to a project.
func (r browserLoginReports) record(ctx context.Context, event importer.Event, entry browser.JournalEntry) error {
	entry.TabTitle, entry.CreatedAt = "Chrome logins", r.now().UTC()
	return r.journal.Record(ctx, browser.Actor{
		Kind: browser.ActorHuman, ID: event.CallerID, ProfileID: event.ProfileID,
		WorkspaceID: workspaceaccess.UserSelector,
	}, &browser.TabSnapshot{TabID: browserLoginResource, BrowserProfile: "default"}, nil, entry)
}

func (r browserLoginReports) notify(ctx context.Context, profileID, title, body string) error {
	if r.outbox == nil {
		return errors.New("the notice outbox is unavailable")
	}
	id, err := store.NewID("onot") //nolint:misspell // Preserve the existing opaque notice ID prefix.
	if err != nil {
		return err
	}
	return r.outbox.EnqueueOperatorNotice(ctx, notifications.OperatorNotice{
		Kind: "browser_login_import", Resource: browserLoginResource, NotificationID: id, ProfileID: profileID,
		Title: title, Body: body, At: r.now().UTC(),
	})
}
