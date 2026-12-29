package profiling

import (
	"bytes"
	"context"
	"errors"
	"runtime/pprof"
	"testing"
)

// CPU profiling and the label gate are process-wide.
func TestProfileCapture(t *testing.T) {
	t.Run("Should write a goroutine leak snapshot", func(t *testing.T) {
		var dst bytes.Buffer
		if err := Capture(t.Context(), &dst, "goroutineleak", 1); err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(dst.Bytes(), []byte{0x1f, 0x8b}) || Windowed("goroutineleak") {
			t.Fatal("expected a gzip snapshot")
		}
	})
	t.Run("Should label work only during capture", func(t *testing.T) {
		read := func(ctx context.Context) string { label, _ := pprof.Label(ctx, "operation"); return label }
		if got := Operation(t.Context(), "search.index", read); got != "" {
			t.Fatalf("idle operation = %q", got)
		}
		active.Add(1)
		defer active.Add(-1)
		if got := Operation(t.Context(), "search.index", read); got != "search.index" {
			t.Fatalf("operation = %q", got)
		}
	})
	t.Run("Should interrupt a background sample and reserve CPU for one caller", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		done := make(chan struct{})
		owner := cpuOwner{interrupt: cancel, done: done}
		acquired := make(chan error, 1)
		go func() { acquired <- owner.acquire(t.Context()) }()
		<-ctx.Done()
		close(done)
		if err := <-acquired; err != nil {
			t.Fatal(err)
		}
		defer owner.release()
		if !errors.Is(context.Cause(ctx), ErrBusy) || !errors.Is(owner.acquire(t.Context()), ErrBusy) {
			t.Fatal("CPU was not reserved")
		}
	})
}
