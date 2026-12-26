package storagereport

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"sync"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	core "github.com/compozy/compozy/internal/store/globaldb/schema"
	search "github.com/compozy/compozy/internal/store/searchdb/schema"
	session "github.com/compozy/compozy/internal/store/sessiondb/schema"
	telemetry "github.com/compozy/compozy/internal/store/telemetrydb/schema"
	workspace "github.com/compozy/compozy/internal/store/workspacedb/schema"
)

const (
	objectLimit = 1024
	pageLimit   = 16384
	eventLimit  = 4096
)

func inspect(ctx context.Context, file candidate, kind string, full bool) (sample Sample, err error) {
	if !full {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, fileTimeout)
		defer cancel()
	}
	db, err := store.OpenSQLiteReadPool(ctx, file.path)
	if err != nil {
		return sample, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	// Each statement has its own read transaction so checkpoints can advance between objects.
	sample.FileBytes = file.size
	sample.WALBytes = file.wal
	if err = db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&sample.PageSize); err != nil {
		return sample, err
	}
	if err = db.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&sample.FreePages); err != nil {
		return sample, err
	}
	if kind == sessionKind {
		if err = sample.readContent(ctx, db, full); err != nil {
			return sample, err
		}
	}
	if err = sample.readObjects(ctx, db, full); err != nil {
		return sample, err
	}
	return sample, nil
}

func queryLimit(full bool, maximum int) int {
	if full {
		return -1
	}
	return maximum + 1
}

func (s *Sample) readObjects(ctx context.Context, db *sql.DB, full bool) error {
	rows, err := db.QueryContext(ctx, `SELECT type, name FROM sqlite_schema
 WHERE rootpage > 0 AND type IN ('table','index') LIMIT ?`, queryLimit(full, objectLimit))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if !full && len(s.Objects) == objectLimit {
			s.ObjectsSampled = true
			break
		}
		var object Object
		if err := rows.Scan(&object.Kind, &object.Name); err != nil {
			return err
		}
		s.Objects = append(s.Objects, object)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	remaining := pageLimit
	for i := range s.Objects {
		object := &s.Objects[i]
		if full {
			if err := db.QueryRowContext(ctx, `SELECT pgsize FROM dbstat WHERE name = ? AND aggregate = TRUE`, object.Name).
				Scan(&object.Bytes); err != nil {
				return err
			}
			object.Name = publicName(object.Name)
			continue
		}
		// Divide the remaining page budget among all objects. Small indexes return unused pages.
		limit := remaining / (len(s.Objects) - i)
		var pages int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM
   (SELECT pgsize FROM dbstat WHERE name = ? LIMIT ?)`, object.Name, limit+1).Scan(&pages)
		if err != nil {
			return err
		}
		object.Name = publicName(object.Name)
		object.LowerBound = pages > limit
		s.ObjectsSampled = s.ObjectsSampled || object.LowerBound
		pages = min(pages, limit)
		remaining -= pages
		object.Bytes = int64(pages) * s.PageSize
	}
	slices.SortFunc(
		s.Objects,
		func(a, b Object) int {
			if s.ObjectsSampled {
				return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
			}
			return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Name, b.Name))
		},
	)
	return nil
}

func (s *Sample) readContent(ctx context.Context, db *sql.DB, full bool) error {
	// octet_length uses the stored length without materializing the payload or its overflow pages.
	rows, err := db.QueryContext(ctx, `SELECT substr(type,1,64), octet_length(content)
 FROM events ORDER BY rowid DESC LIMIT ?`, queryLimit(full, eventLimit))
	if err != nil {
		return err
	}
	defer rows.Close()
	totals := map[string]Content{}
	for i := 0; rows.Next(); i++ {
		if !full && i == eventLimit {
			s.ContentSampled = true
			break
		}
		var kind string
		var size int64
		if err := rows.Scan(&kind, &size); err != nil {
			return err
		}
		switch kind {
		case acp.EventTypeUserMessage, acp.EventTypeAgentMessage, acp.EventTypeThought, acp.EventTypeToolCall,
			acp.EventTypeToolResult, acp.EventTypePlan, acp.EventTypePermission, acp.EventTypeClarify,
			acp.EventTypeUsage, acp.EventTypeSystem, acp.EventTypeDone, acp.EventTypeError,
			acp.EventTypeRuntimeProgress, acp.EventTypeRuntimeWarning, acp.EventTypeSyntheticReentry,
			acp.EventTypeRuntimeRecoveryStarted, acp.EventTypeRuntimeRecoverySucceeded,
			acp.EventTypeRuntimeRecoveryExhausted, acp.EventTypePromptDelivery:
		default:
			kind = "other"
		}
		entry := totals[kind]
		entry.Type = kind
		entry.Rows++
		entry.Bytes += size
		totals[kind] = entry
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, entry := range totals {
		s.Content = append(s.Content, entry)
	}
	slices.SortFunc(
		s.Content,
		func(a, b Content) int { return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Type, b.Type)) },
	)
	return nil
}

// Only identifiers from the shipped schemas can reach the output.
var schemaNames = sync.OnceValue(func() map[string]bool {
	names := map[string]bool{"sqlite_sequence": true, "sqlite_stat1": true, "sqlite_stat4": true}
	create := regexp.MustCompile(
		`(?im)^\s*CREATE\s+(?:UNIQUE\s+|VIRTUAL\s+)?(?:TABLE|INDEX)\s+(?:IF NOT EXISTS\s+)?([a-z0-9_]+)`,
	)
	for _, source := range []fs.FS{core.Files, search.Files, session.Files, telemetry.Files, workspace.Files} {
		for _, pattern := range []string{"schema.sql", "definitions/*.sql"} {
			files, err := fs.Glob(source, pattern)
			if err != nil {
				continue
			}
			for _, path := range files {
				data, err := fs.ReadFile(source, path)
				if err != nil {
					continue
				}
				for _, match := range create.FindAllSubmatch(data, -1) {
					name := string(match[1])
					names[name] = true
					if name == "messages_fts" || name == "tool_targets_fts" {
						for _, suffix := range []string{"_data", "_idx", "_content", "_docsize", "_config"} {
							names[name+suffix] = true
						}
					}
				}
			}
		}
	}
	return names
})

var autoIndex = regexp.MustCompile(`^sqlite_autoindex_([a-z0-9_]+)_[1-9][0-9]?$`)

func publicName(name string) string {
	names := schemaNames()
	if names[name] {
		return name
	}
	if match := autoIndex.FindStringSubmatch(name); match != nil && names[match[1]] {
		return name
	}
	return "other"
}
