//go:build darwin

package macsec

import (
	"errors"
	"testing"
)

// These calls touch no keychain item.
func TestDarwinBackend(t *testing.T) {
	t.Parallel()

	t.Run("Should bind the Security framework and reject an unsigned process", func(t *testing.T) {
		t.Parallel()
		backend := newBackend()
		if err := backend.SetInteraction(false); err != nil {
			t.Fatalf("SetInteraction(false) error = %v", err)
		}
		if err := backend.VerifySelf(); !errors.Is(err, ErrUntrusted) {
			t.Fatalf("VerifySelf() error = %v, want ErrUntrusted", err)
		}
	})
}
