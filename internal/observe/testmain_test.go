package observe

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/testutil/storeseed"
)

const observeOrphanArg = "--observe-orphan"

var observeTestGlobalSeed *storeseed.Seed

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == observeOrphanArg {
		// Report readiness only after exec. Bound the lifetime if the test runner exits.
		if _, err := fmt.Fprintln(os.Stdout, os.Getpid()); err != nil {
			os.Exit(1)
		}
		<-time.After(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(runObserveTests(m))
}

func runObserveTests(m *testing.M) (code int) {
	seed, err := storeseed.NewGlobal(context.Background())
	if err != nil {
		reportObserveTestMainError("create global seed: %v", err)
		return 1
	}
	defer func() {
		if err := seed.Close(); err != nil {
			reportObserveTestMainError("close global seed: %v", err)
			if code == 0 {
				code = 1
			}
		}
	}()

	observeTestGlobalSeed = seed
	return m.Run()
}

func reportObserveTestMainError(format string, args ...any) {
	if _, err := fmt.Fprintf(os.Stderr, "observe tests: "+format+"\n", args...); err != nil {
		panic(err)
	}
}
