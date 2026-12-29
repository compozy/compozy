//go:build darwin && integration

package sessiondb

import (
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/store"
)

func TestSessionDBIdleFootprint(t *testing.T) {
	t.Parallel()
	t.Run("Should release the physical footprint of forty open sessions for three cycles", func(t *testing.T) {
		t.Parallel()
		const child = "COMPOZY_TEST_SESSION_FOOTPRINT"
		if os.Getenv(child) == "1" {
			synctest.Test(t, measureSessionFootprint)
			return
		}
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSessionDBIdleFootprint$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("footprint child: %v\n%s", err, output)
		}
		t.Logf("%s", output)
	})
}

func measureSessionFootprint(t *testing.T) {
	t.Helper()
	databases := make([]*SessionDB, 40)
	for i := range databases {
		databases[i] = openTestSessionDB(t, fmt.Sprintf("sess-footprint-%d", i))
	}
	for _, db := range databases {
		createCacheFixture(t, db)
	}
	footprint := func() uint64 {
		t.Helper()
		// Apply the same Go heap policy at each measurement to isolate SQLite.
		debug.FreeOSMemory()
		current, _, err := procutil.ProcessFootprint()
		if err != nil || current == 0 {
			t.Fatalf("physical footprint = %d, error = %v", current, err)
		}
		return current
	}
	var firstIdle uint64
	// Each session reads through its own read pool. Idle readers close after one
	// minute, so each cycle must read the same data on both paths.
	readCachePages(t, databases, true)
	for cycle := 1; cycle <= 3; cycle++ {
		time.Sleep(15 * time.Second)
		before := store.SQLiteCacheBytes()
		full := sampleWriterCaches(t, databases...)
		// Only writer checkouts changed the total. Reader pages cannot satisfy the writer floor.
		if growth := full - before; growth < int64(len(databases))*(1500<<10) {
			t.Fatalf("writer caches grew by only %d bytes in cycle %d", growth, cycle)
		}
		for _, db := range databases {
			if err := db.readDB.PingContext(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		peak, all := footprint(), store.SQLiteCacheBytes()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		idle, released := footprint(), store.SQLiteCacheBytes()
		t.Logf("cycle=%d peak=%d idle=%d cache_before=%d cache_after=%d reader_growth=%d",
			cycle, peak, idle, full, released, all-full)
		if full < int64(len(databases))*(1500<<10) || released >= full/2 {
			t.Fatalf("writer caches = %d before release, %d after release", full, released)
		}
		if idle*2 >= peak {
			t.Fatalf("idle footprint %d must be below half the peak %d", idle, peak)
		}
		if cycle == 1 {
			firstIdle = idle
		}
		if cycle == 3 && idle*100 > firstIdle*110 {
			t.Fatalf("third idle footprint %d exceeds 110%% of the first %d", idle, firstIdle)
		}
		for _, db := range databases {
			if stats := db.db.Stats(); stats.Idle != 2 || stats.OpenConnections != 2 {
				t.Fatalf("writer connections after idle release = %+v", stats)
			}
			if stats := db.readDB.Stats(); stats.OpenConnections != 0 {
				t.Fatalf("reader connections after idle release = %+v", stats)
			}
		}
		readCachePages(t, databases, true)
	}
}
