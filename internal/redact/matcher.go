package redact

import (
	"bytes"
	"strings"
)

const (
	wmTableSize   = 2048
	wmTableMask   = wmTableSize - 1
	wmMinPatLen   = 4
	wmMaxWindow   = 255
	wmDirectLimit = 6
)

// multiPatternMatcher is an immutable exact multi-pattern substring detector.
// It uses direct SIMD scans for small pattern sets and Wu-Manber (B=2) for larger sets.
type multiPatternMatcher struct {
	overallMinLen int
	direct        []string
	directBytes   [][]byte
	hasSingleByte bool
	singleBytes   *[256]bool
	short         []string
	shortBytes    [][]byte
	patterns      []string
	patternBytes  [][]byte
	wm            *wmTable
}

type wmTable struct {
	minLen         int
	shift          [wmTableSize]uint8
	bucketOffsets  [wmTableSize + 1]uint32
	bucketPatterns []uint32
}

func newMultiPatternMatcher(patterns []string) *multiPatternMatcher {
	if len(patterns) == 0 {
		return nil
	}
	if len(patterns) <= wmDirectLimit {
		return newDirectMultiPatternMatcher(patterns)
	}
	m := &multiPatternMatcher{}
	long := m.partitionPatterns(patterns)
	if len(long) == 0 {
		return m
	}
	if len(long) <= wmDirectLimit {
		m.setDirectPatterns(long)
		return m
	}
	m.patterns = long
	m.patternBytes = make([][]byte, len(long))
	for idx, p := range long {
		m.patternBytes[idx] = []byte(p)
	}
	m.wm = buildWMTable(long)
	return m
}

func newDirectMultiPatternMatcher(patterns []string) *multiPatternMatcher {
	m := &multiPatternMatcher{}
	direct := make([]string, 0, len(patterns))
	directBytes := make([][]byte, 0, len(patterns))
	for _, p := range patterns {
		if p == "" {
			continue
		}
		if m.overallMinLen == 0 || len(p) < m.overallMinLen {
			m.overallMinLen = len(p)
		}
		direct = append(direct, p)
		directBytes = append(directBytes, []byte(p))
	}
	if len(direct) == 0 {
		return nil
	}
	m.direct = direct
	m.directBytes = directBytes
	return m
}

func (m *multiPatternMatcher) partitionPatterns(patterns []string) []string {
	long := make([]string, 0, len(patterns))
	for _, p := range patterns {
		if p == "" {
			continue
		}
		if m.overallMinLen == 0 || len(p) < m.overallMinLen {
			m.overallMinLen = len(p)
		}
		switch {
		case len(p) == 1:
			if m.singleBytes == nil {
				m.singleBytes = new([256]bool)
			}
			m.hasSingleByte = true
			m.singleBytes[p[0]] = true
		case len(p) < wmMinPatLen:
			m.short = append(m.short, p)
			m.shortBytes = append(m.shortBytes, []byte(p))
		default:
			long = append(long, p)
		}
	}
	return long
}

func (m *multiPatternMatcher) setDirectPatterns(patterns []string) {
	m.direct = patterns
	m.directBytes = make([][]byte, len(patterns))
	for i, p := range patterns {
		m.directBytes[i] = []byte(p)
	}
}

func buildWMTable(long []string) *wmTable {
	minLen := len(long[0])
	for _, p := range long[1:] {
		if len(p) < minLen {
			minLen = len(p)
		}
	}
	if minLen > wmMaxWindow {
		minLen = wmMaxWindow
	}
	table := &wmTable{minLen: minLen}
	defaultShift := uint8(minLen - 1)
	for i := range table.shift {
		table.shift[i] = defaultShift
	}
	var counts [wmTableSize]uint32
	for _, p := range long {
		for j := 0; j < minLen-1; j++ {
			h := wmHash2(p[j], p[j+1])
			d := uint8(minLen - 2 - j)
			if d < table.shift[h] {
				table.shift[h] = d
			}
		}
		counts[wmHash2(p[minLen-2], p[minLen-1])]++
	}
	var total uint32
	for h := range wmTableSize {
		table.bucketOffsets[h] = total
		total += counts[h]
	}
	table.bucketOffsets[wmTableSize] = total
	table.bucketPatterns = make([]uint32, total)
	var cursor [wmTableSize]uint32
	copy(cursor[:], table.bucketOffsets[:wmTableSize])
	for idx, p := range long {
		h := wmHash2(p[minLen-2], p[minLen-1])
		pos := cursor[h]
		table.bucketPatterns[pos] = uint32(idx)
		cursor[h] = pos + 1
	}
	return table
}

func wmHash2(b0, b1 byte) uint16 {
	return ((uint16(b0) << 3) ^ (uint16(b1) * 37)) & wmTableMask
}

