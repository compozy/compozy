package agentimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/redact"
)

const (
	maxAgents = 24
	maxFiles  = 500
	maxText   = 2 << 20
	maxTotal  = 20 << 20
)

func fingerprint(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		if _, err := fmt.Fprintf(h, "%d:%s", len(p), p); err != nil {
			return ""
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// A reader holds the root for one pass. Each component opens relative to its
// parent handle. The same rules apply to discovery and to SQLite sidecars.
type reader struct {
	root             *fileutil.Directory
	ctx              context.Context
	sum              hash.Hash
	files, remaining int
	err              error
}

func openReader(ctx context.Context, path string) (*reader, error) {
	if !filepath.IsAbs(path) {
		return nil, ErrInvalid
	}
	root, err := fileutil.OpenDirectory(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	return &reader{root: root, ctx: ctx, sum: sha256.New(), remaining: maxTotal}, nil
}

func (r *reader) directory(path string) *fileutil.Directory {
	d := r.root
	if path == "" || path == "." {
		return d
	}
	if !filepath.IsLocal(path) {
		return nil
	}
	for part := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		if part == "." || part == "" {
			continue
		}
		next, err := d.OpenDirectory(part)
		if d != r.root {
			closeImportFile(d)
		}
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				r.err = ErrUnavailable
			}
			return nil
		}
		d = next
	}
	return d
}

func (r *reader) names(path string) []string {
	d := r.directory(path)
	if d == nil {
		return nil
	}
	if d != r.root {
		defer closeImportFile(d)
	}
	names, err := d.ReadDir()
	if err != nil {
		r.err = ErrInvalid
		return nil
	}
	slices.Sort(names)
	return names
}

func (r *reader) folder(path string) bool {
	d := r.directory(path)
	if d == nil {
		return false
	}
	if d != r.root {
		closeImportFile(d)
	}
	return true
}

func (r *reader) open(path string) *os.File {
	if r.err != nil || r.ctx.Err() != nil {
		return nil
	}
	d := r.directory(filepath.Dir(path))
	if d == nil {
		return nil
	}
	if d != r.root {
		defer closeImportFile(d)
	}
	f, err := d.OpenSingleLinkFile(filepath.Base(path))
	if err != nil {
		if errors.Is(err, os.ErrPermission) || !errors.Is(err, os.ErrNotExist) && isDatabaseFile(path) {
			r.err = ErrUnavailable
		}
		return nil
	}
	r.files++
	if r.files > maxFiles {
		closeImportFile(f)
		r.err = ErrInvalid
		return nil
	}
	return f
}

func (r *reader) bytes(path string, limit int) []byte {
	f := r.open(path)
	if f == nil {
		return nil
	}
	defer closeImportFile(f)
	limit = min(limit, r.remaining)
	data, err := io.ReadAll(io.LimitReader(f, int64(limit+1)))
	if err != nil || len(data) > limit {
		r.err = ErrInvalid
		return nil
	}
	r.remaining -= len(data)
	if _, err := fmt.Fprintf(r.sum, "%d:%s:%d:", len(path), path, len(data)); err != nil {
		r.err = ErrInvalid
		return nil
	}
	if _, err := r.sum.Write(data); err != nil {
		r.err = ErrInvalid
		return nil
	}
	return data
}

func (r *reader) text(path string) string {
	b := r.bytes(path, maxText)
	if !utf8.Valid(b) || slices.Contains(b, 0) {
		return ""
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

func (r *reader) finish(b Bundle) (Bundle, error) {
	if r.err != nil || r.ctx.Err() != nil || len(b.entries) > 5000 {
		return Bundle{}, ErrInvalid
	}
	b.digest = hex.EncodeToString(r.sum.Sum(nil))
	return b, nil
}

var safeID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func validID(id string) bool {
	return safeID.MatchString(id) && redact.String(id) == id
}

func safeFolder(name string) bool {
	if !validID(name) || redact.IsSecretName(name) {
		return false
	}
	switch strings.ToLower(name) {
	case "sessions", "session", "credentials", "auth", "sign-in", "login", "logins", "history",
		"signins": //nolint:misspell // Literal directory name for sign-in data.
		return false
	}
	return true
}

func candidate(product, root, folder, key, name string) Candidate {
	if name == "" || len(name) > 120 || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		assignment.MatchString(name) ||
		strings.ContainsAny(name, "/\\\r\n") ||
		redact.String(name) != name {
		name = product
	}
	return Candidate{
		ID:      fingerprint(product, root, folder, key),
		Product: product,
		Name:    name,
		root:    root,
		folder:  folder,
		key:     key,
	}
}

func (b *Bundle) add(kind, title, body, key string) {
	if strings.TrimSpace(body) != "" {
		b.entries = append(b.entries, entry{kind: kind, title: title, body: body, key: key})
	}
}

func (b *Bundle) markdown(r *reader, root string, files ...string) {
	for _, file := range files {
		b.add(KindInstructions, file, r.text(filepath.Join(root, file)), file)
	}
}

func (b *Bundle) skills(r *reader, path string, depth int, bundled map[string]bool) {
	if depth == 0 || r.err != nil {
		return
	}
	for _, name := range r.names(path) {
		if !safeFolder(name) {
			continue
		}
		child := filepath.Join(path, name)
		names := r.names(child)
		if !slices.Contains(names, skillFile) {
			if len(names) > 0 {
				b.skills(r, child, depth-1, bundled)
			}
			continue
		}
		e := entry{kind: KindSkill, title: name, key: name}
		switch {
		case bundled[name]:
			e.reason = ReasonBundled
		default:
			e.body = r.text(filepath.Join(child, skillFile))
			if e.body == "" {
				continue
			}
			if slices.Contains(names, "scripts") || slices.Contains(names, "hooks") ||
				slices.Contains(names, ".mcp.json") {
				e.reason = ReasonSuspicious
			}
		}
		b.entries = append(b.entries, e)
	}
}

func defaults(home string) []Source {
	return []Source{
		hermes{home, os.Getenv("HERMES_HOME")},
		openClaw{home, os.Getenv("OPENCLAW_STATE_DIR")},
		openBot{home, os.Getenv("APPDATA")},
	}
}

// A close error must not reverse a committed import or disclose the path.
func closeImportFile(file io.Closer) {
	if err := file.Close(); err != nil {
		slog.Warn("Could not close an agent import file.")
	}
}

func detectionError(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return ErrUnavailable
}
