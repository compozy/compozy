package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// UpdateLogins changes the import and the logins of several browser profiles in one transaction. A nil list
// selects each browser profile that has a site row or a record. The callback decides with the rows that the
// transaction read. It must have no side effect, because a busy database runs it again, and it must get
// sealed values, because it has no key.
//
// The store rejects a stale import, generation or revision. It also deletes a record that no jar uses, and
// it counts the kept sites again.
func (d *BrowserLogins) UpdateLogins(
	ctx context.Context,
	profile string,
	browserProfiles []string,
	change func(browserdata.LoginState) (browserdata.LoginUpdate, error),
) error {
	err := store.ExecuteWrite(ctx, d.DB, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		state, err := loadLoginState(ctx, q, profile, browserProfiles)
		if err != nil {
			return err
		}
		update, err := change(state)
		if err != nil {
			return err
		}
		if update.Import != nil {
			if update.Import.ProfileID != profile {
				return browserdata.ErrLoginImportConflict
			}
			if err := saveBrowserLoginImport(ctx, q, *update.Import); err != nil {
				return err
			}
		}
		for browserProfile, writes := range update.Profiles {
			rows, ok := state.Profiles[browserProfile]
			if !ok || writes.Generation != rows.Generation {
				return browserdata.ErrBrowserProfileConflict
			}
			w := loginWriter{q: q, profile: profile, browserProfile: browserProfile, rows: rows}
			if err := w.apply(ctx, writes); err != nil {
				return err
			}
		}
		return q.RefreshBrowserLoginKeptCount(ctx, profile)
	})
	return browserLoginError("update logins", err)
}

func loadLoginState(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile string,
	browserProfiles []string,
) (browserdata.LoginState, error) {
	var state browserdata.LoginState
	var err error
	if state.Import, err = loadBrowserLoginImport(ctx, q, profile); err != nil {
		return state, err
	}
	if browserProfiles == nil {
		if browserProfiles, err = q.ListBrowserLoginProfiles(ctx, profile); err != nil {
			return state, err
		}
	}
	state.Profiles = make(map[string]browserdata.LoginRows, len(browserProfiles))
	for _, browserProfile := range browserProfiles {
		rows, err := loadLoginSites(ctx, q, profile, browserProfile)
		if err != nil {
			return state, err
		}
		revisions, err := q.ListBrowserLoginRevisions(ctx, sqlcgen.ListBrowserLoginRevisionsParams{
			ProfileID: profile, BrowserProfile: browserProfile,
		})
		if err != nil {
			return state, err
		}
		rows.Records = make([]browserdata.LoginRecord, len(revisions))
		for i, row := range revisions {
			rows.Records[i] = browserdata.LoginRecord{
				BrowserProfile: browserProfile,
				Site:           row.Site,
				Revision:       row.Revision,
				Fingerprint:    row.Fingerprint,
				SourceProfile:  row.SourceProfile,
				Generation:     row.ProfileGen,
				UpdatedAt:      row.UpdatedAt,
			}
		}
		state.Profiles[browserProfile] = rows
	}
	return state, nil
}

func loadLoginSites(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile, browserProfile string,
) (browserdata.LoginRows, error) {
	var rows browserdata.LoginRows
	owner, err := q.GetBrowserProfile(ctx, sqlcgen.GetBrowserProfileParams{ProfileID: profile, ID: browserProfile})
	if errors.Is(err, sql.ErrNoRows) {
		return rows, browserdata.ErrBrowserProfileConflict
	}
	if err != nil {
		return rows, err
	}
	rows.Generation = owner.ProfileGen
	sites, err := q.ListBrowserLoginSites(ctx, sqlcgen.ListBrowserLoginSitesParams{
		ProfileID: profile, BrowserProfile: browserProfile,
	})
	if err != nil {
		return rows, err
	}
	rows.Sites = browserLoginSites(sites)
	return rows, nil
}

type loginWriter struct {
	q                       *sqlcgen.Queries
	profile, browserProfile string
	rows                    browserdata.LoginRows
}

func (w loginWriter) apply(ctx context.Context, writes browserdata.LoginWrites) error {
	now := time.Now().UnixMilli()
	if err := w.putRecords(ctx, writes.PutRecords, now); err != nil {
		return err
	}
	for _, site := range writes.DropRecords {
		if err := w.q.DeleteBrowserLoginRecord(ctx, sqlcgen.DeleteBrowserLoginRecordParams{
			ProfileID: w.profile, BrowserProfile: w.browserProfile, Site: site,
		}); err != nil {
			return err
		}
	}
	if err := w.putSites(ctx, writes.PutSites, now); err != nil {
		return err
	}
	for _, site := range writes.DropSites {
		if err := w.owns(site); err != nil {
			return err
		}
		if err := w.q.DeleteBrowserLoginSite(ctx, sqlcgen.DeleteBrowserLoginSiteParams{
			ProfileID: w.profile, BrowserProfile: w.browserProfile, Runtime: string(site.Runtime), Site: site.Site,
		}); err != nil {
			return err
		}
	}
	return w.q.DeleteUnusedBrowserLoginRecords(ctx, sqlcgen.DeleteUnusedBrowserLoginRecordsParams{
		ProfileID: w.profile, BrowserProfile: w.browserProfile,
	})
}

