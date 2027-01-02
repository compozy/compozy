// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/remoteproto"
)

type agentMoveLab struct {
	hostedCloudTest
	device  cloudclient.Credentials
	a, b, c hostedComputer
}

func newAgentMoveLab(t *testing.T) agentMoveLab {
	t.Helper()
	h := newHostedCloudTest(t)
	return agentMoveLab{
		hostedCloudTest: h,
		device:          cloudclient.Credentials{Key: h.owner.key, AccessToken: h.owner.access},
		a:               h.computer(t, 1),
		b:               h.computer(t, 2),
		c:               h.computer(t, 3),
	}
}

func (h *agentMoveLab) request(name string, owner int64, target hostedComputer) remoteproto.AgentMoveRequest {
	return remoteproto.AgentMoveRequest{
		AgentMoveRef: remoteproto.AgentMoveRef{
			AccountID: h.owner.account, OriginID: "origin", MoveID: name, Token: rand.Text(),
		},
		OwnerGeneration:  owner,
		TargetComputerID: target.id,
	}
}

func moveProof(t *testing.T, source hostedComputer, input remoteproto.AgentMoveRequest, generation int64,
	phase string) string {
	t.Helper()
	proof, err := remoteproto.SignAgentMoveProof(source.key, remoteproto.AgentMoveProof{
		Protocol:         remoteproto.AgentInstanceMoveProtocol,
		Phase:            phase,
		AccountID:        input.AccountID,
		OriginID:         input.OriginID,
		MoveID:           input.MoveID,
		SourceComputerID: source.id,
		TargetComputerID: input.TargetComputerID,
		Generation:       generation,
		TokenDigest:      remoteproto.AgentMoveDigest(input.Token),
		PayloadDigest:    "payload-hash",
	})
	if err != nil {
		t.Fatal(err)
	}
	return proof
}

func (h *agentMoveLab) reserve(t *testing.T, source hostedComputer, input remoteproto.AgentMoveRequest, want int64) {
	t.Helper()
	got, err := h.client.ReserveAgentMove(t.Context(), source.id, source.key, input)
	if err != nil || got.State != remoteproto.AgentMoveReserved || got.Generation != want ||
		got.OwnerGeneration != input.OwnerGeneration {
		t.Fatalf("reserve = %+v, %v", got, err)
	}
}

func (h *agentMoveLab) confirm(t *testing.T, source hostedComputer, input remoteproto.AgentMoveRequest, want int64) {
	t.Helper()
	proof := moveProof(t, source, input, want, remoteproto.AgentMoveConfirm)
	for range 2 {
		got, err := h.client.ConfirmAgentMove(t.Context(), source.id, source.key, input.AgentMoveRef, proof)
		if err != nil || got.State != remoteproto.AgentMoveConfirmed || got.OwnerGeneration != want ||
			got.ConfirmationDigest != remoteproto.AgentMoveDigest(proof) {
			t.Fatalf("confirm = %+v, %v", got, err)
		}
	}
}

func (h *agentMoveLab) unlink(t *testing.T, computer hostedComputer) {
	t.Helper()
	if err := h.client.UnlinkComputer(t.Context(), computer.id, h.device); err != nil {
		t.Fatal(err)
	}
}

func (h *agentMoveLab) linkInstallation(t *testing.T, installation string) hostedComputer {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwk, err := remoteproto.NewPublicJWK(public)
	if err != nil {
		t.Fatal(err)
	}
	link, err := h.client.LinkComputer(t.Context(), cloudclient.ComputerLinkRequest{
		Name: "Source", InstallationID: installation, Platform: "linux_x86_64", Version: "1",
		ComputerJWK: jwk, TLSRootSHA256: strings.Repeat("a", 64),
	}, h.device, key)
	if err != nil || link.ComputerID == "" || link.AccountID != h.owner.account {
		t.Fatal("could not link the source", err)
	}
	return hostedComputer{id: link.ComputerID, key: key}
}

func (h *agentMoveLab) relinkSource(t *testing.T) error {
	t.Helper()
	// Model a relink under the same account lock as an ordinary computer link.
	_, err := h.f.conn.Exec(t.Context(), `WITH locked AS (SELECT id FROM accounts WHERE id=$1 FOR UPDATE)
            UPDATE computers SET unlinked_at=NULL FROM locked WHERE computers.id=$2 AND account_id=locked.id`,
		h.owner.account, string(h.a.id))
	return err
}

