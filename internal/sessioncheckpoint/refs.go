package sessioncheckpoint

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	sessionRefNamespace = "refs/compozy/sessions/"
	baselineRefSuffix   = "/baseline"
)

// RefOwners protects durable refs and any session that captures during a sweep.
type RefOwners struct {
	sessions  sync.Map
	refs      map[string]bool
	baselines map[recoveryBaseline]bool
}

func (o *RefOwners) KeepSession(id string) {
	o.sessions.Store(checksum(id)[:16], true)
}

func (o *RefOwners) Keep(root, ref string) {
	if root == "" || ref == "" {
		return
	}
	if o.refs == nil {
		o.refs = make(map[string]bool)
	}
	key := checksum(root) + ".git/" + ref
	o.refs[key] = true
	if strings.HasSuffix(ref, baselineRefSuffix) {
		o.refs[skippedRef(key)] = true
	}
}

type recoveryBaseline struct {
	dir, owner, tree string
}

// The journal can outlive the original checkpoint, even after a session deletion.
func (o *RefOwners) KeepRecoveryBaseline(root, id, tree string) {
	if o.baselines == nil {
		o.baselines = make(map[recoveryBaseline]bool)
	}
	o.baselines[recoveryBaseline{checksum(root) + ".git", checksum(id)[:16], tree}] = true
}

func (o *RefOwners) NeedsBaseline(root, id, tree string) bool {
	return len(o.baselines) != 0 && o.baselines[recoveryBaseline{checksum(root) + ".git", checksum(id)[:16], tree}]
}

func (o *RefOwners) unowned(dir, ref, oid string) bool {
	path, ok := strings.CutPrefix(ref, sessionRefNamespace)
	if !ok || o.refs[dir+"/"+ref] {
		return false
	}
	owner, rest, ok := strings.Cut(path, "/")
	if !ok || len(owner) != 16 {
		return false
	}
	msg, kind, ok := strings.Cut(rest, "/")
	if !ok || len(msg) != 20 || !strings.HasPrefix(msg, "msg-") ||
		(kind != "baseline" && kind != "after" && kind != "skipped") {
		return false
	}
	if kind == "baseline" && o.baselines[recoveryBaseline{dir, owner, oid}] {
		return false
	}
	_, protected := o.sessions.Load(owner)
	return !protected
}

// ReconcileRefs also visits checkouts whose session directories no longer exist.
// The capture lock protects enumeration and conditional removal of the original OIDs.
func (s *Store) ReconcileRefs(ctx context.Context, owners *RefOwners) error {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failures []error
	for _, entry := range entries {
		hash, ok := strings.CutSuffix(entry.Name(), ".git")
		if !ok || !entry.IsDir() || len(hash) != 64 || !validOID(hash) {
			continue
		}
		dir := filepath.Join(s.dir, entry.Name())
		release, err := s.locks.Acquire(ctx, dir)
		if err != nil {
			return errors.Join(err, errors.Join(failures...))
		}
		g := gitRepo{dir: dir, gitDir: dir}
		err = g.removeUnowned(ctx, owners)
		release()
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (g gitRepo) removeUnowned(ctx context.Context, owners *RefOwners) error {
	if _, err := os.Stat(filepath.Join(g.dir, "HEAD")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if pinned, err := hasRefs(g.dir); err != nil || !pinned {
		return err
	}
	data, err := g.run(ctx, "for-each-ref", "--format=%(objectname) %(refname)", sessionRefNamespace)
	if err != nil {
		return err
	}
	var commands strings.Builder
	for line := range strings.SplitSeq(string(data), "\n") {
		oid, ref, ok := strings.Cut(line, " ")
		if ok && validOID(oid) && owners.unowned(filepath.Base(g.dir), ref, oid) {
			fmt.Fprintf(&commands, "delete %s\x00%s\x00", ref, oid)
		}
	}
	if commands.Len() == 0 {
		return nil
	}
	_, err = g.input(ctx, strings.NewReader(commands.String()), "update-ref", "--no-deref", "-z", "--stdin")
	return err
}
