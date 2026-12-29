package store

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// StatementObservation contains no SQL, arguments, paths or driver errors.
type StatementObservation struct {
	Database string
	ID       uint64
	Read     bool
	Duration time.Duration
}

var statementObserver atomic.Pointer[func(StatementObservation)]

// SetStatementObserver installs a nonblocking process observer. Pass nil to remove it.
func SetStatementObserver(observer func(StatementObservation)) {
	if observer == nil {
		statementObserver.Store(nil)
		return
	}
	statementObserver.Store(&observer)
}

type statementTiming struct {
	started time.Time
	id      statementIdentity
	sql     string
}

func (c *stmtCacheConn) finishStatement(timing statementTiming, query bool) {
	c.publish()
	sample := StatementObservation{
		Database: c.database, ID: timing.id.hash, Read: query && timing.id.read, Duration: time.Since(timing.started),
	}
	if observer := statementObserver.Load(); observer != nil {
		(*observer)(sample)
	}
	if !observeSlowOperation("statement", sample.Duration) {
		return
	}
	logger := slog.Default()
	key := statementLogKey{sample.Database, sample.ID}
	if logger.Enabled(context.Background(), slog.LevelWarn) && slowStatementLogs.allow(time.Now(), key) {
		logger.Warn(
			"slow SQLite statement",
			"database",
			sample.Database,
			"statement_id",
			strconv.FormatUint(sample.ID, 16),
			"statement_shape",
			statementPreview(timing.sql),
			"read",
			sample.Read,
			"elapsed_ms",
			sample.Duration.Milliseconds(),
		)
	}
}

const maxSlowStatementKeys = 256

type statementLogKey struct {
	database string
	id       uint64
}

type statementLogLimiter struct {
	mu   sync.Mutex
	last map[statementLogKey]time.Time
}

var slowStatementLogs statementLogLimiter

func (l *statementLogLimiter) allow(now time.Time, key statementLogKey) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last == nil {
		l.last = make(map[statementLogKey]time.Time)
	}
	if last, ok := l.last[key]; ok && now.Sub(last) < time.Minute {
		return false
	}
	if len(l.last) >= maxSlowStatementKeys {
		for k, last := range l.last {
			if now.Sub(last) >= time.Minute {
				delete(l.last, k)
			}
		}
		if len(l.last) >= maxSlowStatementKeys {
			return false
		}
	}
	l.last[key] = now
	return true
}

const sqliteSelect = "SELECT"

type statementIdentity struct {
	hash uint64
	read bool
}

// Writes with RETURNING also use QueryContext. Only the operation outside a CTE determines the metric.
func isSQLiteRead(query string) bool {
	i, _ := skipSQLLeadingTrivia(query)
	word, next, _ := readSQLUpperKeyword(query, i)
	if word == "WITH" {
		word = sqliteOuterOperation(query[next:])
	}
	switch word {
	case "PRAGMA":
		return isReadPragma(query[next:])
	case sqliteSelect, "VALUES", "EXPLAIN":
		return true
	default:
		return false
	}
}

func isReadPragma(query string) bool {
	name, rest := nextStatementToken(query)
	next, rest := nextStatementToken(rest)
	if next == "." {
		name, rest = nextStatementToken(rest)
		next, _ = nextStatementToken(rest)
	}
	name = strings.ToLower(strings.Trim(name, "'\"[]`"))
	// An argument in parentheses is an assignment, except in the inspection pragmas.
	if next == "(" {
		switch name {
		case "table_info", "table_xinfo", "table_list", "index_info", "index_xinfo", "index_list",
			"foreign_key_list", "foreign_key_check", "integrity_check", "quick_check":
			return true
		}
		return false
	}
	return name != "" && next != "=" && name != "wal_checkpoint" && name != "optimize" && name != "incremental_vacuum"
}

// The outer operation follows the parenthesis that closes the last CTE. A CTE can have the name of an operation.
func sqliteOuterOperation(query string) string {
	depth := 0
	afterCTE := false
	for i := 0; i < len(query); {
		n, invalid := skipSQLLeadingTrivia(query[i:])
		i += n
		if invalid || i == len(query) {
			break
		}
		closed := afterCTE
		afterCTE = false
		switch query[i] {
		case '\'', '"', '`':
			i = skipSQLQuoted(query, i+1, query[i])
		case '[':
			i = skipSQLBracketed(query, i+1)
		case '(':
			depth++
			i++
		case ')':
			depth--
			afterCTE = depth == 0
			i++
		default:
			if depth == 0 && isSQLIdentAlpha(query[i]) {
				word, next, _ := readSQLUpperKeyword(query, i)
				// AS follows a CTE column list.
				if closed && word != "AS" {
					return word
				}
				i = next
			} else {
				i++
			}
		}
	}
	return ""
}
