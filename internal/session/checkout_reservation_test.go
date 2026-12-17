package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
)

func TestCheckoutReservationRegistry(t *testing.T) {
	t.Parallel()

	t.Run("Should wait for all overlapping owners and admit unrelated siblings", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		src := filepath.Join(root, "src")
		nested := filepath.Join(src, "pkg")
		if err := os.MkdirAll(nested, 0o700); err != nil {
			t.Fatal(err)
		}
		synctest.Test(t, func(t *testing.T) {
			registry := NewCheckoutReservationRegistry()
			first, err := registry.EnterShared(t.Context(), src)
			if err != nil {
				t.Fatal(err)
			}
			second, err := registry.EnterShared(t.Context(), nested)
			if err != nil {
				t.Fatal(err)
			}
			wait := requestCheckout(t, registry.ReserveExclusive, src)
			first()
			first()
			requireCheckoutWaiting(t, wait)
			second()
			release := awaitCheckout(t, wait)

			parent := requestCheckout(t, registry.EnterShared, root)
			child := requestCheckout(t, registry.EnterShared, nested)
			other := requestCheckout(t, registry.ReserveExclusive, src)
			requireCheckoutWaiting(t, parent)
			requireCheckoutWaiting(t, child)
			requireCheckoutWaiting(t, other)
			sibling := requestCheckout(t, registry.ReserveExclusive, filepath.Join(root, "src-other"))
			awaitCheckout(t, sibling)()
			release()
			// Either the exclusive holder or the shared pair can acquire first.
			for range 3 {
				synctest.Wait()
				var got checkoutResult
				select {
				case got = <-parent:
				case got = <-child:
				case got = <-other:
				default:
					t.Fatal("no reservation advanced")
				}
				if got.err != nil {
					t.Fatal(got.err)
				}
				got.release()
			}
		})
	})

	t.Run("Should cancel a blocked alias without leaking a reservation", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(root, alias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		synctest.Test(t, func(t *testing.T) {
			registry := NewCheckoutReservationRegistry()
			release, err := registry.ReserveExclusive(t.Context(), root)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := requestCheckout(t, func(_ context.Context, path string) (func(), error) {
				return registry.EnterShared(ctx, path)
			}, alias)
			requireCheckoutWaiting(t, result)
			cancel()
			if got := <-result; !errors.Is(got.err, context.Canceled) || got.release != nil {
				t.Fatalf("expected canceled reservation, got %v", got.err)
			}
			release()
			awaitCheckout(t, requestCheckout(t, registry.ReserveExclusive, alias))()
		})
	})
}

type checkoutResult struct {
	release func()
	err     error
}

func requestCheckout(
	t *testing.T,
	acquire func(context.Context, string) (func(), error),
	path string,
) <-chan checkoutResult {
	t.Helper()
	result := make(chan checkoutResult, 1)
	go func() {
		release, err := acquire(t.Context(), path)
		result <- checkoutResult{release, err}
	}()
	return result
}

func requireCheckoutWaiting(t *testing.T, result <-chan checkoutResult) {
	t.Helper()
	synctest.Wait()
	select {
	case <-result:
		t.Fatal("reservation completed before the conflicting holder released")
	default:
	}
}

func awaitCheckout(t *testing.T, result <-chan checkoutResult) func() {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-result:
		if got.err != nil {
			t.Fatal(got.err)
		}
		return got.release
	default:
		t.Fatal("the reservation did not complete")
		return nil
	}
}