// owns rejects a row of another browser profile, because the transaction did not read its generation.
func (w loginWriter) owns(site browserdata.LoginSite) error {
	if site.BrowserProfile != w.browserProfile || site.Site == "" {
		return errors.New("the site row belongs to another browser profile")
	}
	return nil
}

func (w loginWriter) putSites(ctx context.Context, sites []browserdata.LoginSite, now int64) error {
	for _, site := range sites {
		if err := w.owns(site); err != nil {
			return err
		}
		if err := w.q.UpsertBrowserLoginSite(ctx, sqlcgen.UpsertBrowserLoginSiteParams{
			ProfileID:      w.profile,
			BrowserProfile: w.browserProfile,
			Runtime:        string(site.Runtime),
			Site:           site.Site,
			Status:         string(site.Status),
			Replace:        loginFlag(site.Replace),
			UpdatedAt:      now,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (w loginWriter) putRecords(ctx context.Context, records []browserdata.LoginRecordWrite, now int64) error {
	current := make(map[string]browserdata.LoginRecord, len(w.rows.Records))
	for _, record := range w.rows.Records {
		current[record.Site] = record
	}
	for _, record := range records {
		stored := current[record.Site]
		if record.Expected != stored.Revision {
			return browserdata.ErrLoginRevisionConflict
		}
		fingerprint, source := record.Fingerprint, record.SourceProfile
		if fingerprint == nil {
			fingerprint, source = stored.Fingerprint, stored.SourceProfile
		}
		if record.Site == "" || record.Revision == "" || record.Revision == stored.Revision ||
			len(record.Sealed) == 0 || fingerprint == nil {
			return errors.New("a login record needs a site, a new revision, a sealed value and a fingerprint")
		}
		if err := w.q.UpsertBrowserLoginRecord(ctx, sqlcgen.UpsertBrowserLoginRecordParams{
			ProfileID:      w.profile,
			BrowserProfile: w.browserProfile,
			Site:           record.Site,
			Sealed:         record.Sealed,
			Revision:       record.Revision,
			Fingerprint:    fingerprint,
			SourceProfile:  source,
			ProfileGen:     w.rows.Generation,
			UpdatedAt:      now,
		}); err != nil {
			return err
		}
	}
	return nil
}

// LoseLoginRecords deletes every record after the record key is lost, and returns the CompozyOS profiles
// that had one. The key belongs to the home, so this is the only change that covers all profiles.
// The desktop jars keep their logins. The headless jars remove theirs before the next page load.
func (d *BrowserLogins) LoseLoginRecords(ctx context.Context) ([]string, error) {
	var owners []string
	err := store.ExecuteWrite(ctx, d.DB, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		now := time.Now().UnixMilli()
		var err error
		if owners, err = q.ListBrowserLoginRecordOwners(ctx); err != nil {
			return err
		}
		for _, profile := range owners {
			if err := q.DeleteProfileBrowserLoginRecords(ctx, profile); err != nil {
				return err
			}
			// A waiting site has nothing to receive without its record.
			if err := q.DeleteWaitingBrowserLoginSites(ctx, profile); err != nil {
				return err
			}
			if err := q.DetachBrowserLoginSites(ctx, sqlcgen.DetachBrowserLoginSitesParams{
				UpdatedAt: now, ProfileID: profile,
			}); err != nil {
				return err
			}
			if err := q.PauseBrowserLoginImportForLostKey(ctx, sqlcgen.PauseBrowserLoginImportForLostKeyParams{
				Now: now, ProfileID: profile,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return owners, browserLoginError("delete records of a lost key", err)
}

// dropBrowserProfileLogins runs in the transaction of a clear or a deletion. The jars lose all cookies,
// so no row can wait for them. The sync ends, and nothing returns without a new import.
func dropBrowserProfileLogins(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile, browserProfile string,
	now int64,
) error {
	records, err := q.DeleteBrowserProfileLoginRecords(ctx, sqlcgen.DeleteBrowserProfileLoginRecordsParams{
		ProfileID: profile, BrowserProfile: browserProfile,
	})
	if err != nil {
		return err
	}
	sites, err := q.DeleteBrowserProfileLoginSites(ctx, sqlcgen.DeleteBrowserProfileLoginSitesParams{
		ProfileID: profile, BrowserProfile: browserProfile,
	})
	if err != nil {
		return err
	}
	if records == 0 && sites == 0 {
		return nil
	}
	if err := q.StopBrowserLoginSync(ctx, sqlcgen.StopBrowserLoginSyncParams{
		Now: now, ProfileID: profile,
	}); err != nil {
		return err
	}
	return q.RefreshBrowserLoginKeptCount(ctx, profile)
}
