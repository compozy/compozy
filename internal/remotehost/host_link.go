package remotehost

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/remoteproto"
)

const linkDigestRef = "link-token-digest"

type LinkResult struct {
	ComputerID remoteproto.ComputerID
	Name       string
	Enabled    bool
	Login      *account.Login
}

func (h *Host) Link(ctx context.Context, token string) (LinkResult, error) {
	current := h.account.Status()
	if current.Source == "token" {
		return LinkResult{}, account.ErrTokenLocalOnly
	}
	// A sign-in that came from a link has no credential of its own, so it cannot create the next link.
	signedIn := current.State == account.SignedIn && current.Source != account.SourceLink
	if token == "" && !signedIn && !h.hasUsableLink() {
		return h.beginLinkLogin(ctx)
	}
	return h.link(ctx, token)
}

// hasUsableLink reports whether this computer is linked and still has the keys of its link.
func (h *Host) hasUsableLink() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.identity.ComputerID != "" && (h.run == nil || !h.run.unlinked.Load()) && !h.lostKeysLocked()
}

// lostKeysLocked reports a link whose keys are not on this computer, for example after a copy of the home folder.
// Such a link cannot work here, and the computer that has the keys can still use it.
func (h *Host) lostKeysLocked() bool {
	if h.run != nil || h.identity.ComputerID == "" {
		return false
	}
	_, err := loadHostKeys(h.account, h.identity, h.opts.Now())
	return errors.Is(err, errHostKeysMissing)
}

func (h *Host) beginLinkLogin(ctx context.Context) (LinkResult, error) {
	events, release := h.account.SubscribeSignIn()
	login, err := h.account.StartLogin(ctx, "")
	if err != nil {
		release()
		return LinkResult{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		release()
		return LinkResult{}, context.Canceled
	}
	h.workers.Go(func() {
		defer release()
		h.finishLinkLogin(events, login)
	})
	return LinkResult{Login: &login}, nil
}

func (h *Host) finishLinkLogin(events <-chan account.SignInEvent, login account.Login) {
	for {
		select {
		case <-h.ctx.Done():
			return
		case event, ok := <-events:
			if !ok {
				return
			}
			if event.AttemptID != login.AttemptID {
				continue
			}
			switch event.State {
			case "signed_in":
				if _, err := h.link(h.ctx, ""); err != nil {
					h.opts.Logger.WarnContext(h.ctx, "Could not link this computer", "code", hostFailureCode(err))
				}
				return
			case "failed", "cancelled", "expired": //nolint:misspell // Public protocol state.
				return
			}
		}
	}
}

func (h *Host) link(ctx context.Context, token string) (LinkResult, error) {
	h.linkMu.Lock()
	defer h.linkMu.Unlock()
	identity, err := h.registerComputer(ctx, token)
	if err != nil {
		return LinkResult{}, err
	}
	status := h.Status()
	if !status.Enabled || status.Diagnosis != nil {
		if status, err = h.Patch(ctx, Patch{Enabled: new(true)}); err != nil {
			return LinkResult{}, err
		}
	}
	return LinkResult{ComputerID: identity.ComputerID, Name: h.Name(), Enabled: status.Enabled}, nil
}

func (h *Host) registerComputer(ctx context.Context, token string) (Identity, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return Identity{}, context.Canceled
	}
	h.forgetUnlinkedLocked()
	lost, name := h.lostKeysLocked(), h.Name()
	if lost {
		// The remaining keys cannot open the stored link. The link stays until the cloud accepts a new one, so a
		// refused link does not hide the reason.
		if err := h.retireMoveKey(ctx, h.identity, func() error {
			h.deleteKeys(ctx, h.identity)
			return nil
		}); err != nil {
			return Identity{}, err
		}
		name = h.hostname
	} else if h.identity.ComputerID != "" {
		identity, err := h.existingLink(token)
		if err == nil {
			err = h.account.CommitHostLink(ctx, identity.AccountID, "", nil)
		}
		return identity, err
	}
	keys, err := loadHostKeys(h.account, Identity{}, h.opts.Now())
	if err != nil {
		return Identity{}, err
	}
	certificate, err := keys.ca.certificate(h.opts.Now())
	if err != nil {
		return Identity{}, err
	}
	jwk, err := remoteproto.NewPublicJWK(keys.signing.Public())
	if err != nil {
		return Identity{}, err
	}
	request := cloudclient.ComputerLinkRequest{
		Name: name, Platform: h.platform, Version: h.version, ComputerJWK: jwk,
		TLSRootSHA256: keys.ca.fingerprint(), LinkToken: token, InstallationID: h.account.Status().InstallationID,
	}
	reply, err := h.submitLink(ctx, request, keys)
	if err != nil {
		return Identity{}, err
	}
	if reply.AccountID == "" || reply.ComputerID == "" {
		return Identity{}, errors.New("cloud returned an incomplete computer identity")
	}
	if lost {
		if err := h.forgetLink(ctx, h.identity, reasonComputerUnlinked, func(context.Context) {}); err != nil {
			return Identity{}, err
		}
	}
	identity := Identity{ComputerID: reply.ComputerID, AccountID: reply.AccountID,
		ComputerKeyRef: computerKeyRef, TLSRootRef: tlsRootRef, TLSRootSHA256: request.TLSRootSHA256,
		TLSLeafNotAfter: certificate.Leaf.NotAfter, LinkedAt: h.opts.Now().UTC()}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := h.account.CommitHostLink(save, identity.AccountID, reply.Email, func() error {
		if err := h.store.SaveRemoteIdentity(save, identity); err != nil {
			return err
		}
		h.identity = identity
		return nil
	}); err != nil {
		return Identity{}, err
	}
	h.wakeRevalidation()
	return identity, nil
}

