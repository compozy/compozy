package agentimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // Register the driver for read-only imports.
)

const (
	openClawDatabase = "state/openclaw.sqlite"
	openBotDatabase  = "openbot.db"
)

var errSnapshotChanged = errors.New("source database changed during the copy")

func isDatabaseFile(path string) bool {
	base := strings.TrimSuffix(path, walSuffix)
	return base == openClawDatabase || base == openBotDatabase
}

// SQLite can open auxiliary files on its own, even in read-only mode.
// Give it only a private snapshot of the database and committed WAL frames.
// Never copy the live shared memory index. SQLite reconstructs it privately.
func (r *reader) database(path string, read func(*projection)) {
	r.readSnapshot(path, (*reader).snapshot, read)
}

// Attempts use separate directories and digests. Only a stable copy can
// contribute bytes to the preview or deliver rows to the product reader.
func (r *reader) readSnapshot(path string, copyFiles func(*reader, string, string) bool, read func(*projection)) {
	if r.err != nil {
		return
	}
	for range 3 {
		attempt := *r
		attempt.sum = sha256.New()
		attempt.databaseAttempt(path, copyFiles, read)
		r.files = attempt.files
		if errors.Is(attempt.err, errSnapshotChanged) {
			continue
		}
		r.err, r.remaining = attempt.err, attempt.remaining
		if _, err := r.sum.Write(attempt.sum.Sum(nil)); err != nil {
			r.err = ErrInvalid
		}
		return
	}
	r.err = ErrUnavailable
}

func (r *reader) databaseAttempt(path string, copyFiles func(*reader, string, string) bool, read func(*projection)) {
	dir, err := os.MkdirTemp("", "compozy-import-")
	if err != nil {
		r.err = ErrUnavailable
		return
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			r.err = ErrUnavailable
		}
	}()
	name := filepath.Join(dir, "snapshot.db")
	if !copyFiles(r, path, name) {
		return
	}
	uri := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(name),
		RawQuery: "mode=ro&_pragma=trusted_schema(OFF)&_pragma=query_only(ON)",
	}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		r.err = ErrInvalid
		return
	}
	defer closeImportFile(db)
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second)
	defer cancel()
	p := projection{db: db, ctx: ctx, remaining: r.remaining}
	read(&p)
	r.remaining = p.remaining
	if p.err != nil {
		r.err = ErrInvalid
	}
}

// Stream the snapshot through the already verified descriptor. A checkpoint
// or WAL rotation during a copy invalidates this pass instead of mixing pages.
func (r *reader) snapshot(path, name string) bool {
	db := r.open(path)
	if db == nil {
		return false
	}
	defer closeImportFile(db)
	before, err := db.Stat()
	if err != nil {
		r.err = ErrInvalid
		return false
	}
	if !r.copyDatabaseFile(db, path, name) {
		return false
	}
	if wal := r.open(path + walSuffix); wal != nil {
		defer closeImportFile(wal)
		if !r.copyDatabaseFile(wal, path+walSuffix, name+walSuffix) {
			return false
		}
	}
	// A checkpoint can also happen between the two copies.
	return r.unchanged(db, before)
}

func (r *reader) copyDatabaseFile(f *os.File, path, destination string) bool {
	before, err := f.Stat()
	if err != nil || before.Size() > 512<<20 {
		r.err = ErrInvalid
		return false
	}
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		r.err = ErrUnavailable
		return false
	}
	digest := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, digest), io.LimitReader(f, before.Size()))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		r.err = ErrInvalid
		return false
	}
	if !r.unchanged(f, before) {
		return false
	}
	if n != before.Size() {
		r.err = ErrInvalid
		return false
	}
	if _, err := fmt.Fprintf(r.sum, "%d:%s:%x", len(path), path, digest.Sum(nil)); err != nil {
		r.err = ErrInvalid
		return false
	}
	return true
}

type projection struct {
	db        *sql.DB
	ctx       context.Context
	err       error
	remaining int
}

// All identifiers come from the readers' constant lists. Never substitute an
// identifier from sqlite_schema. Omit absent columns of older versions.
func (p *projection) selectColumns(table string, columns []string) []string {
	if p.err != nil {
		return nil
	}
	var ddl string
	err := p.db.QueryRowContext(p.ctx, "SELECT sql FROM sqlite_schema WHERE type='table' AND name=?", table).Scan(&ddl)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || !strings.HasPrefix(strings.ToUpper(ddl), "CREATE TABLE ") {
		p.err = ErrInvalid
		return nil
	}
	fields, err := p.db.QueryContext(p.ctx, "SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		p.err = err
		return nil
	}
	available := map[string]bool{}
	for fields.Next() {
		var name string
		if err = fields.Scan(&name); err != nil {
			break
		}
		available[name] = true
	}
	if p.err = errors.Join(err, fields.Err(), fields.Close()); p.err != nil {
		return nil
	}
	var selected []string
	for _, key := range columns {
		if available[key] {
			selected = append(selected, key)
		}
	}
	return selected
}

func (p *projection) rows(table string, columns ...string) []map[string]string {
	selected := p.selectColumns(table, columns)
	if len(selected) == 0 {
		return nil
	}
	//nolint:gosec // G202: Only table and column constants from the importers enter the query.
	query := "SELECT " + strings.Join(selected, ",") + " FROM " + table + " LIMIT 5001"
	rows, err := p.db.QueryContext(p.ctx, query)
	if err != nil {
		p.err = err
		return nil
	}
	defer closeImportFile(rows)
	var result []map[string]string
	values := make([]sql.NullString, len(selected))
	ptrs := make([]any, len(values))
	for i := range values {
		ptrs[i] = &values[i]
	}
	for rows.Next() {
		if p.err = rows.Scan(ptrs...); p.err != nil {
			return nil
		}
		record := map[string]string{}
		for i, key := range selected {
			value := values[i].String
			p.remaining -= len(value)
			if len(value) > maxText || p.remaining < 0 || len(result) >= 5000 {
				p.err = ErrInvalid
				return nil
			}
			record[key] = value
		}
		result = append(result, record)
	}
	p.err = rows.Err()
	return result
}

func (r *reader) unchanged(f *os.File, before os.FileInfo) bool {
	if r.err != nil {
		return false
	}
	current, err := f.Stat()
	if err != nil {
		r.err = ErrInvalid
	} else if current.Size() != before.Size() || !current.ModTime().Equal(before.ModTime()) {
		r.err = errSnapshotChanged
	}
	return r.err == nil
}
