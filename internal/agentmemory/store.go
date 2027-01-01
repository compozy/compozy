package agentmemory

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/redact"
)

type Key struct{ ProfileID, Origin, Agent string }
type Document struct {
	Entries []Entry `json:"entries"`
	Content string  `json:"content"`
	Digest  string  `json:"digest"`
	Budget  Budget  `json:"budget"`
}

// Store is owned by the daemon; all transports share this instance.
type Store struct {
	ledger Ledger
	index  IndexProvider
	home   string
	mu     sync.Mutex
	locks  map[Key]*sync.Mutex
}

func NewStore(home string) *Store { return &Store{home: home, locks: make(map[Key]*sync.Mutex)} }

// BindLedger connects the global store before the daemon starts sessions.
func (s *Store) BindLedger(ledger Ledger) { s.ledger = ledger }

// BindIndex connects the derived search database during boot.
func (s *Store) BindIndex(index IndexProvider) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.index = index
}

func (s *Store) lock(key Key) func() {
	s.mu.Lock()
	lock := s.locks[key]
	if lock == nil {
		lock = new(sync.Mutex)
		s.locks[key] = lock
	}
	s.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (s *Store) directory(key Key) (string, error) {
	for _, part := range []string{key.ProfileID, key.Origin, key.Agent} {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "/\\\x00") {
			return "", errors.New("invalid memory key")
		}
	}
	if key.Origin != "user" && !strings.HasPrefix(key.Origin, "extension-") &&
		!strings.HasPrefix(key.Origin, "workspace-") {
		return "", errors.New("invalid memory origin")
	}
	root, err := filepath.EvalSymlinks(s.home)
	if err != nil {
		return "", err
	}
	dir := root
	for _, part := range []string{"agent-memory", key.ProfileID, key.Origin, key.Agent} {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("invalid memory directory")
		}
	}
	return dir, nil
}

func readFile(path string) (string, error) {
	data, _, err := fileutil.ReadRegularFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

func digest(content string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(content))) }
func document(content string) Document {
	return Document{Content: content, Digest: digest(content), Budget: Measure(content)}
}

func (s *Store) Read(key Key) (Document, error) {
	defer s.lock(key)()
	return s.read(key, activeFile)
}

func (s *Store) read(key Key, file string) (Document, error) {
	dir, err := s.prepare(key)
	if err != nil {
		return Document{}, err
	}
	content, err := readFile(filepath.Join(dir, file))
	if err != nil {
		return Document{}, err
	}
	return s.describe(key, content)
}

func (s *Store) Load(key Key) (string, error) {
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return "", err
	}
	content, err := readFile(filepath.Join(dir, "MEMORY.md"))
	if err != nil {
		return "", err
	}
	kept, archived, err := Overflow(content)
	if errors.Is(err, ErrBudgetExceeded) {
		return Snapshot(redact.String(content)), nil
	}
	if err != nil {
		return "", err
	}
	if archived != "" {
		err := s.saveUpdate(key, dir, content, kept, kept, archived, &Record{Author: daemon, Kind: kindArchive})
		if err != nil {
			return "", err
		}
		return redact.String(kept), nil
	}
	return redact.String(kept), nil
}

func (s *Store) Write(key Key, content, expectedDigest string) (Document, error) {
	return s.write(key, content, expectedDigest, false)
}

func (s *Store) write(key Key, content, expectedDigest string, guardRules bool) (Document, error) {
	return s.update(key, func(old string) (string, error) {
		if digest(old) != expectedDigest {
			return "", ErrConflict
		}
		return content, nil
	}, false, guardRules, "")
}

func (s *Store) Add(key Key, now time.Time, scope, text, until string) (Document, error) {
	return s.add(key, now, scope, text, until, false)
}
func (s *Store) add(key Key, now time.Time, scope, text, until string, asAgent bool) (Document, error) {
	entry, err := FormatEntry(now, scope, text, until)
	if err != nil {
		return Document{}, err
	}
	return s.update(
		key, func(old string) (string, error) { return join(append(lines(old), entry)), nil }, true, asAgent, "",
	)
}

// Rules returns the operator rules currently in force, without the archiving side effect of Load.
func (s *Store) Rules(key Key) ([]string, error) {
	doc, err := s.Read(key)
	if err != nil {
		return nil, err
	}
	rules, _ := Split(redact.String(doc.Content))
	return rules, nil
}

// AddRule appends an operator rule. Only operator surfaces call it.
func (s *Store) AddRule(key Key, text string) (Document, error) {
	entry, err := FormatRule(text)
	if err != nil {
		return Document{}, err
	}
	return s.update(
		key, func(old string) (string, error) { return join(append(lines(old), entry)), nil }, false, false, "",
	)
}

// update applies one change under the key lock. guardRules refuses a result whose
// operator rules differ from the current ones: the single check behind every agent write.
func (s *Store) update(
	key Key, change func(string) (string, error), tool, guardRules bool, kind string,
) (Document, error) {
	defer s.lock(key)()
	dir, err := s.prepare(key)
	if err != nil {
		return Document{}, err
	}
	old, err := readFile(filepath.Join(dir, "MEMORY.md"))
	if err != nil {
		return Document{}, err
	}
	if tool {
		if _, _, err := Overflow(old); err != nil {
			return Document{}, err
		}
	}
	content, err := change(old)
	if err != nil {
		return Document{}, err
	}
	author := operator
	if guardRules {
		author = agent
		if !slices.Equal(rawRules(old), rawRules(content)) {
			return Document{}, ErrRuleProtected
		}
	}
	content = redactUpdate(old, content)
	kept, archived, err := Overflow(content)
	if err != nil {
		return Document{}, err
	}
	if err := s.saveUpdate(key, dir, old, content, kept, archived, &Record{Author: author, Kind: kind}); err != nil {
		return Document{}, err
	}
	return s.describe(key, kept)
}

func rawRules(content string) []string {
	return slices.DeleteFunc(lines(content), func(line string) bool { return !IsRule(line) })
}

func redactUpdate(old, content string) string {
	rules := rawRules(old)
	rows := strings.Split(content, "\n")
	for i, line := range rows {
		if !IsRule(line) || !slices.Contains(rules, line) {
			rows[i] = redact.String(line)
		}
	}
	return strings.Join(rows, "\n")
}
