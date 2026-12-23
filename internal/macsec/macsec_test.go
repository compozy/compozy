package macsec_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/macsec/macsectest"
)

var foreignItem = macsec.Item{Service: "Synthetic Safe Storage", Account: "Synthetic"}

func newKeychain(t *testing.T) (*macsec.System, *macsectest.Backend) {
	t.Helper()
	backend := macsectest.New()
	backend.AddForeign(foreignItem, []byte("synthetic-secret"))
	system := macsec.New(backend)
	if err := system.DisablePrompts(t.Context()); err != nil {
		t.Fatalf("DisablePrompts() error = %v", err)
	}
	return system, backend
}

func TestSystemRead(t *testing.T) {
	t.Parallel()

	t.Run("Should never open a prompt for a silent read", func(t *testing.T) {
		t.Parallel()
		system, backend := newKeychain(t)
		for _, test := range []struct {
			locked bool
			item   macsec.Item
			want   error
		}{
			{item: foreignItem, want: macsec.ErrInteractionRequired},
			{item: foreignItem, locked: true, want: macsec.ErrLocked},
			{item: macsec.Item{Service: "absent"}, want: macsec.ErrNotFound},
		} {
			backend.SetLocked(test.locked)
			if secret, err := system.ReadSilent(t.Context(), test.item); !errors.Is(err, test.want) || secret != nil {
				t.Errorf("ReadSilent(locked=%t) = %d bytes, %v, want %v", test.locked, len(secret), err, test.want)
			}
		}
		if got := backend.Prompts(); got != 0 {
			t.Fatalf("prompts = %d, want 0", got)
		}
	})

	t.Run("Should keep only the answer that the operator gave", func(t *testing.T) {
		t.Parallel()
		for _, test := range []struct {
			answer      macsectest.Answer
			interactive error
			silent      error
		}{
			{macsectest.Deny, macsec.ErrDenied, macsec.ErrInteractionRequired},
			{macsectest.Allow, nil, macsec.ErrInteractionRequired},
			{macsectest.AlwaysAllow, nil, nil},
		} {
			system, backend := newKeychain(t)
			backend.SetAnswer(func(macsec.Item) macsectest.Answer { return test.answer })
			secret, err := system.ReadInteractive(t.Context(), foreignItem)
			if !errors.Is(err, test.interactive) || (err == nil) != (string(secret) == "synthetic-secret") {
				t.Errorf("ReadInteractive(answer %d) = %d bytes, %v", test.answer, len(secret), err)
			}
			if _, err := system.ReadSilent(t.Context(), foreignItem); !errors.Is(err, test.silent) {
				t.Errorf("ReadSilent(after answer %d) error = %v, want %v", test.answer, err, test.silent)
			}
			if got := backend.Prompts(); got != 1 {
				t.Errorf("prompts after answer %d = %d, want 1", test.answer, got)
			}
		}
	})

	t.Run("Should not open a prompt for a locked keychain", func(t *testing.T) {
		t.Parallel()
		system, backend := newKeychain(t)
		backend.SetLocked(true)
		if _, err := system.ReadInteractive(t.Context(), foreignItem); !errors.Is(err, macsec.ErrLocked) {
			t.Fatalf("ReadInteractive() error = %v, want ErrLocked", err)
		}
		if got := backend.Prompts(); got != 0 {
			t.Fatalf("prompts = %d, want 0", got)
		}
	})
}

