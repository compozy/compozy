package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/compozy/compozy/internal/store"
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

	t.Run("Should refuse a reservation canceled after the initial context check", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			registry := NewCheckoutReservationRegistry()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			release, err := registry.EnterShared(cancelAfterCheckoutCheck{ctx, cancel}, root)
			if !errors.Is(err, context.Canceled) || release != nil {
				t.Fatalf("expected cancellation before admission, got %v", err)
			}
			awaitCheckout(t, requestCheckout(t, registry.ReserveExclusive, root))()
		})
	})

	t.Run("Should reserve only the family members that share the archive timestamp", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		root := h.stoppedSource(t, "", "")
		earlier := h.stoppedSource(t, h.worktrees.add(t, store.DefaultProfileID), root.ID, store.SubagentSpawnRole)
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, earlier.ID); err != nil {
			t.Fatal(err)
		}
		child := h.stoppedSource(t, "", root.ID, store.SubagentSpawnRole)
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, root.ID); err != nil {
			t.Fatal(err)
		}
		registry := &unarchiveReservations{CheckoutReservationRegistry: h.manager.checkpoints.reservations}
		h.manager.checkpoints.reservations = registry
		if _, err := h.manager.Unarchive(t.Context(), h.workspaceID, root.ID); err != nil {
			t.Fatal(err)
		}
		if len(registry.paths) != 2 || registry.paths[0] != registry.paths[1] {
			t.Fatalf("expected reservations for the root and its inherited checkout, got %v", registry.paths)
		}
		if !h.archivedAt(t, earlier.ID) || h.archivedAt(t, root.ID) || h.archivedAt(t, child.ID) {
			t.Fatal("only the independently archived child must remain archived")
		}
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

type cancelAfterCheckoutCheck struct {
	context.Context
	cancel context.CancelFunc
}

func (c cancelAfterCheckoutCheck) Err() error {
	err := c.Context.Err()
	c.cancel()
	return err
}

type unarchiveReservations struct {
	CheckoutReservationRegistry
	paths []string
}

func (r *unarchiveReservations) EnterShared(ctx context.Context, root string) (func(), error) {
	r.paths = append(r.paths, root)
	return r.CheckoutReservationRegistry.EnterShared(ctx, root)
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
