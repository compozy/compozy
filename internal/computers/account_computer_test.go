package computers

import (
	"context"
	"encoding/json/v2"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

func TestAccountComputerDirectory(t *testing.T) {
	t.Parallel()
	t.Run("Should decode an optional key, refresh registered entries, and reject foreign accounts", func(t *testing.T) {
		t.Parallel()
		directory := &testAccountComputerDirectory{}
		storage := &routingStore{computers: []store.Computer{{ID: probeComputer, AccountID: probeAccount}}}
		registry := New(t.Context(), storage, newRoutingAccount(t), directory)
		t.Cleanup(registry.Close)
		ctx := t.Context()
		first, err := registry.AccountComputer(ctx, probeComputer)
		if err != nil || first.SigningJWK == nil || first.SigningJWK.Crv != "Ed25519" ||
			first.SigningKID != "thumbprint" {
			t.Fatalf("account computer = %#v, %v", first, err)
		}
		next, err := registry.AccountComputer(ctx, probeComputer)
		if err != nil || next.SigningJWK != nil || next.SigningKID != "" || directory.calls.Load() != 2 {
			t.Fatalf("older directory response = %#v after %d calls, %v", next, directory.calls.Load(), err)
		}
		if _, err := registry.AccountComputer(ctx, "cmp_foreign"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("foreign computer lookup error = %v", err)
		}
		available, err := registry.Available(ctx)
		if err != nil || len(available) != 1 || available[0].ID != "cmp_new" {
			t.Fatalf("Available = %#v, %v", available, err)
		}
	})
	t.Run("Should require sign-in before fetching an account computer", func(t *testing.T) {
		t.Parallel()
		directory := &testAccountComputerDirectory{}
		registry := New(t.Context(), &routingStore{}, signedOutComputerAccount{newRoutingAccount(t)}, directory)
		t.Cleanup(registry.Close)
		if _, err := registry.AccountComputer(t.Context(), probeComputer); !errors.Is(err, account.ErrSignInRequired) ||
			directory.calls.Load() != 0 {
			t.Fatalf("signed-out lookup error = %v, directory calls = %d", err, directory.calls.Load())
		}
	})
}

type testAccountComputerDirectory struct {
	Cloud
	calls atomic.Int32
}

func (c *testAccountComputerDirectory) Computers(
	context.Context,
	cloudclient.Credentials,
) ([]remoteproto.AccountComputer, error) {
	payload := `[{"id":"cmp_routetest","account_id":"acc_routetest"},
		{"id":"cmp_new","account_id":"acc_routetest"},{"id":"cmp_foreign","account_id":"acc_other"}]`
	if c.calls.Add(1) == 1 {
		payload = `[{"id":"cmp_routetest","account_id":"acc_routetest",
		"signing_jwk":{"kty":"OKP","crv":"Ed25519","x":"public"},"signing_kid":"thumbprint"}]`
	}
	var rows []remoteproto.AccountComputer
	err := json.Unmarshal([]byte(payload), &rows)
	return rows, err
}

type signedOutComputerAccount struct{ routingAccount }

func (a signedOutComputerAccount) IdentityLifetime() (context.Context, account.Installation) {
	return a.lifetime, account.Installation{}
}
