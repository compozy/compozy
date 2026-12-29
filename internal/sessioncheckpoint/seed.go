package sessioncheckpoint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	seedTimeout    = 10 * time.Minute
	seedMinBackoff = time.Minute
	seedMaxBackoff = 30 * time.Minute
	seedNiceness   = 10
	seedRecordFile = "compozy-seed.json"
	seedScratch    = "seed-"
)

// A deadline cause keeps the capture_timeout reason while the import continues.
var errSeedPending = fmt.Errorf("checkpoint seed is not ready: %w", context.DeadlineExceeded)

// seeder imports one source tree at a time. An import outlives the capture that
// started it, so a large repository does not restart the copy on each prompt.
type seeder struct {
	lifetime context.Context
	stop     context.CancelFunc
	slot     chan struct{}
	treeSlot chan struct{}
	tasks    sync.WaitGroup
	mu       sync.Mutex
	runs     map[string]*seedRun
	treeRuns map[string]bool
	retries  map[string]seedRetry
}

type seedRun struct {
	done chan struct{}
	err  error
}

type seedRetry struct {
	delay time.Duration
	after time.Time
}

func newSeeder() *seeder {
	lifetime, stop := context.WithCancel(context.Background())
	return &seeder{
		lifetime: lifetime, stop: stop, slot: make(chan struct{}, 1),
		runs: make(map[string]*seedRun), retries: make(map[string]seedRetry),
		treeSlot: make(chan struct{}, 1), treeRuns: make(map[string]bool),
	}
}

// start returns a run only to the capture that may wait for it: the one that
// found no import in progress. All other captures stay degraded.
func (q *seeder) start(dir string, task func(context.Context) error) *seedRun {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.lifetime.Err() != nil || q.runs[dir] != nil || time.Now().Before(q.retries[dir].after) {
		return nil
	}
	run := &seedRun{done: make(chan struct{})}
	q.runs[dir] = run
	admitted := false
	select {
	case q.slot <- struct{}{}:
		admitted = true
	default:
	}
	q.tasks.Go(func() {
		err := q.run(q.slot, admitted, task)
		q.settle(dir, run, err)
	})
	if !admitted {
		return nil
	}
	return run
}

// Private writes must not delay imports, even for a new HEAD in the same checkout.
// A busy write slot leaves the next write under the caller's deadline.
func (q *seeder) startTree(dir string, write func(context.Context) error) <-chan error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.lifetime.Err() != nil || q.treeRuns[dir] {
		return nil
	}
	select {
	case q.treeSlot <- struct{}{}:
	default:
		return nil
	}
	done := make(chan error, 1)
	q.treeRuns[dir] = true
	q.tasks.Go(func() {
		err := q.run(q.treeSlot, true, write)
		q.mu.Lock()
		delete(q.treeRuns, dir)
		q.mu.Unlock()
		done <- err
	})
	return done
}

func (q *seeder) run(slot chan struct{}, admitted bool, task func(context.Context) error) error {
	if !admitted {
		select {
		case slot <- struct{}{}:
		case <-q.lifetime.Done():
			return q.lifetime.Err()
		}
	}
	defer func() { <-slot }()
	ctx, cancel := context.WithTimeout(q.lifetime, seedTimeout)
	defer cancel()
	return task(ctx)
}

func (q *seeder) settle(dir string, run *seedRun, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.runs, dir)
	if err == nil {
		delete(q.retries, dir)
	} else {
		delay := min(max(2*q.retries[dir].delay, seedMinBackoff), seedMaxBackoff)
		q.retries[dir] = seedRetry{delay: delay, after: time.Now().Add(delay)}
	}
	run.err = err
	close(run.done)
}

func (q *seeder) active(dir string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.runs[dir] != nil || q.treeRuns[dir]
}

// Shutdown cancels and joins both imports and private writes.
func (s *Store) Shutdown(ctx context.Context) error {
	s.seeds.mu.Lock()
	s.seeds.stop()
	s.seeds.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.seeds.tasks.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for checkpoint seeds: %w", ctx.Err())
	}
}

