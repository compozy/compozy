package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// BrowserLogins stores the browser login import: its state, the site status per jar and the sealed records.
// Every method that takes a profile ID reads and changes only the rows of that CompozyOS profile.
type BrowserLogins struct{ DB, ReadDB *sql.DB }

func browserLoginError(op string, err error) error {
	if err != nil {
		return fmt.Errorf("browser logins: %s: %w", op, err)
	}
	return nil
}

func loginFlag(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func browserLoginImport(row sqlcgen.BrowserLoginImport) (browserdata.LoginImport, error) {
	var sites []string
	if err := json.Unmarshal([]byte(row.ChosenSites), &sites); err != nil {
		return browserdata.LoginImport{}, fmt.Errorf("decode the chosen sites: %w", err)
	}
	if len(sites) == 0 {
		sites = nil
	}
	return browserdata.LoginImport{
		ProfileID:         row.ProfileID,
		Source:            row.Source,
		SourceProfile:     row.SourceProfile,
		SourceProfileName: row.SourceProfileName,
		AllSites:          row.AllSites == 1,
		Sites:             sites,
		KeepInSync:        row.KeepInSync == 1,
		State:             browserdata.LoginImportState(row.State),
		PausedReason:      browserdata.LoginPausedReason(row.PausedReason),
		LastErrorCode:     row.LastErrorCode,
		KeptCount:         row.KeptCount,
		OfferDismissedAt:  row.OfferDismissedAt,
		LastSyncedAt:      row.LastSyncedAt,
		CreatedAt:         row.CreatedAt,
		UpdatedAt:         row.UpdatedAt,
	}, nil
}

func browserLoginSites(rows []sqlcgen.BrowserLoginImportSite) []browserdata.LoginSite {
	out := make([]browserdata.LoginSite, len(rows))
	for i, row := range rows {
		out[i] = browserdata.LoginSite{
			BrowserProfile: row.BrowserProfile,
			Runtime:        browserdata.LoginRuntime(row.Runtime),
			Site:           row.Site,
			Status:         browserdata.LoginSiteStatus(row.Status),
			Replace:        row.Replace == 1,
			UpdatedAt:      row.UpdatedAt,
		}
	}
	return out
}

// LoginImport returns the import of a CompozyOS profile. A profile with no row has the state "none" and
// UpdatedAt 0, which SaveLoginImport accepts for the first write.
func (d *BrowserLogins) LoginImport(ctx context.Context, profile string) (browserdata.LoginImport, error) {
	row, err := loadBrowserLoginImport(ctx, sqlcgen.New(d.ReadDB), profile)
	return row, browserLoginError("read import", err)
}

func loadBrowserLoginImport(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile string,
) (browserdata.LoginImport, error) {
	row, err := q.GetBrowserLoginImport(ctx, profile)
	if errors.Is(err, sql.ErrNoRows) {
		return browserdata.LoginImport{ProfileID: profile, State: browserdata.LoginImportNone}, nil
	}
	if err != nil {
		return browserdata.LoginImport{}, err
	}
	return browserLoginImport(row)
}

// ActiveLoginImports returns each import with an active sync, in all CompozyOS profiles. The sync loop owns it.
func (d *BrowserLogins) ActiveLoginImports(ctx context.Context) ([]browserdata.LoginImport, error) {
	rows, err := sqlcgen.New(d.ReadDB).ListActiveBrowserLoginImports(ctx)
	if err != nil {
		return nil, browserLoginError("list active imports", err)
	}
	out := make([]browserdata.LoginImport, len(rows))
	for i, row := range rows {
		if out[i], err = browserLoginImport(row); err != nil {
			return nil, browserLoginError("list active imports", err)
		}
	}
	return out, nil
}

// SaveLoginImport writes the import if nobody changed it after the caller read it, and returns the stored row.
func (d *BrowserLogins) SaveLoginImport(
	ctx context.Context,
	row browserdata.LoginImport,
) (browserdata.LoginImport, error) {
	var saved browserdata.LoginImport
	err := store.ExecuteWrite(ctx, d.DB, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		if err := saveBrowserLoginImport(ctx, q, row); err != nil {
			return err
		}
		if err := q.RefreshBrowserLoginKeptCount(ctx, row.ProfileID); err != nil {
			return err
		}
		var err error
		saved, err = loadBrowserLoginImport(ctx, q, row.ProfileID)
		return err
	})
	return saved, browserLoginError("save import", err)
}

func validateLoginImport(row browserdata.LoginImport) error {
	if row.ProfileID == "" {
		return errors.New("a CompozyOS profile is required")
	}
	if (row.State == browserdata.LoginImportPaused) != (row.PausedReason != "") {
		return errors.New("only a paused import has a reason")
	}
	if row.State == browserdata.LoginImportActive && !row.KeepInSync {
		return errors.New("an active import must keep in sync")
	}
	if row.AllSites && len(row.Sites) > 0 {
		return errors.New("an import of all sites has no site list")
	}
	return nil
}

