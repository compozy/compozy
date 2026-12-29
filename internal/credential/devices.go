package credential

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

type challenge struct {
	registration remoteproto.CredentialRegistration
	raw          []byte
}
type SigningContext struct {
	Admission
	ComputerName                string
	ServerTime, MaxGrantSeconds int64
	Active                      int
	Keys                        []Approver
}

func (e *Engine) authorized(ctx context.Context, actor Actor) bool {
	if actor.DeviceID == LocalDeviceID {
		return actor.LocalOperator
	}
	return actor.DeviceID != "" && !actor.LocalOperator && e.opts.Authorized != nil &&
		e.opts.Authorized(ctx, actor.DeviceID)
}
func (e *Engine) Context(ctx context.Context) (out SigningContext, err error) {
	out.ComputerName = e.opts.ComputerName()
	_, maxGrant := e.opts.Limits()
	out.MaxGrantSeconds = int64(maxGrant / time.Second)
	err = e.read(ctx, func(tx Reader, now time.Time) error {
		out.ServerTime = now.Unix()
		out.Admission, err = tx.Admission()
		if err != nil {
			return err
		}
		keys, err := tx.Keys()
		if err != nil {
			return err
		}
		for _, k := range keys {
			if k.Key.DeviceID != LocalDeviceID && !e.authorized(ctx, Actor{DeviceID: k.Key.DeviceID}) {
				continue
			}
			if k.State == ApproverActive {
				out.Active++
			}
			out.Keys = append(out.Keys, k)
		}
		return nil
	})
	return out, err
}
func (e *Engine) Challenge(ctx context.Context, actor Actor, kind remoteproto.DeviceKind) (string, time.Time, error) {
	if !e.authorized(ctx, actor) {
		return "", time.Time{}, ErrOperatorOnly
	}
	if (kind != remoteproto.DeviceKindBrowser && kind != remoteproto.DeviceKindDesktop &&
		kind != remoteproto.DeviceKindMobile) ||
		(kind == remoteproto.DeviceKindMobile) != (actor.Kind == remoteproto.DeviceKindMobile) {
		return "", time.Time{}, ErrApprovalInvalid
	}
	s, err := e.Context(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	if s.State == AdmissionNever {
		return "", time.Time{}, ErrSourceMissing
	}
	var nonce [32]byte
	rand.Read(nonce[:])
	r := remoteproto.CredentialRegistration{
		Version:     1,
		Type:        "registration",
		AuthorityID: s.AuthorityID,
		Generation:  s.Generation,
		DeviceID:    actor.DeviceID,
		Kind:        kind,
		Nonce:       base64.RawURLEncoding.EncodeToString(nonce[:]),
		ExpiresAt:   s.ServerTime + 300,
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return "", time.Time{}, err
	}
	id := base64.RawURLEncoding.EncodeToString(raw)
	e.mu.Lock()
	defer e.mu.Unlock()
	for id, c := range e.challenges {
		if c.registration.ExpiresAt <= s.ServerTime || c.registration.Generation != s.Generation {
			delete(e.challenges, id)
		}
	}
	if len(e.challenges) >= 1024 {
		return "", time.Time{}, ErrRequestLimit
	}
	e.challenges[id] = challenge{r, raw}
	return id, time.Unix(r.ExpiresAt, 0).UTC(), nil
}
func (e *Engine) consume(actor Actor, id string) (challenge, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, ok := e.challenges[id]
	if !ok || c.registration.DeviceID != actor.DeviceID {
		return challenge{}, ErrChallengeExpired
	}
	delete(e.challenges, id)
	if e.opts.Clock().Unix() >= c.registration.ExpiresAt {
		return challenge{}, ErrChallengeExpired
	}
	return c, nil
}
func proofError(err error, now time.Time) error {
	switch {
	case errors.Is(err, remoteproto.ErrCredentialClock):
		return ErrClockSkew.With(map[string]any{"server_time": now.Unix()})
	case errors.Is(err, remoteproto.ErrCredentialSync):
		return ErrApproverSyncedKey
	case errors.Is(err, remoteproto.ErrCredentialOrigin):
		return ErrOriginUnsupported
	default:
		return ErrApprovalInvalid
	}
}
func sameSlot(a, b Approver) bool {
	return a.Key.DeviceID == b.Key.DeviceID && a.Kind == b.Kind && a.Key.RPID == b.Key.RPID
}
func replaceSlot(tx Transaction, k Approver, state string) error {
	keys, err := tx.Keys()
	if err != nil {
		return err
	}
	pending := 0
	for _, old := range keys {
		if old.State == state && sameSlot(k, old) {
			if err := tx.RemoveKey(old.Key.KeyID); err != nil {
				return err
			}
		} else if old.State == ApproverPending {
			pending++
		}
	}
	if state == ApproverPending && pending >= 10 {
		return ErrRequestLimit
	}
	return nil
}
func activate(tx Transaction, k Approver, by, jti string) (Approver, error) {
	if err := replaceSlot(tx, k, ApproverActive); err != nil {
		return Approver{}, err
	}
	if err := tx.Activate(k, by, jti); err != nil {
		return Approver{}, err
	}
	return tx.Key(k.Key.KeyID)
}
func (e *Engine) registrationKey(
	c challenge,
	actor Actor,
	input ApproverInput,
) (remoteproto.ApprovalKey, error) {
	r := c.registration
	var err error
	var key remoteproto.ApprovalKey
	switch {
	case r.Kind == remoteproto.DeviceKindMobile && input.WebAuthn == nil && actor.Kind == r.Kind:
		key, err = remoteproto.VerifyPhoneRegistration(input.JWS, c.raw, e.opts.Clock())
	case r.Kind != remoteproto.DeviceKindMobile && input.WebAuthn != nil &&
		input.JWS == "" && actor.Kind != remoteproto.DeviceKindMobile:
		key, err = remoteproto.VerifyWebAuthnRegistration(*input.WebAuthn, c.raw, e.opts.HostedName())
	default:
		return remoteproto.ApprovalKey{}, ErrApprovalInvalid
	}
	if err != nil {
		return remoteproto.ApprovalKey{}, proofError(err, e.opts.Clock())
	}
	return key, nil
}

func (e *Engine) AddApprover(ctx context.Context, actor Actor, input ApproverInput) (out Approver, err error) {
	if strings.TrimSpace(input.Name) == "" || len(input.Name) > 256 {
		return out, ErrApprovalInvalid
	}
	c, err := e.consume(actor, input.Registration)
	if err != nil {
		return out, err
	}
	r := c.registration
	key, err := e.registrationKey(c, actor, input)
	if err != nil {
		return out, err
	}
	key.KeyID, key.DeviceID, key.AuthorityID = newID("cak_"), actor.DeviceID, r.AuthorityID
	err = e.transact(ctx, func(tx Transaction, now time.Time) error {
		a, err := tx.Admission()
		if err != nil {
			return err
		}
		if a.AuthorityID != r.AuthorityID || a.Generation != r.Generation || now.Unix() >= r.ExpiresAt {
			return ErrChallengeExpired
		}
		if !e.authorized(ctx, actor) {
			return ErrApproverUnconfirmed
		}
		k := Approver{
			Key:        key,
			Name:       input.Name,
			Kind:       r.Kind,
			State:      ApproverPending,
			Generation: r.Generation,
			CreatedAt:  now,
			ExpiresAt:  now.Add(10 * time.Minute),
		}
		k.Subject, err = json.Marshal(
			map[string]any{
				"v":              1,
				"type":           "device",
				"authority_id":   a.AuthorityID,
				"device_id":      key.DeviceID,
				"key_id":         key.KeyID,
				"device_kind":    k.Kind,
				subjectName:      k.Name,
				"key_thumbprint": remoteproto.CredentialDigest(key.PublicKey),
				"created_at":     now.Unix(),
				"expires_at":     k.ExpiresAt.Unix(),
			},
		)
		if err != nil {
			return err
		}
		if err := replaceSlot(tx, k, ApproverPending); err != nil {
			return err
		}
		if err := tx.Register(k); err != nil {
			return err
		}
		out = k
		if actor.LocalOperator && a.State == AdmissionOpen {
			out, err = activate(tx, k, ActorOperator, "")
		}
		return err
	})
	return out, err
}

func (e *Engine) authenticate(
	ctx context.Context,
	tx Transaction,
	actor Actor,
	purpose, id string,
	proof remoteproto.ApprovalProof,
	now time.Time,
) (remoteproto.CredentialStatement, error) {
	var empty remoteproto.CredentialStatement
	keyID, err := proof.SigningKeyID()
	if err != nil {
		return empty, ErrApprovalInvalid
	}
	k, err := tx.Key(keyID)
	if err != nil || k.State != ApproverActive || k.Key.DeviceID != actor.DeviceID || !e.authorized(ctx, actor) ||
		(actor.Kind == remoteproto.DeviceKindMobile) != (k.Kind == remoteproto.DeviceKindMobile) {
		return empty, ErrApproverUnconfirmed
	}
	a, err := tx.Admission()
	if err != nil {
		return empty, err
	}
	k.Key.AuthorityID = a.AuthorityID
	st, err := remoteproto.AuthenticateApproval(proof, k.Key)
	if err != nil {
		return empty, proofError(err, now)
	}
	if st.Purpose != purpose || st.SubjectID != id || a.Generation != k.Generation {
		return empty, ErrApprovalInvalid
	}
	return st, nil
}

func checkFirstApprover(tx Transaction, actor Actor, a Admission) error {
	if actor.LocalOperator && actor.DeviceID == LocalDeviceID && a.State == AdmissionOpen {
		return nil
	}
	keys, err := tx.Keys()
	if err != nil {
		return err
	}
	var names []string
	for _, key := range keys {
		if key.State == ApproverActive {
			names = append(names, key.Name)
		}
	}
	return ErrApproverProofRequired.With(map[string]any{"devices": names})
}

func (e *Engine) ConfirmApprover(
	ctx context.Context,
	actor Actor,
	id, code string,
	proof *remoteproto.ApprovalProof,
) (out Approver, err error) {
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
	err = e.transact(ctx, func(tx Transaction, now time.Time) error {
		k, err := tx.Key(id)
		if err != nil {
			return err
		}
		a, err := tx.Admission()
		if err != nil {
			return err
		}
		by := ActorOperator
		var st remoteproto.CredentialStatement
		if proof != nil {
			st, err = e.authenticate(ctx, tx, actor, "device", id, *proof, now)
			if err != nil {
				return err
			}
			by = "approver:" + st.KeyID
			if k.State != ApproverPending && k.ConfirmJTI == st.JTI && k.ConfirmedBy == by {
				out = k
				return nil
			}
			if k.State == ApproverActive || k.State == ApproverRevoked {
				return ErrAlreadyResolved
			}
		}
		if k.State != ApproverPending || !now.Before(k.ExpiresAt) || k.Generation != a.Generation {
			return ErrChallengeExpired
		}
		if code != remoteproto.ComparisonCode(k.Subject) {
			return ErrCodeMismatch
		}
		if !e.authorized(ctx, Actor{DeviceID: k.Key.DeviceID, LocalOperator: k.Key.DeviceID == LocalDeviceID}) {
			return ErrApproverUnconfirmed
		}
		if proof == nil {
			if err := checkFirstApprover(tx, actor, a); err != nil {
				return err
			}
		} else {
			if err := st.Validate(now, remoteproto.CredentialDigest(k.Subject), nil); err != nil {
				return proofError(err, now)
			}
			if err := tx.Touch(st.KeyID); err != nil {
				return err
			}
		}
		out, err = activate(tx, k, by, st.JTI)
		return err
	})
	return out, err
}

func (e *Engine) RemoveApprover(ctx context.Context, actor Actor, id string) error {
	return e.transact(ctx, func(tx Transaction, _ time.Time) error {
		if !e.authorized(ctx, actor) {
			return ErrOperatorOnly
		}
		return tx.RemoveKey(id)
	})
}