func (h *agentMoveLab) restore(t *testing.T, computer hostedComputer, input remoteproto.AgentMoveRequest, want int64) {
	t.Helper()
	for range 2 {
		got, err := h.client.RestoreAgentMove(t.Context(), computer.id, computer.key, h.device, input)
		if err != nil || got.State != remoteproto.AgentMoveActive || got.Generation != want ||
			got.OwnerGeneration != want {
			t.Fatalf("restore = %+v, %v", got, err)
		}
	}
}

func (h *agentMoveLab) read(t *testing.T, ref remoteproto.AgentMoveRef, state string, owner int64) {
	t.Helper()
	got, err := h.client.ReadAgentMove(t.Context(), ref)
	if err != nil || got.State != state || got.OwnerGeneration != owner {
		t.Fatalf("read = %+v, %v", got, err)
	}
}

// IT-017 covers Cloud decisions, including the interval between confirmation and activation.
func TestAgentMoveOwnership(t *testing.T) {
	t.Parallel()
	t.Run("Should authorize only the two roles and keep each decision in one account", func(t *testing.T) {
		t.Parallel()
		h := newAgentMoveLab(t)
		ctx := t.Context()
		m := h.request("ab", 1, h.b)
		h.reserve(t, h.a, m, 2)
		h.reserve(t, h.a, m, 2)
		proof := moveProof(t, h.a, m, 2, remoteproto.AgentMoveConfirm)
		_, err := h.client.ConfirmAgentMove(ctx, h.b.id, h.b.key, m.AgentMoveRef, proof)
		expectHostedRefusal(t, err, http.StatusUnauthorized, "unauthorized")
		_, err = h.client.ReleaseAgentMove(ctx, h.c.id, h.c.key, m)
		expectHostedRefusal(t, err, http.StatusUnauthorized, "unauthorized")
		_, err = h.client.ConfirmAgentMove(ctx, h.a.id, h.a.key, m.AgentMoveRef, proof+"x")
		expectHostedRefusal(t, err, http.StatusUnauthorized, "computer_proof_invalid")
		wrong := m.AgentMoveRef
		wrong.Token = rand.Text()
		_, err = h.client.ReadAgentMove(ctx, wrong)
		expectHostedRefusal(t, err, http.StatusUnauthorized, "unauthorized")
		wrong = m.AgentMoveRef
		wrong.AccountID = "acc_foreign"
		_, err = h.client.ReadAgentMove(ctx, wrong)
		expectHostedRefusal(t, err, http.StatusUnauthorized, "unauthorized")
		h.f.db.SeedAccount(t, wrong.AccountID)
		foreign := h.f.db.SeedControlComputer(t, wrong.AccountID, "cmp_other", h.f.clock.Now())
		_, err = h.client.ReserveAgentMove(ctx, "cmp_other", foreign, m)
		expectHostedRefusal(t, err, http.StatusUnauthorized, "unauthorized")
		h.confirm(t, h.a, m, 2)
		_, err = h.client.ActivateAgentMove(ctx, h.c.id, h.c.key, m.AgentMoveRef)
		expectHostedRefusal(t, err, http.StatusUnauthorized, "unauthorized")
		_, err = h.client.ReleaseAgentMove(ctx, h.a.id, h.a.key, m)
		expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
		h.unlink(t, h.a)
		for range 2 {
			got, err := h.client.ActivateAgentMove(ctx, h.b.id, h.b.key, m.AgentMoveRef)
			if err != nil || got.State != remoteproto.AgentMoveActive || got.OwnerGeneration != 2 {
				t.Fatalf("activate = %+v, %v", got, err)
			}
		}
		h.read(t, m.AgentMoveRef, remoteproto.AgentMoveActive, 2)
	})
	t.Run("Should keep the newest confirmed owner across moves and a canceled third move", func(t *testing.T) {
		t.Parallel()
		h := newAgentMoveLab(t)
		ctx := t.Context()
		ab := h.request("ab", 1, h.b)
		h.reserve(t, h.a, ab, 2)
		h.confirm(t, h.a, ab, 2)
		if _, err := h.client.ActivateAgentMove(ctx, h.b.id, h.b.key, ab.AgentMoveRef); err != nil {
			t.Fatal(err)
		}
		bc := h.request("bc", 2, h.c)
		h.reserve(t, h.b, bc, 3)
		h.confirm(t, h.b, bc, 3)
		for range 2 {
			_, err := h.client.RestoreAgentMove(ctx, h.a.id, h.a.key, h.device, ab)
			expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
			failure, ok := errors.AsType[*cloudclient.Failure](err)
			if !ok || failure.OwnerComputerID != h.c.id || failure.OwnerComputerName != string(h.c.id) {
				t.Fatal("restore did not identify the current owner")
			}
		}
		if _, err := h.client.ActivateAgentMove(ctx, h.c.id, h.c.key, bc.AgentMoveRef); err != nil {
			t.Fatal(err)
		}
		ca := h.request("ca", 3, h.a)
		h.reserve(t, h.c, ca, 4)
		for range 2 {
			refOnly := remoteproto.AgentMoveRequest{AgentMoveRef: ca.AgentMoveRef}
			got, err := h.client.ReleaseAgentMove(ctx, h.c.id, h.c.key, refOnly)
			if err != nil || got.State != remoteproto.AgentMoveReleased || got.OwnerGeneration != 3 {
				t.Fatalf("release = %+v, %v", got, err)
			}
		}
		h.read(t, ab.AgentMoveRef, remoteproto.AgentMoveActive, 3)
		_, err := h.client.RestoreAgentMove(ctx, h.a.id, h.a.key, h.device, ab)
		expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
		h.reserve(t, h.c, h.request("ca2", 3, h.a), 5)
	})

	t.Run(
		"Should recover on the archived source after unlink without Pro and fence late activation",
		func(t *testing.T) {
			t.Parallel()
			h := newAgentMoveLab(t)
			ctx := t.Context()
			m := h.request("ab", 1, h.b)
			h.reserve(t, h.a, m, 2)
			h.confirm(t, h.a, m, 2)
			_, err := h.client.RestoreAgentMove(ctx, h.a.id, h.a.key, h.device, m)
			expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
			h.unlink(t, h.b)
			h.f.db.Exec(t, "DELETE FROM %s.subscriptions")
			if _, err := h.client.RestoreAgentMove(ctx, h.a.id, h.a.key, cloudclient.Credentials{}, m); err == nil {
				t.Fatal("computer proof alone restored an agent")
			}
			h.restore(t, h.a, m, 3)
			h.read(t, m.AgentMoveRef, remoteproto.AgentMoveConfirmed, 3)
			h.f.db.Exec(t, "UPDATE %s.computers SET unlinked_at=NULL WHERE id=$1", string(h.b.id))
			_, err = h.client.ActivateAgentMove(ctx, h.b.id, h.b.key, m.AgentMoveRef)
			expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
			_, err = h.client.ReserveAgentMove(ctx, h.a.id, h.a.key, h.request("ac", 3, h.c))
			expectHostedRefusal(t, err, http.StatusPaymentRequired, "plan_required")
		},
	)
}

