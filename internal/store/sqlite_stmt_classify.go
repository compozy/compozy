package store

import "strings"

type sqlStmtKind uint8

const (
	sqlStmtBypass sqlStmtKind = iota
	sqlStmtCacheable
	sqlStmtSchemaChange
)

// classifySQLiteStatement normalizes single-statement DML/DQL so modernc.org/sqlite
// sees a zero tail byte after prepareV2 and retains its compiled sqlite3_stmt.
func classifySQLiteStatement(query string) (string, sqlStmtKind) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" || len(trimmed) > maxCachedSQLiteQueryBytes {
		return "", sqlStmtBypass
	}
	// Strip a single trailing semicolon and any whitespace before it.
	if before, ok := strings.CutSuffix(trimmed, ";"); ok {
		trimmed = strings.TrimSpace(before)
		if trimmed == "" {
			return "", sqlStmtBypass
		}
	}
	keyword, hasExtraSemicolon := scanSQLiteLeadingKeyword(trimmed)
	switch keyword {
	case "CREATE", "DROP", "ALTER", "ATTACH", "DETACH", "VACUUM":
		return "", sqlStmtSchemaChange
	}
	if hasExtraSemicolon {
		return "", sqlStmtBypass
	}
	switch keyword {
	case "SELECT", "WITH", "INSERT", "UPDATE", "DELETE", "REPLACE":
		return trimmed, sqlStmtCacheable
	default:
		return "", sqlStmtBypass
	}
}

func scanSQLiteLeadingKeyword(sqlText string) (string, bool) {
	i, unterminated := skipSQLLeadingTrivia(sqlText)
	if unterminated {
		return "", true
	}
	keyword, next, ok := readSQLUpperKeyword(sqlText, i)
	if !ok {
		return "", false
	}
	return keyword, hasUnquotedSQLSemicolon(sqlText, next)
}

func skipSQLLeadingTrivia(sqlText string) (int, bool) {
	n := len(sqlText)
	i := 0
	for i < n {
		switch {
		case isSQLSpace(sqlText[i]):
			i++
		case i+1 < n && sqlText[i] == '-' && sqlText[i+1] == '-':
			i = skipSQLLineComment(sqlText, i+2)
		case i+1 < n && sqlText[i] == '/' && sqlText[i+1] == '*':
			next, ok := skipSQLBlockComment(sqlText, i+2)
			if !ok {
				return i, true
			}
			i = next
		default:
			return i, false
		}
	}
	return i, false
}

func readSQLUpperKeyword(sqlText string, start int) (string, int, bool) {
	i := start
	for i < len(sqlText) && isSQLIdentAlpha(sqlText[i]) {
		i++
	}
	if start == i || i-start > 16 {
		return "", i, false
	}
	var upper [16]byte
	for j := range i - start {
		b := sqlText[start+j]
		if b >= 'a' && b <= 'z' {
			b -= 'a' - 'A'
		}
		upper[j] = b
	}
	return string(upper[:i-start]), i, true
}

func hasUnquotedSQLSemicolon(sqlText string, start int) bool {
	// Fast path: without a semicolon or block-comment opener, the full lexical scan cannot return true.
	if rest := sqlText[start:]; strings.IndexByte(rest, ';') < 0 && !strings.Contains(rest, "/*") {
		return false
	}
	n := len(sqlText)
	for i := start; i < n; {
		switch sqlText[i] {
		case ';':
			return true
		case '\'', '"', '`':
			i = skipSQLQuoted(sqlText, i+1, sqlText[i])
		case '[':
			i = skipSQLBracketed(sqlText, i+1)
		case '-':
			if i+1 < n && sqlText[i+1] == '-' {
				i = skipSQLLineComment(sqlText, i+2)
				continue
			}
			i++
		case '/':
			if i+1 < n && sqlText[i+1] == '*' {
				next, ok := skipSQLBlockComment(sqlText, i+2)
				if !ok {
					return true
				}
				i = next
				continue
			}
			i++
		default:
			i++
		}
	}
	return false
}

func skipSQLLineComment(sqlText string, i int) int {
	for i < len(sqlText) && sqlText[i] != '\n' {
		i++
	}
	return i
}

func skipSQLBlockComment(sqlText string, i int) (int, bool) {
	n := len(sqlText)
	for i+1 < n && (sqlText[i] != '*' || sqlText[i+1] != '/') {
		i++
	}
	if i+1 >= n {
		return n, false
	}
	return i + 2, true
}

func skipSQLQuoted(sqlText string, i int, quote byte) int {
	n := len(sqlText)
	for i < n {
		if sqlText[i] == quote {
			if i+1 < n && sqlText[i+1] == quote {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return i
}

func skipSQLBracketed(sqlText string, i int) int {
	for i < len(sqlText) && sqlText[i] != ']' {
		i++
	}
	if i < len(sqlText) {
		return i + 1
	}
	return i
}

func isSQLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

func isSQLIdentAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