// Import a tree without commit history or a permanent dependency on source objects.
func (s *Store) seed(ctx context.Context, c *checkout) error {
	if c.tree == "" {
		return nil
	}
	if c.shadow.hasTree(ctx, c.tree) {
		return nil
	}
	kind, err := c.source.value(ctx, "cat-file", "-t", c.tree)
	if err != nil {
		return err
	}
	if kind != "tree" {
		c.tree = ""
		return nil
	}
	job := seedImport{
		store: s.dir, tree: c.tree, source: c.source,
		shadow: gitRepo{dir: c.shadow.dir, gitDir: c.shadow.gitDir},
	}
	job.source.nice, job.shadow.nice = seedNiceness, seedNiceness
	run := s.seeds.start(c.shadow.dir, job.run)
	if run == nil {
		return errSeedPending
	}
	select {
	case <-run.done:
		return run.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g gitRepo) hasTree(ctx context.Context, tree string) bool {
	_, err := g.run(ctx, "cat-file", "-e", tree+"^{tree}")
	return err == nil
}

// seedRecord names the one complete pack of a shadow. A .keep file excludes it
// from repacking, so the shadows of sibling worktrees can share it by hard link.
type seedRecord struct {
	CommonDir string `json:"common_dir"`
	Base      string `json:"base"`
	Pack      string `json:"pack"`
	Last      string `json:"last,omitempty"`
}

func readSeedRecord(dir string) (seedRecord, bool) {
	data, _, err := fileutil.ReadRegularFile(filepath.Join(dir, seedRecordFile))
	if err != nil {
		return seedRecord{}, false
	}
	var record seedRecord
	if json.Unmarshal(data, &record) != nil || !validOID(record.Base) || !validOID(record.Pack) {
		return seedRecord{}, false
	}
	if _, err := os.Lstat(packFile(dir, record.Pack, ".idx")); err != nil {
		return seedRecord{}, false
	}
	return record, true
}

func (r seedRecord) write(dir string) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return fileutil.AtomicWriteFile(filepath.Join(dir, seedRecordFile), data, 0o600)
}

func packFile(dir, pack, extension string) string {
	return filepath.Join(dir, "objects", "pack", "pack-"+pack+extension)
}

type seedImport struct {
	store, tree    string
	source, shadow gitRepo
}

func (i seedImport) run(ctx context.Context) (err error) {
	// Only one import runs for each shadow. An older directory belongs to a crash.
	stale, err := filepath.Glob(filepath.Join(i.shadow.dir, seedScratch+"*"))
	if err != nil {
		return err
	}
	for _, dir := range stale {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	scratch, err := os.MkdirTemp(i.shadow.dir, seedScratch)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(scratch)) }()
	common, err := i.source.value(ctx, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	record, found := readSeedRecord(i.shadow.dir)
	if !found {
		record, found = i.adopt(ctx, common, scratch)
		if found && i.shadow.hasTree(ctx, i.tree) {
			return nil
		}
	}
	pack, err := i.pack(ctx, scratch, record)
	if err != nil {
		return err
	}
	if err := publishPack(scratch, i.shadow.dir, pack, !found); err != nil {
		return err
	}
	if !found {
		record = seedRecord{CommonDir: common, Base: i.tree, Pack: pack}
	}
	record.Last = i.tree
	if !i.shadow.hasTree(ctx, i.tree) {
		return errors.Join(errors.New("checkpoint seed is incomplete"), ctx.Err())
	}
	return record.write(i.shadow.dir)
}