// IT-017. Both requests use real computer proofs and independent Postgres transactions.
func TestAgentMoveRaces(t *testing.T) {
	t.Parallel()
	t.Run("Should bind the first generation to one source and decide only once", func(t *testing.T) {
		t.Parallel()
		h := newAgentMoveLab(t)
		ctx := t.Context()
		sources := []hostedComputer{h.a, h.c}
		requests := []remoteproto.AgentMoveRequest{h.request("ab", 1, h.b), h.request("cb", 1, h.b)}
		var group sync.WaitGroup
		var failures [2]error
		for i, source := range sources {
			group.Go(func() { _, failures[i] = h.client.ReserveAgentMove(ctx, source.id, source.key, requests[i]) })
		}
		group.Wait()
		winner := 0
		if failures[0] != nil {
			winner = 1
		}
		if failures[winner] != nil {
			t.Fatalf("no reservation won: %v", failures)
		}
		expectHostedRefusal(t, failures[1-winner], http.StatusConflict, remoteproto.AgentMoveInProgress)
		m, source := requests[winner], sources[winner]
		proof := moveProof(t, source, m, 2, remoteproto.AgentMoveConfirm)
		group.Go(
			func() { _, failures[0] = h.client.ConfirmAgentMove(ctx, source.id, source.key, m.AgentMoveRef, proof) },
		)
		group.Go(func() { _, failures[1] = h.client.ReleaseAgentMove(ctx, source.id, source.key, m) })
		group.Wait()
		if failures[0] == nil {
			expectHostedRefusal(t, failures[1], http.StatusConflict, remoteproto.AgentMoveSuperseded)
			h.read(t, m.AgentMoveRef, remoteproto.AgentMoveConfirmed, 2)
		} else {
			expectHostedRefusal(t, failures[0], http.StatusConflict, remoteproto.AgentMoveSuperseded)
			if failures[1] != nil {
				t.Fatal(failures[1])
			}
			h.read(t, m.AgentMoveRef, remoteproto.AgentMoveReleased, 1)
		}
	})

	t.Run("Should serialize a restore with the return of the source", func(t *testing.T) {
		t.Parallel()
		h := newAgentMoveLab(t)
		ctx := t.Context()
		m := h.request("ab", 1, h.b)
		h.reserve(t, h.a, m, 2)
		h.unlink(t, h.a)
		proof := moveProof(t, h.a, m, 2, remoteproto.AgentMoveConfirm)
		var group sync.WaitGroup
		var restored, confirmed error
		group.Go(func() { _, restored = h.client.RestoreAgentMove(ctx, h.b.id, h.b.key, h.device, m) })
		err := h.relinkSource(t)
		if err == nil {
			_, confirmed = h.client.ConfirmAgentMove(ctx, h.a.id, h.a.key, m.AgentMoveRef, proof)
		}
		group.Wait()
		if err != nil {
			t.Fatal(err)
		}
		if restored == nil {
			expectHostedRefusal(t, confirmed, http.StatusConflict, remoteproto.AgentMoveSuperseded)
			h.read(t, m.AgentMoveRef, remoteproto.AgentMoveReleased, 3)
		} else {
			if confirmed != nil {
				t.Fatalf("both decisions failed: %v, %v", restored, confirmed)
			}
			code := cloudclient.FailureCode(restored)
			if code != remoteproto.AgentMoveInProgress && code != remoteproto.AgentMoveSuperseded {
				t.Fatal(restored)
			}
			h.read(t, m.AgentMoveRef, remoteproto.AgentMoveConfirmed, 2)
		}
	})
	t.Run("Should serialize a release before reservation with a restore on the target", func(t *testing.T) {
		t.Parallel()
		h := newAgentMoveLab(t)
		ctx := t.Context()
		m := h.request("prepare", 1, h.b)
		prepared := m
		prepared.SourceComputerID = h.a.id
		prepared.Proof = moveProof(t, h.a, m, 2, remoteproto.AgentMovePrepare)
		h.unlink(t, h.a)
		var group sync.WaitGroup
		var restored, released error
		group.Go(func() { _, restored = h.client.RestoreAgentMove(ctx, h.b.id, h.b.key, h.device, prepared) })
		err := h.relinkSource(t)
		if err == nil {
			_, released = h.client.ReleaseAgentMove(ctx, h.a.id, h.a.key, m)
		}
		group.Wait()
		if err != nil {
			t.Fatal(err)
		}
		if restored == nil {
			expectHostedRefusal(t, released, http.StatusConflict, remoteproto.AgentMoveSuperseded)
			h.read(t, m.AgentMoveRef, remoteproto.AgentMoveActive, 2)
			return
		}
		if released != nil {
			t.Fatalf("both decisions failed: %v, %v", restored, released)
		}
		code := cloudclient.FailureCode(restored)
		if code != remoteproto.AgentMoveInProgress && code != remoteproto.AgentMoveSuperseded {
			t.Fatal(restored)
		}
		h.read(t, m.AgentMoveRef, remoteproto.AgentMoveReleased, 1)
	})
}