func TestSystemOpenPrompt(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse other calls while a prompt is open", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			system, backend := newKeychain(t)
			release := make(chan struct{})
			backend.SetAnswer(func(macsec.Item) macsectest.Answer {
				<-release
				return macsectest.AlwaysAllow
			})
			done := make(chan error, 1)
			go func() {
				_, err := system.ReadInteractive(t.Context(), foreignItem)
				done <- err
			}()
			synctest.Wait()

			calls := map[string]func() error{
				"silent read":      func() error { _, err := system.ReadSilent(t.Context(), foreignItem); return err },
				"interactive read": func() error { _, err := system.ReadInteractive(t.Context(), foreignItem); return err },
				"create":           func() error { return system.Create(t.Context(), macsec.Item{Service: "own"}, []byte("k")) },
			}
			for name, call := range calls {
				if err := call(); !errors.Is(err, macsec.ErrBusy) {
					t.Errorf("%s error = %v, want ErrBusy", name, err)
				}
			}
			close(release)
			if err := <-done; err != nil {
				t.Fatalf("ReadInteractive() error = %v", err)
			}
			if got := backend.Prompts(); got != 1 {
				t.Fatalf("prompts = %d, want 1", got)
			}
			if _, err := system.ReadSilent(t.Context(), foreignItem); err != nil {
				t.Fatalf("ReadSilent(after the prompt) error = %v", err)
			}
		})
	})

	t.Run("Should return at a cancel and keep the lock until the answer", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			system, backend := newKeychain(t)
			release := make(chan struct{})
			backend.SetAnswer(func(macsec.Item) macsectest.Answer {
				<-release
				return macsectest.Allow
			})
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() {
				_, err := system.ReadInteractive(ctx, foreignItem)
				done <- err
			}()
			synctest.Wait()
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("ReadInteractive() error = %v, want context.Canceled", err)
			}
			if _, err := system.ReadSilent(t.Context(), foreignItem); !errors.Is(err, macsec.ErrBusy) {
				t.Fatalf("ReadSilent(open prompt) error = %v, want ErrBusy", err)
			}
			close(release)
			synctest.Wait()
			// The interaction is off again, so this read needs a new action.
			_, err := system.ReadSilent(t.Context(), foreignItem)
			if !errors.Is(err, macsec.ErrInteractionRequired) {
				t.Fatalf("ReadSilent(after the prompt) error = %v, want ErrInteractionRequired", err)
			}
		})
	})
}

func TestSystemOwnItem(t *testing.T) {
	t.Parallel()

	t.Run("Should create, read and delete an own item with no prompt", func(t *testing.T) {
		t.Parallel()
		system, backend := newKeychain(t)
		item, secret := macsec.Item{Service: "own", Account: "home"}, []byte("synthetic-record-key")
		if err := system.Create(t.Context(), item, secret); err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := system.Create(t.Context(), item, secret); !errors.Is(err, macsec.ErrExists) {
			t.Fatalf("Create(again) error = %v, want ErrExists", err)
		}
		got, err := system.ReadSilent(t.Context(), item)
		if err != nil || !bytes.Equal(got, secret) {
			t.Fatalf("ReadSilent() = %d bytes, %v", len(got), err)
		}
		if err := system.Delete(t.Context(), item); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if _, err := system.ReadSilent(t.Context(), item); !errors.Is(err, macsec.ErrNotFound) {
			t.Fatalf("ReadSilent(deleted) error = %v, want ErrNotFound", err)
		}
		if got := backend.Prompts(); got != 0 {
			t.Fatalf("prompts = %d, want 0", got)
		}
	})
}

func TestSystemVerifySelf(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a definite answer and repeat a failed check", func(t *testing.T) {
		t.Parallel()
		system, backend := newKeychain(t)
		failure := errors.New("synthetic failure")
		backend.SetTrust(failure)
		if err := system.VerifySelf(t.Context()); !errors.Is(err, failure) {
			t.Fatalf("VerifySelf() error = %v, want the backend failure", err)
		}
		backend.SetTrust(macsec.ErrUntrusted)
		if err := system.VerifySelf(t.Context()); !errors.Is(err, macsec.ErrUntrusted) {
			t.Fatalf("VerifySelf() error = %v, want ErrUntrusted", err)
		}
		backend.SetTrust(nil)
		if err := system.VerifySelf(t.Context()); !errors.Is(err, macsec.ErrUntrusted) {
			t.Fatalf("VerifySelf(cached) error = %v, want ErrUntrusted", err)
		}
	})
}
