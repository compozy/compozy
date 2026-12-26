//go:build windows

package procutil

import "testing"

func TestWindowsIdleSleepAssertion(t *testing.T) {
	t.Parallel()
	done, release, err := HoldIdleSleep(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if done == nil || release == nil {
		t.Fatal("missing Windows idle sleep assertion handles")
	}
	select {
	case err := <-done:
		t.Fatalf("Windows idle sleep assertion ended before release: %v", err)
	default:
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if _, open := <-done; open {
		t.Fatal("Windows idle sleep assertion remained open after release")
	}
}