// IT-017. Only released generations permit a new source after unlink.
func TestAgentMoveAfterNewLink(t *testing.T) {
	t.Parallel()
	h := newAgentMoveLab(t)
	ctx := t.Context()
	old := h.linkInstallation(t, "ins_source")
	first := h.request("first", 1, h.b)
	first.SourceComputerID = old.id
	first.Proof = moveProof(t, old, first, 2, remoteproto.AgentMovePrepare)
	if _, err := h.client.ReleaseAgentMove(ctx, old.id, old.key, first); err != nil {
		t.Fatal(err)
	}
	_, err := h.client.ReserveAgentMove(ctx, old.id, old.key, first)
	expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
	refuseSource := func(source hostedComputer, request remoteproto.AgentMoveRequest) {
		t.Helper()
		_, err := h.client.PreflightAgentMove(ctx, source.id, source.key, request)
		expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
		_, err = h.client.ReserveAgentMove(ctx, source.id, source.key, request)
		expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
		_, err = h.client.ReleaseAgentMove(ctx, source.id, source.key, request)
		expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
	}
	next := h.request("next", 1, h.b)
	refuseSource(h.c, next)
	h.unlink(t, old)
	refuseSource(h.b, h.request("from-target", 1, h.c))
	current := h.linkInstallation(t, "ins_source")
	if current.id == old.id {
		t.Fatal("link reused the retired computer ID")
	}
	next.SourceComputerID = current.id
	got, err := h.client.PreflightAgentMove(ctx, current.id, current.key, next)
	if err != nil || got.State != remoteproto.AgentMoveEligible || got.OwnerGeneration != 1 {
		t.Fatalf("preflight = %+v, %v", got, err)
	}
	_, err = h.client.ReadAgentMove(ctx, next.AgentMoveRef)
	expectHostedRefusal(t, err, http.StatusUnauthorized, "unauthorized")
	_, err = h.client.RestoreAgentMove(ctx, h.b.id, h.b.key, h.device, first)
	expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
	h.reserve(t, current, next, 3)
	h.confirm(t, current, next, 3)
	h.read(t, first.AgentMoveRef, remoteproto.AgentMoveReleased, 3)
	if _, err := h.client.ActivateAgentMove(ctx, h.b.id, h.b.key, next.AgentMoveRef); err != nil {
		t.Fatal(err)
	}
	h.unlink(t, h.b)
	replacement := h.linkInstallation(t, "ins_target")
	refuseSource(replacement, h.request("after-confirm", 3, h.c))
	h.read(t, next.AgentMoveRef, remoteproto.AgentMoveActive, 3)
}