// pack copies the objects that the known trees do not contain. A single tree has
// almost no delta candidates, so the search costs more CPU than it saves disk.
func (i seedImport) pack(ctx context.Context, scratch string, record seedRecord) (string, error) {
	var revisions strings.Builder
	revisions.WriteString(i.tree + "\n")
	for _, known := range []string{record.Base, record.Last} {
		if known != "" && i.source.hasTree(ctx, known) && i.shadow.hasTree(ctx, known) {
			revisions.WriteString("^" + known + "\n")
		}
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return "", err
	}
	packed := make(chan error, 1)
	go func() {
		err := i.source.stream(ctx, strings.NewReader(revisions.String()), writer,
			"pack-objects", "--stdout", "--revs", "--quiet", "--window=0")
		packed <- errors.Join(err, writer.Close())
	}()
	base := filepath.Join(scratch, "pack")
	out, indexErr := i.shadow.input(ctx, reader, "index-pack", "--stdin", "-o", base+".idx", base+".pack")
	err = errors.Join(indexErr, reader.Close(), <-packed)
	if err != nil {
		return "", err
	}
	_, id, _ := strings.Cut(strings.TrimSpace(string(out)), "\t")
	if !validOID(id) {
		return "", errors.New("invalid checkpoint pack ID")
	}
	return id, nil
}

// eachPackFile visits the index last. Git ignores a pack without an index.
func eachPackFile(place func(extension string) error) error {
	for _, extension := range []string{".pack", ".rev", ".idx"} {
		err := place(extension)
		// Older Git versions do not write a reverse index.
		if err != nil && (extension != ".rev" || !errors.Is(err, os.ErrNotExist)) {
			return err
		}
	}
	return nil
}

func publishPack(scratch, dir, pack string, keep bool) error {
	if err := os.MkdirAll(filepath.Join(dir, "objects", "pack"), 0o700); err != nil {
		return err
	}
	if keep {
		if err := os.WriteFile(packFile(dir, pack, ".keep"), nil, 0o600); err != nil {
			return err
		}
	}
	return eachPackFile(func(extension string) error {
		return os.Rename(filepath.Join(scratch, "pack"+extension), packFile(dir, pack, extension))
	})
}

// adopt links the complete pack of another worktree of the same repository.
// Each failure leaves the import with a full copy from the source.
func (i seedImport) adopt(ctx context.Context, common, scratch string) (seedRecord, bool) {
	entries, err := os.ReadDir(i.store)
	if err != nil {
		return seedRecord{}, false
	}
	for _, entry := range entries {
		dir := filepath.Join(i.store, entry.Name())
		if dir == i.shadow.dir || !entry.IsDir() || !strings.HasSuffix(entry.Name(), ".git") {
			continue
		}
		record, ok := readSeedRecord(dir)
		if !ok || record.CommonDir != common || !i.source.hasTree(ctx, record.Base) {
			continue
		}
		if linkPack(dir, scratch, record.Pack) != nil || publishPack(scratch, i.shadow.dir, record.Pack, true) != nil {
			continue
		}
		record.Last = ""
		if i.shadow.hasTree(ctx, record.Base) && record.write(i.shadow.dir) == nil {
			return record, true
		}
	}
	return seedRecord{}, false
}

func linkPack(dir, scratch, pack string) error {
	return eachPackFile(func(extension string) error {
		target := filepath.Join(scratch, "pack"+extension)
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return os.Link(packFile(dir, pack, extension), target)
	})
}

// releaseSeed returns an unused complete pack to ordinary Git expiry.
func (s *Store) releaseSeed(dir string, cutoff time.Time) error {
	record, ok := readSeedRecord(dir)
	if !ok {
		return removeOrphanKeeps(dir)
	}
	info, err := os.Lstat(filepath.Join(dir, seedRecordFile))
	if err != nil || info.ModTime().After(cutoff) {
		return err
	}
	if err := forgetCollection(dir); err != nil {
		return err
	}
	// Remove the record first. A crash then leaves an orphan .keep file, never a false donor.
	return errors.Join(
		os.Remove(filepath.Join(dir, seedRecordFile)),
		os.Remove(packFile(dir, record.Pack, ".keep")),
	)
}

// A crash between the pack and its record would protect the pack forever.
func removeOrphanKeeps(dir string) error {
	keeps, err := filepath.Glob(filepath.Join(dir, "objects", "pack", "pack-*.keep"))
	if err != nil || len(keeps) == 0 {
		return err
	}
	if err := forgetCollection(dir); err != nil {
		return err
	}
	for _, keep := range keeps {
		err = errors.Join(err, os.Remove(keep))
	}
	return err
}
