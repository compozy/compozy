package remotehost_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil"
)

// UT-138 covers the host boundary at which the durable move decision must precede key deletion.
func TestRemoteHostMoveKeyRetirement(t *testing.T) {
	retirementErr := errors.New("move abort could not be made durable")
	for _, tc := range []struct {
		name, unlinkMethod, unlinkPath string
		failure                        error
	}{
		{"Should retire the key after Cloud revalidation reports an unlink", http.MethodPost, "/v1/computers/cmp_fixture/revalidate", nil},
		{"Should retire the key when Cloud has already unlinked the computer", http.MethodDelete, "/v1/computers/cmp_fixture", nil},
		{"Should report failed retirement and preserve the linked signing key", http.MethodDelete, "/v1/computers/cmp_fixture", retirementErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// COMPOZY_CLOUD_URL is process-wide.
			cloudHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/v1/computers/link":
					w.Header().Set("Content-Type", "application/json")
					writeRenameJSON(t, w, map[string]string{"computer_id": "cmp_fixture", "account_id": "acc_fixture"})
				case r.Method == tc.unlinkMethod && r.URL.Path == tc.unlinkPath:
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusNotFound)
					writeRenameJSON(t, w, map[string]string{"code": "computer_unlinked"})
				case r.Method == http.MethodPatch && r.URL.Path == "/v1/computers/cmp_fixture":
					w.WriteHeader(http.StatusOK)
				default:
					w.WriteHeader(http.StatusServiceUnavailable)
				}
			}))
			t.Cleanup(cloudHTTP.Close)
			t.Setenv("COMPOZY_CLOUD_URL", cloudHTTP.URL)
			clock := clockwork.NewFakeClock()
			db, account, cloud := openRenameFixture(t, t.TempDir(), account.WithClock(clock))
			cfg := config.DefaultRemoteConfig()
			cfg.Listener = "127.0.0.1:0"
			var host *remotehost.Host
			type observation struct {
				computer remoteproto.ComputerID
				kid      string
				keyErr   error
			}
			observed := make(chan observation, 1)
			host, err := remotehost.NewHost(t.Context(), db, cloud, account, cfg, remotehost.HostOptions{
				Clock: clock, Now: clock.Now,
				MoveKeyRetirement: func(ctx context.Context, id remoteproto.ComputerID, retire func() error) error {
					kid, err := host.MoveSigningKeyID(ctx, string(id), "acc_fixture")
					select {
					case observed <- observation{computer: id, kid: kid, keyErr: err}:
					default:
						t.Error("duplicate retirement")
					}
					if err != nil || tc.failure != nil {
						return errors.Join(err, tc.failure)
					}
					return retire()
				},
			})
			remoteOK(t, err)
			t.Cleanup(host.Close)
			ctx := testutil.Context(t)
			linked, err := host.Link(ctx, "test-link-token")
			remoteOK(t, err)
			stored, err := db.RemoteIdentity(ctx)
			remoteOK(t, err)
			kid, err := host.MoveSigningKeyID(ctx, string(linked.ComputerID), stored.AccountID)
			remoteOK(t, err)
			if kid == "" {
				t.Fatal("linked computer has no signing key ID")
			}
			if tc.unlinkMethod == http.MethodPost {
				remoteOK(t, clock.BlockUntilContext(ctx, 1))
				clock.Advance(24 * time.Hour)
			} else if err := host.Unlink(ctx); !errors.Is(err, tc.failure) {
				t.Fatalf("Unlink() = %v, want %v", err, tc.failure)
			}
			retirement := testutil.Receive(t, "move key retirement", 5*time.Second, observed)
			remoteOK(t, retirement.keyErr)
			remoteEqual(t, linked.ComputerID, retirement.computer)
			remoteEqual(t, kid, retirement.kid)
			// Status acquires the lock held by the revalidation worker through key deletion.
			current := host.Status().ComputerID
			_, keyPresent, err := account.GetHostSecret(stored.ComputerKeyRef)
			remoteOK(t, err)
			retained, err := db.RemoteIdentity(ctx)
			if tc.failure == nil {
				remoteEqual(t, remoteproto.ComputerID(""), current)
				remoteEqual(t, false, keyPresent)
				remoteErrorIs(t, err, remotehost.ErrMissing)
				return
			}
			remoteOK(t, err)
			remoteEqual(t, stored.ComputerID, retained.ComputerID)
			remoteEqual(t, stored.ComputerKeyRef, retained.ComputerKeyRef)
			remoteEqual(t, linked.ComputerID, current)
			if !keyPresent {
				t.Fatalf("signing key for %s was deleted despite retirement failure", linked.ComputerID)
			}
		})
	}
}
