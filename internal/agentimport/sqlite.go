package agentimport

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// SQLite can open auxiliary files on its own, even in read-only mode.
// Give it only a private snapshot of the database and committed WAL frames.
// Never copy the live shared memory index. SQLite reconstructs it privately.
func (r *reader) database(path string, read func(*projection)) {
	const maxDB = 512 << 20
	before := r.remaining
	r.remaining = maxDB
	defer func() { r.remaining = before }()
	main := r.bytes(path, maxDB)
	if main == nil {
		return
	}
	wal := r.bytes(path+"-wal", maxDB)
	if r.err != nil {
		return
	}
	dir, err := os.MkdirTemp("", "compozy-import-")
	if err != nil {
		r.err = ErrUnavailable
		return
	}
	defer os.RemoveAll(dir)
	name := filepath.Join(dir, "snapshot.db")
	if os.WriteFile(name, main, 0600) != nil || (len(wal) > 0 && os.WriteFile(name+"-wal", wal, 0600) != nil) {
		r.err = ErrUnavailable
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
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second)
	defer cancel()
	p := projection{db: db, ctx: ctx, remaining: before}
	read(&p)
	before = p.remaining
	if p.err != nil {
		r.err = ErrInvalid
	}
}

type projection struct {
	db        *sql.DB
	ctx       context.Context
	err       error
	remaining int
}

// All identifiers come from the readers' constant lists. Never substitute an
// identifier from sqlite_schema. Omit absent columns of older versions.
func (p *projection) rows(table string, columns ...string) []map[string]string {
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
	if len(selected) == 0 {
		return nil
	}
	// Only application constants can reach the projection list and table name.
	query := "SELECT " + strings.Join(selected, ",") + " FROM " + table + " LIMIT 5001"
	rows, err := p.db.QueryContext(p.ctx, query)
	if err != nil {
		p.err = err
		return nil
	}
	defer rows.Close()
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
