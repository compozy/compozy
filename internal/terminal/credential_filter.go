package terminal

import (
	"encoding/base64"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/redact"
)

const (
	credentialLimit = 32
	credentialHold  = 50 * time.Millisecond
)

// Reservations serialize gate changes. The output reader never waits for a source read.
type credentialFilter struct {
	gate     sync.Mutex
	mu       sync.Mutex
	closed   bool
	values   map[string]func()
	patterns [256][]credentialPattern
	stream   credentialStream
}

type credentialPattern struct {
	owner string
	text  string
	last  string
}

type credentialMatch struct {
	pattern credentialPattern
	size    int
}

type credentialByte struct {
	value  byte
	masked bool
}

type credentialStream struct {
	matches []credentialMatch
	pending []credentialByte
	masking bool
}

func (f *credentialFilter) reserve(values []credential.BoundSecret) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, credential.ErrPromptMissing
	}
	if f.values == nil {
		f.values = make(map[string]func())
	}
	var added []string
	for _, bound := range values {
		v := bound.Value.Reveal()
		if _, exists := f.values[v]; exists {
			continue
		}
		var err error
		switch {
		case v == "":
			err = credential.ErrBindingInvalid
		case len(v) > 8192:
			err = credential.ErrValueTooLarge
		case len(f.values) >= credentialLimit:
			err = credential.ErrTerminalLimit
		}
		if err != nil {
			f.removeLocked(added)
			return nil, err
		}
		var release func()
		if utf8.RuneCountInString(v) >= 8 {
			release = redact.RegisterDynamicSecret(v)
		}
		f.values[v] = release
		added = append(added, v)
		f.addPatterns(v)
	}
	return added, nil
}

func (f *credentialFilter) removeLocked(values []string) {
	if len(values) == 0 {
		return
	}
	for _, v := range values {
		if release := f.values[v]; release != nil {
			release()
		}
		delete(f.values, v)
	}
	// A failed gate can overlap an unrelated output prefix. Discard only the matches it added.
	f.stream.matches = slices.DeleteFunc(f.stream.matches, func(match credentialMatch) bool {
		_, retained := f.values[match.pattern.owner]
		return !retained
	})
	f.patterns = [256][]credentialPattern{}
	for v := range f.values {
		f.addPatterns(v)
	}
}

func (f *credentialFilter) rollback(values []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removeLocked(values)
}

func (f *credentialFilter) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	for _, release := range f.values {
		if release != nil {
			release()
		}
	}
	f.values = nil
	f.patterns = [256][]credentialPattern{}
	f.stream = credentialStream{}
}

func (f *credentialFilter) addPatterns(v string) {
	encoded := hex.EncodeToString([]byte(v))
	for _, literal := range []string{v, encoded, strings.ToUpper(encoded)} {
		f.patterns[literal[0]] = append(f.patterns[literal[0]], credentialPattern{owner: v, text: literal})
	}
	const standard = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	const url = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	for _, alphabet := range []string{standard, url} {
		encoding := base64.NewEncoding(alphabet).WithPadding(base64.NoPadding)
		for offset := range 3 {
			// The first and last sextets may contain bits from the adjacent bytes.
			input := append(make([]byte, offset), v...)
			text := encoding.EncodeToString(input)[offset*8/6:]
			prefixBits := offset * 8 % 6
			suffixBits := (6 - len(input)*8%6) % 6
			first := strings.IndexByte(alphabet, text[0])
			last := strings.IndexByte(alphabet, text[len(text)-1])
			pattern := credentialPattern{owner: v, text: text, last: alphabet[last : last+(1<<suffixBits)]}
			for i := first; i < 64; i += 1 << (6 - prefixBits) {
				key := alphabet[i]
				f.patterns[key] = append(f.patterns[key], pattern)
			}
		}
	}
}

// Only the reader advances the stream. A timeout emits pending bytes but keeps the match positions.
func (f *credentialFilter) filter(input []byte, flush bool) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.values) == 0 && len(f.stream.pending) == 0 {
		return input, false
	}
	return f.stream.feed(&f.patterns, input, flush)
}

func (f *credentialFilter) field(value string) string {
	if value == "" {
		return ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var stream credentialStream
	out, _ := stream.feed(&f.patterns, []byte(value), true)
	return string(out)
}

func (s *credentialStream) feed(patterns *[256][]credentialPattern, input []byte, flush bool) ([]byte, bool) {
	out := make([]byte, 0, len(input))
	for _, b := range input {
		starts := patterns[b]
		if len(s.pending) == 0 && len(s.matches) == 0 && len(starts) == 0 {
			out = append(out, b)
			s.masking = false
			continue
		}
		s.pending = append(s.pending, credentialByte{value: b})
		for _, p := range starts {
			s.matches = append(s.matches, credentialMatch{pattern: p})
		}
		active := s.matches[:0]
		keep, mask := 0, 0
		for _, match := range s.matches {
			p := match.pattern
			final := match.size == len(p.text)-1
			if match.size != 0 && !(final && p.last != "" && strings.IndexByte(p.last, b) >= 0) &&
				p.text[match.size] != b {
				continue
			}
			match.size++
			if final {
				mask = max(mask, match.size)
				continue
			}
			active = append(active, match)
			keep = max(keep, match.size)
		}
		s.matches = active
		for i := max(0, len(s.pending)-mask); i < len(s.pending); i++ {
			s.pending[i].masked = true
		}
		out = s.emit(out, max(0, len(s.pending)-keep))
	}
	if flush {
		for _, match := range s.matches {
			if match.size >= 3 {
				for i := range s.pending {
					s.pending[i].masked = true
				}
				break
			}
		}
		out = s.emit(out, len(s.pending))
	}
	return out, len(s.pending) > 0
}

func (s *credentialStream) emit(out []byte, count int) []byte {
	for _, b := range s.pending[:count] {
		if !b.masked {
			out = append(out, b.value)
		} else if !s.masking {
			out = append(out, redact.Marker...)
		}
		s.masking = b.masked
	}
	if count == len(s.pending) {
		s.pending = s.pending[:0]
	} else {
		s.pending = s.pending[count:]
	}
	return out
}
