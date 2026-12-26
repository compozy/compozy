package testutil

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Concurrent full migrations contend for the process-wide modernc allocator lock.
var GlobalMigrationSlots = make(chan struct{}, MigrationSlotCount(os.Getenv("COMPOZY_GO_GLOBALDB_UPGRADE_SLOTS")))

func MigrationSlotCount(raw string) int {
	count, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || count < 1 {
		return 2
	}
	return count
}

func AcquireMigrationSlot(ctx context.Context, slots chan struct{}, required bool) (func(), error) {
	if !required {
		return func() {}, nil
	}
	select {
	case slots <- struct{}{}:
		return sync.OnceFunc(func() { <-slots }), nil
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for global migration upgrade slot: %w", ctx.Err())
	}
}
