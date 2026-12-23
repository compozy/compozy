package chrome

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// supportedSchema is the only version with the host hash before each value. Older versions are more than two
// years old, and Chrome upgrades them at its start. Source: net/extras/sqlite/sqlite_persistent_cookie_store.cc.
const supportedSchema = 24

// windowsEpochOffset is the time from 1601 to 1970 in microseconds. Source: base/time/time.h.
const windowsEpochOffset = 11_644_473_600_000_000

// maxCookies is far above the limit of Chrome, which is 3,300 plus the partitioned cookies.
const maxCookies = 100_000

// row is one line of the cookies table. It still has the encrypted value.
type row struct {
	host, partition, name, value, path string
	encrypted                          []byte
	expires                            int64 // 0 for a session cookie
	sameSite                           int
	crossSite, secure, httpOnly        bool
}

func (r *row) expiry() time.Time {
	if r.expires == 0 {
		return time.Time{}
	}
	return time.UnixMicro(r.expires - windowsEpochOffset).UTC()
}

func (r *row) live(now time.Time) bool { return r.expires == 0 || r.expiry().After(now) }

// readRows opens the private copy with write access, so SQLite can recover its journal.
func readRows(ctx context.Context, path string) (rows []row, err error) {
	query := url.Values{"mode": {"rw"}}
	// A temporary file would leave the private folder.
	for _, pragma := range []string{"busy_timeout(1000)", "temp_store(MEMORY)", "trusted_schema(OFF)"} {
		query.Add("_pragma", pragma)
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, formatError(ctx, "open the copy", err)
	}
	db.SetMaxOpenConns(1)
	defer func() {
		if closeErr := db.Close(); closeErr != nil && err == nil {
			clearRows(rows)
			rows, err = nil, fmt.Errorf("chrome: close the copy: %w", closeErr)
		}
	}()
	if err := checkStore(ctx, db); err != nil {
		return nil, err
	}
	return queryRows(ctx, db)
}

func checkStore(ctx context.Context, db *sql.DB) error {
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err != nil {
		return formatError(ctx, "check the copy", err)
	}
	if result != "ok" {
		return fmt.Errorf("%w: the copy is damaged", ErrFormatUnknown)
	}
	var text string
	if err := db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'version'").Scan(&text); err != nil {
		return formatError(ctx, "read the schema version", err)
	}
	version, err := strconv.Atoi(text)
	if err != nil {
		return fmt.Errorf("%w: the schema version is not a number", ErrFormatUnknown)
	}
	if version != supportedSchema {
		return fmt.Errorf("%w: schema version %d", ErrFormatUnknown, version)
	}
	return nil
}

func queryRows(ctx context.Context, db *sql.DB) (rows []row, err error) {
	// The newest of two equal cookies comes last, so it wins in the destination.
	result, err := db.QueryContext(ctx, `SELECT host_key, top_frame_site_key, has_cross_site_ancestor, name, value,
		encrypted_value, path, expires_utc, is_secure, is_httponly, samesite
		FROM cookies ORDER BY last_update_utc, creation_utc LIMIT ?`, maxCookies+1)
	if err != nil {
		return nil, formatError(ctx, "query the cookies", err)
	}
	defer func() {
		err = errors.Join(err, result.Close())
		if err != nil {
			clearRows(rows)
			rows = nil
		}
	}()
	for result.Next() {
		var r row
		if err := result.Scan(
			&r.host, &r.partition, &r.crossSite, &r.name, &r.value, &r.encrypted, &r.path,
			&r.expires, &r.secure, &r.httpOnly, &r.sameSite,
		); err != nil {
			return rows, formatError(ctx, "read a cookie", err)
		}
		rows = append(rows, r)
	}
	if err := result.Err(); err != nil {
		return rows, formatError(ctx, "read the cookies", err)
	}
	if len(rows) > maxCookies {
		return rows, fmt.Errorf("%w: too many cookies", ErrFormatUnknown)
	}
	return rows, nil
}

func clearRows(rows []row) {
	for i := range rows {
		clear(rows[i].encrypted)
	}
}