func TestAgentMoveReleaseAfterNewLink(t *testing.T) {
	t.Parallel()
	h := newAgentMoveLab(t)
	ctx := t.Context()
	old := h.linkInstallation(t, "ins_source")
	first := h.request("first", 1, h.b)
	if _, err := h.client.ReleaseAgentMove(ctx, old.id, old.key, first); err != nil {
		t.Fatal(err)
	}
	prepared := h.request("interrupted", 1, h.b)
	prepared.SourceComputerID = old.id
	proof := moveProof(t, old, prepared, 2, remoteproto.AgentMovePrepare)
	h.unlink(t, old)
	current := h.linkInstallation(t, "ins_source")
	for range 2 {
		got, err := h.client.ReleaseAgentMove(ctx, current.id, current.key, prepared)
		if err != nil || got.State != remoteproto.AgentMoveReleased || got.Generation != 3 || got.OwnerGeneration != 1 {
			t.Fatalf("release = %+v, %v", got, err)
		}
	}
	prepared.Proof = proof
	_, err := h.client.RestoreAgentMove(ctx, h.b.id, h.b.key, h.device, prepared)
	expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
	h.read(t, first.AgentMoveRef, remoteproto.AgentMoveReleased, 1)
	h.read(t, prepared.AgentMoveRef, remoteproto.AgentMoveReleased, 1)
	h.reserve(t, current, h.request("retry", 1, h.b), 4)
}

func TestAgentMoveRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a late reserve and restore after release before reservation", func(t *testing.T) {
		t.Parallel()
		h := newAgentMoveLab(t)
		ctx := t.Context()
		m := h.request("prepare", 1, h.b)
		for range 2 {
			got, err := h.client.ReleaseAgentMove(ctx, h.a.id, h.a.key, m)
			if err != nil || got.State != remoteproto.AgentMoveReleased || got.Generation != 2 ||
				got.OwnerGeneration != 1 {
				t.Fatalf("release = %+v, %v", got, err)
			}
		}
		_, err := h.client.ReserveAgentMove(ctx, h.a.id, h.a.key, m)
		expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
		other := h.request("other", 1, h.b)
		_, err = h.client.ReleaseAgentMove(ctx, h.c.id, h.c.key, other)
		expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
		m.SourceComputerID = h.a.id
		m.Proof = moveProof(t, h.a, m, 2, remoteproto.AgentMovePrepare)
		h.unlink(t, h.a)
		_, err = h.client.RestoreAgentMove(ctx, h.b.id, h.b.key, h.device, m)
		expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
		h.read(t, m.AgentMoveRef, remoteproto.AgentMoveReleased, 1)
	})
	t.Run("Should release an unlinked target without a reservation", func(t *testing.T) {
		t.Parallel()
		h := newAgentMoveLab(t)
		ctx := t.Context()
		m := h.request("removed", 1, h.b)
		h.unlink(t, h.b)
		_, err := h.client.ReserveAgentMove(ctx, h.a.id, h.a.key, m)
		expectHostedRefusal(t, err, http.StatusForbidden, "computer_not_owned")
		if _, err := h.client.ReleaseAgentMove(ctx, h.a.id, h.a.key, m); err != nil {
			t.Fatal(err)
		}
		h.read(t, m.AgentMoveRef, remoteproto.AgentMoveReleased, 1)
		h.reserve(t, h.a, h.request("ac", 1, h.c), 3)
	})
	t.Run("Should release a lost source reservation and restore its target on the first move", func(t *testing.T) {
		t.Parallel()
		h := newAgentMoveLab(t)
		m := h.request("ab", 1, h.b)
		h.reserve(t, h.a, m, 2)
		_, err := h.client.RestoreAgentMove(t.Context(), h.b.id, h.b.key, h.device, m)
		expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveInProgress)
		h.unlink(t, h.a)
		h.restore(t, h.b, m, 3)
		h.read(t, m.AgentMoveRef, remoteproto.AgentMoveReleased, 3)
	})
	t.Run(
		"Should let an archived source recover when the second source disappears before confirmation",
		func(t *testing.T) {
			t.Parallel()
			h := newAgentMoveLab(t)
			ab := h.request("ab", 1, h.b)
			h.reserve(t, h.a, ab, 2)
			h.confirm(t, h.a, ab, 2)
			if _, err := h.client.ActivateAgentMove(t.Context(), h.b.id, h.b.key, ab.AgentMoveRef); err != nil {
				t.Fatal(err)
			}
			bc := h.request("bc", 2, h.c)
			h.reserve(t, h.b, bc, 3)
			h.unlink(t, h.b)
			h.restore(t, h.a, ab, 4)
			h.read(t, bc.AgentMoveRef, remoteproto.AgentMoveReleased, 4)
			_, err := h.client.RestoreAgentMove(t.Context(), h.c.id, h.c.key, h.device, bc)
			expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
		},
	)
	for _, canceled := range []bool{false, true} {
		name := "Should verify the signed preparation before the first reservation"
		if canceled {
			name = "Should skip a released number without accepting a stale owner"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newAgentMoveLab(t)
			ctx := t.Context()
			m := h.request("prepare", 1, h.b)
			m.SourceComputerID = h.a.id
			m.Proof = moveProof(t, h.a, m, 2, remoteproto.AgentMovePrepare)
			_, err := h.client.RestoreAgentMove(ctx, h.b.id, h.b.key, h.device, m)
			expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveInProgress)
			want := int64(2)
			if canceled {
				other := h.request("other", 1, h.c)
				h.reserve(t, h.a, other, 2)
				if _, err := h.client.ReleaseAgentMove(ctx, h.a.id, h.a.key, other); err != nil {
					t.Fatal(err)
				}
				want++
			}
			h.unlink(t, h.a)
			wrong := m
			wrong.Token = rand.Text()
			_, err = h.client.RestoreAgentMove(ctx, h.b.id, h.b.key, h.device, wrong)
			expectHostedRefusal(t, err, http.StatusUnauthorized, "computer_proof_invalid")
			h.restore(t, h.b, m, want)
			h.read(t, m.AgentMoveRef, remoteproto.AgentMoveActive, want)
			_, err = h.client.RestoreAgentMove(ctx, h.b.id, h.b.key, h.device, wrong)
			expectHostedRefusal(t, err, http.StatusUnauthorized, "unauthorized")
			stale := h.request("older", 1, h.c)
			stale.SourceComputerID = h.a.id
			stale.Proof = moveProof(t, h.a, stale, want+1, remoteproto.AgentMovePrepare)
			_, err = h.client.RestoreAgentMove(ctx, h.c.id, h.c.key, h.device, stale)
			expectHostedRefusal(t, err, http.StatusConflict, remoteproto.AgentMoveSuperseded)
		})
	}
}
