package store

import "strings"

const maxStatementPreview = 400

// Fingerprint the entire shape on cache insertion. Only an admitted warning needs the text.
func statementID(query string) statementIdentity {
	shape := normalizeStatement(query, nil)
	return statementIdentity{hash: shape.hash, read: isSQLiteRead(query)}
}

func statementPreview(query string) string {
	shape := normalizeStatement(query, make([]byte, 0, maxStatementPreview))
	return string(shape.text)
}

type statementShape struct {
	hash uint64
	text []byte
}

func (s *statementShape) emit(b byte) {
	// FNV-1a over the same bytes that appear in the preview, even past the display limit.
	s.hash = (s.hash ^ uint64(b)) * 1099511628211
	if s.text != nil && len(s.text) < maxStatementPreview {
		s.text = append(s.text, b)
	}
}

func normalizeStatement(query string, text []byte) statementShape {
	shape := statementShape{hash: 14695981039346656037, text: text}
	previous := ""
	pragma := false
	for {
		token, rest := nextStatementToken(query)
		if token == "" {
			return shape
		}
		query = rest
		if token == ";" {
			if n, invalid := skipSQLLeadingTrivia(query); !invalid && n < len(query) {
				shape.emit(';')
				shape.emit(' ')
			}
			previous = ""
			continue
		}
		if previous == "" {
			pragma = strings.EqualFold(token, "pragma")
		}
		if token == "(" && strings.EqualFold(previous, "in") {
			if tail, list := skipStatementList(query); list {
				token, query = "(?)", tail
			}
		}
		if needsStatementSpace(previous, token) {
			shape.emit(' ')
		}
		// PRAGMA arguments can be unquoted values.
		if pragma && (previous == "=" || previous == "(") {
			token = "?"
		}
		shape.writeToken(token)
		previous = token
	}
}

func needsStatementSpace(previous, token string) bool {
	return previous != "" && previous != "(" && previous != "." && token != "," && token != ")" && token != "."
}

func (s *statementShape) writeToken(token string) {
	if statementValue(token) {
		s.emit('?')
		return
	}
	for i := 0; i < len(token); i++ {
		b := token[i]
		if b >= 'a' && b <= 'z' {
			b -= 'a' - 'A'
		}
		s.emit(b)
	}
}

// Keep subqueries visible. Ignore parentheses inside comments and quoted values.
func skipStatementList(query string) (string, bool) {
	token, rest := nextStatementToken(query)
	if strings.EqualFold(token, sqliteSelect) || strings.EqualFold(token, "with") {
		return query, false
	}
	for depth := 1; token != ""; token, rest = nextStatementToken(rest) {
		switch token {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return rest, true
			}
		}
	}
	return "", true
}

func statementValue(token string) bool {
	switch token[0] {
	case '\'', '"', '`', '[', '@', ':', '$', '?':
		return true
	}
	return isStatementDigit(token[0]) || (len(token) > 1 && (token[0] == '.' || token[1] == '\'')) ||
		strings.EqualFold(token, "null") || strings.EqualFold(token, "true") || strings.EqualFold(token, "false") ||
		strings.IndexFunc(token, func(r rune) bool { return r >= 128 }) >= 0
}

func nextStatementToken(query string) (string, string) {
	i, invalid := skipSQLLeadingTrivia(query)
	if invalid || i == len(query) {
		return "", ""
	}
	query = query[i:]
	b := query[0]
	end := 1
	switch {
	case b == '\'' || b == '"' || b == '`':
		end = skipSQLQuoted(query, 1, b)
	case b == '[':
		end = skipSQLBracketed(query, 1)
	case strings.HasPrefix(query, "x'") || strings.HasPrefix(query, "X'"):
		end = skipSQLQuoted(query, 2, '\'')
	case isStatementDigit(b) || b == '.' && len(query) > 1 && isStatementDigit(query[1]):
		end = skipStatementNumber(query)
	case statementIdentifierByte(b) || b == '?' || b == '@' || b == ':':
		end = skipStatementName(query)
	case len(query) > 1 && isStatementOperator(query[:2]):
		end = 2
	}
	return query[:end], query[end:]
}

func isStatementOperator(pair string) bool {
	switch pair {
	case "||", "<=", ">=", "<>", "==", "!=", "<<", ">>", "->":
		return true
	}
	return false
}

func isStatementDigit(b byte) bool { return b >= '0' && b <= '9' }

func statementIdentifierByte(b byte) bool {
	return isSQLIdentAlpha(b) || b == '_' || b == '$' || b >= 128 || isStatementDigit(b)
}

func skipStatementName(query string) int {
	i := 1
	for i < len(query) && statementIdentifierByte(query[i]) {
		i++
	}
	// SQLite also accepts Tcl parameter names such as $name::scope(suffix).
	if query[0] == '$' || query[0] == ':' || query[0] == '@' {
		for strings.HasPrefix(query[i:], "::") {
			i += 2
			for i < len(query) && statementIdentifierByte(query[i]) {
				i++
			}
		}
		if i < len(query) && query[i] == '(' {
			if end := strings.IndexByte(query[i:], ')'); end >= 0 {
				return i + end + 1
			}
			return len(query)
		}
	}
	return i
}

func skipStatementNumber(query string) int {
	i := 1
	for i < len(query) {
		b := query[i]
		switch {
		case isStatementDigit(b), b == '.', b == '_', isSQLIdentAlpha(b):
			i++
		case (b == '+' || b == '-') && (query[i-1] == 'e' || query[i-1] == 'E'):
			i++
		default:
			return i
		}
	}
	return i
}