func (m *multiPatternMatcher) containsString(text string) bool {
	if m == nil || len(text) < m.overallMinLen {
		return false
	}
	for _, p := range m.direct {
		if strings.Contains(text, p) {
			return true
		}
	}
	if m.hasSingleByte {
		for i := 0; i < len(text); i++ {
			if m.singleBytes[text[i]] {
				return true
			}
		}
	}
	for _, p := range m.short {
		if strings.Contains(text, p) {
			return true
		}
	}
	table := m.wm
	if table == nil || len(text) < table.minLen {
		return false
	}
	window := table.minLen - 1
	for i := window; i < len(text); {
		h := wmHash2(text[i-1], text[i])
		s := int(table.shift[h])
		if s > 0 {
			i += s
			continue
		}
		start := i - window
		end := table.bucketOffsets[h+1]
		for bi := table.bucketOffsets[h]; bi < end; bi++ {
			p := m.patterns[table.bucketPatterns[bi]]
			if start+len(p) <= len(text) && text[start:start+len(p)] == p {
				return true
			}
		}
		i++
	}
	return false
}

func (m *multiPatternMatcher) containsBytes(text []byte) bool {
	if m == nil || len(text) < m.overallMinLen {
		return false
	}
	for _, p := range m.directBytes {
		if bytes.Contains(text, p) {
			return true
		}
	}
	if m.hasSingleByte {
		for _, b := range text {
			if m.singleBytes[b] {
				return true
			}
		}
	}
	for _, p := range m.shortBytes {
		if bytes.Contains(text, p) {
			return true
		}
	}
	table := m.wm
	if table == nil || len(text) < table.minLen {
		return false
	}
	window := table.minLen - 1
	for i := window; i < len(text); {
		h := wmHash2(text[i-1], text[i])
		s := int(table.shift[h])
		if s > 0 {
			i += s
			continue
		}
		start := i - window
		end := table.bucketOffsets[h+1]
		for bi := table.bucketOffsets[h]; bi < end; bi++ {
			p := m.patternBytes[table.bucketPatterns[bi]]
			if start+len(p) <= len(text) && bytes.Equal(text[start:start+len(p)], p) {
				return true
			}
		}
		i++
	}
	return false
}

const (
	exactTriggerColon uint8 = 1 << iota
	exactTriggerEqual
	exactTriggerUnderscore
	exactTriggerDash
	exactTriggerSlash
	exactTriggerAt
	exactTriggerQuote
	exactTriggerSpace
)

var exactTriggerTable = func() [256]uint8 {
	var table [256]uint8
	table[':'] = exactTriggerColon
	table['='] = exactTriggerEqual
	table['_'] = exactTriggerUnderscore
	table['-'] = exactTriggerDash
	table['/'] = exactTriggerSlash
	table['@'] = exactTriggerAt
	table['"'] = exactTriggerQuote
	table['\''] = exactTriggerQuote
	table[' '] = exactTriggerSpace
	table['\t'] = exactTriggerSpace
	table['\n'] = exactTriggerSpace
	table['\f'] = exactTriggerSpace
	table['\r'] = exactTriggerSpace
	return table
}()

func scanExactStringTriggers(value string) uint8 {
	var mask uint8
	for i := 0; i < len(value); i++ {
		mask |= exactTriggerTable[value[i]]
	}
	return mask
}

// containsSensitiveAssignmentStem reports whether value contains any case-insensitive stem
// required by sensitiveAssignmentKeyPattern (key, token, secret, password, passwd, passphrase,
// credential, authorization, code, verifier). Every alternation in sensitiveAssignmentKeyPattern
// contains at least one of these stems.
func containsSensitiveAssignmentStem(value string) bool {
	n := len(value)
	if n < 3 {
		return false
	}
	for i := 0; i <= n-3; i++ {
		if sensitiveAssignmentStemAt(value, i) {
			return true
		}
	}
	return false
}

func sensitiveAssignmentStemAt(value string, i int) bool {
	switch value[i] | 0x20 {
	case 'k':
		return hasASCIIFoldAt(value, i, "key")
	case 't':
		return hasASCIIFoldAt(value, i, "token")
	case 's':
		return hasASCIIFoldAt(value, i, "secret")
	case 'p':
		return hasASCIIFoldAt(value, i, "passw") || hasASCIIFoldAt(value, i, "passphrase")
	case 'c':
		c1 := value[i+1] | 0x20
		return (c1 == 'o' && hasASCIIFoldAt(value, i, "code")) ||
			(c1 == 'r' && hasASCIIFoldAt(value, i, "credential"))
	case 'a':
		return (value[i+1]|0x20) == 'u' && hasASCIIFoldAt(value, i, "authorization")
	case 'v':
		return (value[i+1]|0x20) == 'e' && hasASCIIFoldAt(value, i, "verifier")
	default:
		return false
	}
}

func hasASCIIFoldAt(value string, pos int, lower string) bool {
	if pos+len(lower) > len(value) {
		return false
	}
	for j := 1; j < len(lower); j++ {
		c := value[pos+j]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[j] {
			return false
		}
	}
	return true
}
