package store

import (
	"log/slog"
	"strconv"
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
}

func (c *stmtCacheConn) finishStatement(timing statementTiming, query bool) {
	sample := StatementObservation{
		Database: c.database, ID: timing.id.hash, Read: query && timing.id.read, Duration: time.Since(timing.started),
	}
	if observer := statementObserver.Load(); observer != nil {
		(*observer)(sample)
	}
	if !observeSlowOperation("statement", sample.Duration) {
		return
	}
	if slowStatementLogs.allow(time.Now(), statementLogKey{sample.Database, sample.ID}) {
		slog.Warn(
			"slow SQLite statement",
			"database",
			sample.Database,
			"statement_id",
			strconv.FormatUint(sample.ID, 16),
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

// Hash the statement shape once per cache entry. Comments and literal values never enter the fingerprint.
func statementID(query string) statementIdentity {
	// FNV-1a over normalized bytes avoids a temporary SQL buffer.
	const prime uint64 = 1099511628211
	var h uint64 = 14695981039346656037
	for i := 0; i < len(query); {
		b := query[i]
		switch {
		case isSQLSpace(b) || b == ';':
			i++
			continue
		case b == '-' && i+1 < len(query) && query[i+1] == '-':
			i = skipSQLLineComment(query, i+2)
			continue
		case b == '/' && i+1 < len(query) && query[i+1] == '*':
			i, _ = skipSQLBlockComment(query, i+2)
			continue
		case b == '\'' || b == '"' || b == '`':
			i = skipSQLQuoted(query, i+1, b)
			b = '?'
		case b == '[':
			i = skipSQLBracketed(query, i+1)
			b = '?'
		case b >= '0' && b <= '9':
			i = skipStatementNumber(query, i)
			b = '?'
		default:
			i++
			if b >= 'a' && b <= 'z' {
				b -= 'a' - 'A'
			}
		}
		h = (h ^ uint64(b)) * prime
	}
	return statementIdentity{hash: h, read: isSQLiteRead(query)}
}

func skipStatementNumber(query string, i int) int {
	for i < len(query) {
		b := query[i]
		switch {
		case b >= '0' && b <= '9', b == '.', b == '_', isSQLIdentAlpha(b):
			i++
		case (b == '+' || b == '-') && (query[i-1] == 'e' || query[i-1] == 'E'):
			i++
		default:
			return i
		}
	}
	return i
}

// Writes with RETURNING also use QueryContext. Only the operation outside a CTE determines the metric.
func isSQLiteRead(query string) bool {
	i, _ := skipSQLLeadingTrivia(query)
	word, next, _ := readSQLUpperKeyword(query, i)
	if word == "WITH" {
		word = sqliteOuterOperation(query[next:])
	}
	switch word {
	case sqliteSelect, "VALUES", "PRAGMA", "EXPLAIN":
		return true
	default:
		return false
	}
}

func sqliteOuterOperation(query string) string {
	depth := 0
	for i := 0; i < len(query); {
		n, invalid := skipSQLLeadingTrivia(query[i:])
		i += n
		if invalid || i == len(query) {
			break
		}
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
			i++
		default:
			if depth == 0 && isSQLIdentAlpha(query[i]) {
				word, next, _ := readSQLUpperKeyword(query, i)
				switch word {
				case sqliteSelect, "VALUES", "INSERT", "DELETE", "UPDATE", "REPLACE":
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