func (h *Host) existingLink(token string) (Identity, error) {
	if token != "" {
		digest, present, err := h.account.GetHostSecret(linkDigestRef)
		if err != nil {
			return Identity{}, err
		}
		if !present || !ConstantTimeCredentialMatch(token, digest) {
			return Identity{}, conflict("computer_already_linked", "This computer is already linked to an account.")
		}
	} else if current := h.account.Status().AccountID; current != "" && current != h.identity.AccountID {
		return Identity{}, conflict(
			"installation_linked_to_other_account",
			"Unlink this computer before linking another account.",
		)
	}
	return h.identity, nil
}

func (h *Host) submitLink(
	ctx context.Context,
	request cloudclient.ComputerLinkRequest,
	keys hostKeys,
) (cloudclient.ComputerLink, error) {
	if request.LinkToken != "" {
		current := h.account.Status()
		if current.State == account.SignedIn {
			request.ExpectedAccountID = current.AccountID
		}
		if err := h.account.PutHostSecret(linkDigestRef, HashCredential(request.LinkToken)); err != nil {
			return cloudclient.ComputerLink{}, err
		}
		return h.cloud.LinkComputer(ctx, request, cloudclient.Credentials{}, keys.signing)
	}
	if err := h.account.DeleteHostSecret(linkDigestRef); err != nil {
		return cloudclient.ComputerLink{}, err
	}
	var reply cloudclient.ComputerLink
	err := h.account.UseDevice(ctx, func(ctx context.Context, creds cloudclient.Credentials) error {
		var err error
		reply, err = h.cloud.LinkComputer(ctx, request, creds, keys.signing)
		return err
	})
	return reply, err
}

func (h *Host) Unlink(ctx context.Context) error {
	h.linkMu.Lock()
	defer h.linkMu.Unlock()
	if err := h.unlink(ctx); err != nil {
		return err
	}
	_, err := h.Patch(ctx, Patch{Enabled: new(false), CloudRoute: new(false)})
	return err
}

func (h *Host) unlink(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.forgetUnlinkedLocked()
	identity := h.identity
	if identity.ComputerID == "" {
		return nil
	}
	if err := h.unlinkAtCloud(ctx, identity); err != nil && !alreadyUnlinked(err) {
		return err
	}
	return h.clearLinkedComputer(ctx, identity, "signed_out")
}

func (h *Host) unlinkAtCloud(ctx context.Context, identity Identity) error {
	current := h.account.Status()
	if current.Source == "session" {
		return h.account.UseDevice(ctx, func(ctx context.Context, creds cloudclient.Credentials) error {
			if h.account.Status().AccountID != identity.AccountID {
				return account.ErrSignInRequired
			}
			return h.cloud.UnlinkComputer(ctx, identity.ComputerID, creds)
		})
	}
	keys, err := loadHostKeys(h.account, identity, h.opts.Now())
	if errors.Is(err, errHostKeysMissing) {
		// Without its keys this computer cannot ask the cloud. The account can still remove the computer.
		h.opts.Logger.WarnContext(ctx, "Unlinked this computer without Compozy Cloud",
			"computer_id", identity.ComputerID)
		return nil
	}
	if err != nil {
		return err
	}
	return h.cloud.UnlinkComputerWithKey(ctx, identity.ComputerID, keys.signing)
}

const reasonComputerUnlinked = "computer_unlinked"

func alreadyUnlinked(err error) bool {
	switch cloudclient.FailureCode(err) {
	case "computer_not_found", reasonComputerUnlinked:
		return true
	case "reauth_required":
		failure, ok := errors.AsType[*cloudclient.Failure](err)
		return ok && (failure.Reason == reasonComputerUnlinked || failure.Reason == "account_deleted")
	}
	return false
}

func (h *Host) clearLinkedComputer(ctx context.Context, identity Identity, reason string) error {
	return h.forgetLink(ctx, identity, reason, func(ctx context.Context) { h.deleteKeys(ctx, identity) })
}

// forgetLink stops the run of a link and removes its stored state. The caller retires the keys of the link.
func (h *Host) forgetLink(
	ctx context.Context, identity Identity, reason string, retireKeys func(context.Context),
) error {
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := h.retireMoveKey(save, identity, func() error {
		if err := h.account.ObserveHostLink(save, identity.AccountID, reason); err != nil {
			return err
		}
		if err := h.store.WriteRemote(
			save,
			func(ctx context.Context, tx Tx) error { return tx.ClearLink(ctx) },
		); err != nil {
			return err
		}
		retireKeys(save)
		return nil
	}); err != nil {
		return err
	}
	if h.run != nil {
		h.run.authority.retire()
	}
	h.stopLocked()
	h.identity = Identity{}
	h.setCustomName("")
	h.wakeRevalidation()
	return nil
}

func hostFailureCode(err error) string {
	if failure, ok := errors.AsType[*cloudclient.Failure](err); ok {
		return failure.Code
	}
	return DescribeError(err).Code
}
