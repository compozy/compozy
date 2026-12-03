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
	n := len(sqlText)
	i := 0
	for i < n {
		switch {
		case isSQLSpace(sqlText[i]):
			i++
		case i+1 < n && sqlText[i] == '-' && sqlText[i+1] == '-':
			i += 2
			for i < n && sqlText[i] != '\n' {
				i++
			}
		case i+1 < n && sqlText[i] == '/' && sqlText[i+1] == '*':
			i += 2
			for i+1 < n && (sqlText[i] != '*' || sqlText[i+1] != '/') {
				i++
			}
			if i+1 >= n {
				return "", true
			}
			i += 2
		default:
			goto keywordStart
		}
	}
	return "", false

keywordStart:
	start := i
	for i < n && isSQLIdentAlpha(sqlText[i]) {
		i++
	}
	if start == i || i-start > 16 {
		return "", false
	}
	var upper [16]byte
	for j := range i - start {
		b := sqlText[start+j]
		if b >= 'a' && b <= 'z' {
			b -= 'a' - 'A'
		}
		upper[j] = b
	}
	keyword := string(upper[:i-start])

	// Scan remainder for any unquoted/uncommented semicolon indicating a script.
	for i < n {
		switch sqlText[i] {
		case ';':
			return keyword, true
		case '\'', '"', '`':
			quote := sqlText[i]
			i++
			for i < n {
				if sqlText[i] == quote {
					if i+1 < n && sqlText[i+1] == quote {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
		case '[':
			i++
			for i < n && sqlText[i] != ']' {
				i++
			}
			if i < n {
				i++
			}
		case '-':
			if i+1 < n && sqlText[i+1] == '-' {
				i += 2
				for i < n && sqlText[i] != '\n' {
					i++
				}
				continue
			}
			i++
		case '/':
			if i+1 < n && sqlText[i+1] == '*' {
				i += 2
				for i+1 < n && (sqlText[i] != '*' || sqlText[i+1] != '/') {
					i++
				}
				if i+1 >= n {
					return keyword, true
				}
				i += 2
				continue
			}
			i++
		default:
			i++
		}
	}
	return keyword, false
}

func isSQLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

func isSQLIdentAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
