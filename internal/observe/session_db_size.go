package observe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/store/telemetrydb"
)

// The measurement stats every session database on disk. Clients poll status each 10 seconds, so a shorter
// lifetime measures again on every poll. A new session folder does not end the lifetime for the same reason.
const sessionDBSizeCacheTTL = time.Minute

// sessionDBSizeCache shares one measurement of the session databases between all health reads.
type sessionDBSizeCache struct {
	mu sync.Mutex
	// measure replaces totalSessionDBSize in tests.
	measure func(ctx context.Context, sessionsDir string) (int64, error)
	last    sessionDBSizeMeasurement
	// running closes when the measurement in progress ends. It is nil when none runs.
	running chan struct{}
}

type sessionDBSizeMeasurement struct {
	known      bool
	expired    bool
	dir        string
	measuredAt time.Time
	sizeBytes  int64
}

func (m sessionDBSizeMeasurement) fresh(now time.Time) bool {
	age := now.Sub(m.measuredAt)
	return !m.expired && age >= 0 && age < sessionDBSizeCacheTTL
}

func (o *Observer) invalidateSessionDBSizeCache() {
	if o == nil {
		return
	}
	o.sessionDBSize.mu.Lock()
	o.sessionDBSize.last.expired = true
	o.sessionDBSize.mu.Unlock()
}

// read returns a fresh measurement. One reader measures at a time, and the others get the last known size.
func (c *sessionDBSizeCache) read(ctx context.Context, sessionsDir string, now time.Time) (int64, error) {
	dir := strings.TrimSpace(sessionsDir)
	if dir == "" {
		return 0, nil
	}
	for {
		c.mu.Lock()
		last, running := c.last, c.running
		known := last.known && last.dir == dir
		if known && (running != nil || last.fresh(now)) {
			c.mu.Unlock()
			return last.sizeBytes, nil
		}
		if running == nil {
			running = make(chan struct{})
			c.running = running
			c.mu.Unlock()
			return c.refresh(ctx, dir, now, running)
		}
		c.mu.Unlock()

		select {
		case <-running:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
}

// refresh measures with the context of its reader, so that a reader that leaves also ends the work.
func (c *sessionDBSizeCache) refresh(
	ctx context.Context,
	dir string,
	now time.Time,
	running chan struct{},
) (int64, error) {
	var result sessionDBSizeMeasurement
	defer func() {
		c.mu.Lock()
		if result.known {
			c.last = result
		}
		c.running = nil
		c.mu.Unlock()
		close(running)
	}()

	measure := c.measure
	if measure == nil {
		measure = totalSessionDBSize
	}
	total, err := measure(ctx, dir)
	if err != nil {
		return 0, err
	}
	result = sessionDBSizeMeasurement{known: true, dir: dir, measuredAt: now, sizeBytes: total}
	return total, nil
}

func totalSessionDBSize(ctx context.Context, sessionsDir string) (int64, error) {
	cleanDir := strings.TrimSpace(sessionsDir)
	if cleanDir == "" {
		return 0, nil
	}

	dir, err := os.Open(cleanDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	// Unsorted ReadDir avoids O(N log N) sorting and reuses d_type from getdirentries.
	entries, readErr := dir.ReadDir(-1)
	closeErr := dir.Close()
	if readErr != nil {
		return 0, readErr
	}
	if closeErr != nil {
		return 0, closeErr
	}

	var total int64
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if !entry.IsDir() {
			continue
		}

		size, err := databaseSize(store.SessionDBFile(filepath.Join(cleanDir, entry.Name())))
		if err != nil {
			return 0, err
		}
		total += size
	}

	return total, nil
}

// globalDatabaseSize counts the main database and the two databases that the daemon keeps beside it.
func globalDatabaseSize(path string) (int64, error) {
	if strings.TrimSpace(path) == "" {
		return 0, nil
	}
	var total int64
	for _, file := range [3]string{path, telemetrydb.Path(path), searchdb.Path(path)} {
		size, err := databaseSize(file)
		if err != nil {
			return 0, err
		}
		total += size
	}
	return total, nil
}

func databaseSize(path string) (int64, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return 0, nil
	}

	var total int64
	candidates := [3]string{cleanPath, cleanPath + "-wal", cleanPath + "-shm"}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return 0, err
		}
		if !info.IsDir() {
			total += info.Size()
		}
	}

	return total, nil
}