func saveBrowserLoginImport(ctx context.Context, q *sqlcgen.Queries, row browserdata.LoginImport) error {
	if err := validateLoginImport(row); err != nil {
		return err
	}
	// A nil list must be an empty array in the column.
	sites, err := json.Marshal(append([]string{}, row.Sites...))
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	var changed int64
	if row.UpdatedAt == 0 {
		changed, err = q.InsertBrowserLoginImport(ctx, sqlcgen.InsertBrowserLoginImportParams{
			ProfileID:         row.ProfileID,
			Source:            row.Source,
			SourceProfile:     row.SourceProfile,
			SourceProfileName: row.SourceProfileName,
			AllSites:          loginFlag(row.AllSites),
			ChosenSites:       string(sites),
			KeepInSync:        loginFlag(row.KeepInSync),
			State:             string(row.State),
			PausedReason:      string(row.PausedReason),
			LastErrorCode:     row.LastErrorCode,
			OfferDismissedAt:  row.OfferDismissedAt,
			LastSyncedAt:      row.LastSyncedAt,
			Now:               now,
		})
	} else {
		changed, err = q.UpdateBrowserLoginImport(ctx, sqlcgen.UpdateBrowserLoginImportParams{
			Source:            row.Source,
			SourceProfile:     row.SourceProfile,
			SourceProfileName: row.SourceProfileName,
			AllSites:          loginFlag(row.AllSites),
			ChosenSites:       string(sites),
			KeepInSync:        loginFlag(row.KeepInSync),
			State:             string(row.State),
			PausedReason:      string(row.PausedReason),
			LastErrorCode:     row.LastErrorCode,
			OfferDismissedAt:  row.OfferDismissedAt,
			LastSyncedAt:      row.LastSyncedAt,
			Now:               now,
			ProfileID:         row.ProfileID,
			ExpectedUpdatedAt: row.UpdatedAt,
		})
	}
	if err != nil {
		return err
	}
	if changed != 1 {
		return browserdata.ErrLoginImportConflict
	}
	return nil
}

// LoginSites returns the site status of one browser profile. An empty browser profile means all of them.
func (d *BrowserLogins) LoginSites(
	ctx context.Context,
	profile, browserProfile string,
) ([]browserdata.LoginSite, error) {
	q := sqlcgen.New(d.ReadDB)
	var rows []sqlcgen.BrowserLoginImportSite
	var err error
	if browserProfile == "" {
		rows, err = q.ListProfileBrowserLoginSites(ctx, profile)
	} else {
		rows, err = q.ListBrowserLoginSites(ctx, sqlcgen.ListBrowserLoginSitesParams{
			ProfileID: profile, BrowserProfile: browserProfile,
		})
	}
	if err != nil {
		return nil, browserLoginError("list sites", err)
	}
	return browserLoginSites(rows), nil
}

// Logins returns the rows of one browser profile from one snapshot. The records include the sealed value,
// and a record of another generation is left out.
func (d *BrowserLogins) Logins(
	ctx context.Context,
	profile, browserProfile string,
) (rows browserdata.LoginRows, err error) {
	const op = "read logins"
	tx, err := d.ReadDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return rows, browserLoginError(op, err)
	}
	defer func() { joinCleanupError(&err, rollbackTx(tx, op)) }()
	q := sqlcgen.New(tx)
	if rows, err = loadLoginSites(ctx, q, profile, browserProfile); err != nil {
		return rows, browserLoginError(op, err)
	}
	records, err := q.ListBrowserLoginRecords(ctx, sqlcgen.ListBrowserLoginRecordsParams{
		ProfileID: profile, BrowserProfile: browserProfile,
	})
	if err != nil {
		return rows, browserLoginError(op, err)
	}
	rows.Records = make([]browserdata.LoginRecord, len(records))
	for i, row := range records {
		rows.Records[i] = browserdata.LoginRecord{
			BrowserProfile: row.BrowserProfile,
			Site:           row.Site,
			Sealed:         row.Sealed,
			Revision:       row.Revision,
			Fingerprint:    row.Fingerprint,
			SourceProfile:  row.SourceProfile,
			Generation:     row.ProfileGen,
			UpdatedAt:      row.UpdatedAt,
		}
	}
	return rows, nil
}

// LoginState returns the import and each browser profile that has a site row or a record, from one snapshot. The
// records have no sealed value.
func (d *BrowserLogins) LoginState(ctx context.Context, profile string) (state browserdata.LoginState, err error) {
	const op = "read state"
	tx, err := d.ReadDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return state, browserLoginError(op, err)
	}
	defer func() { joinCleanupError(&err, rollbackTx(tx, op)) }()
	state, err = loadLoginState(ctx, sqlcgen.New(tx), profile, nil)
	return state, browserLoginError(op, err)
}

// HasLoginRecords says if any CompozyOS profile has a record, so a missing key means a lost key.
func (d *BrowserLogins) HasLoginRecords(ctx context.Context) (bool, error) {
	owners, err := sqlcgen.New(d.ReadDB).ListBrowserLoginRecordOwners(ctx)
	return len(owners) > 0, browserLoginError("list record owners", err)
}

// LoginCounts returns the numbers of the status. Imported sites and kept sites can overlap between jars.
func (d *BrowserLogins) LoginCounts(ctx context.Context, profile string) (browserdata.LoginCounts, error) {
	q := sqlcgen.New(d.ReadDB)
	sites, err := q.CountBrowserLoginSites(ctx, profile)
	if err != nil {
		return browserdata.LoginCounts{}, browserLoginError("count sites", err)
	}
	jars, err := q.ListPendingBrowserLoginJars(ctx, profile)
	if err != nil {
		return browserdata.LoginCounts{}, browserLoginError("list pending jars", err)
	}
	counts := browserdata.LoginCounts{Sites: sites}
	for _, row := range jars {
		jar := browserdata.LoginJar{BrowserProfile: row.BrowserProfile, Runtime: browserdata.LoginRuntime(row.Runtime)}
		if row.Receives == 1 {
			counts.Pending = append(counts.Pending, jar)
		}
		if row.Removes == 1 {
			counts.Removing = append(counts.Removing, jar)
		}
	}
	return counts, nil
}
