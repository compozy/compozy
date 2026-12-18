package browser

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"net/url"
	"slices"
	"strings"
	"sync"
)

const ErrorCodeVaultSecretNotFound ErrorCode = "vault_secret_not_found"

// VaultPolicyStore checks presence without decrypting. The secret foreign key
// revokes grants on deletion. ReadBrowserSecret must recheck the current grant.
type VaultPolicyStore interface {
	BrowserPolicy(
		ctx context.Context,
		profileID, workspaceID, ref string,
	) (policy VaultBrowserPolicy, secretExists bool, err error)
	SaveBrowserPolicy(context.Context, VaultBrowserPolicy) error
	RemoveBrowserPolicy(ctx context.Context, profileID, workspaceID, ref string) error
}

type VaultPolicy struct {
	Store          VaultPolicyStore
	AllowedOrigins []string
}

func browserSecretRef(ref string) bool {
	name, ok := strings.CutPrefix(ref, "vault:browser/")
	return ok && name != "" && !strings.ContainsAny(name, "/ \t\r\n")
}
func exactVaultOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && (u.Scheme == schemeHTTPS || u.Scheme == schemeHTTP) && u.User == nil && u.Hostname() != "" &&
		!strings.Contains(u.Host, "*") &&
		u.Scheme+"://"+u.Host == origin
}
func (v VaultPolicy) SetVaultPolicy(ctx context.Context, a Actor, r SetVaultPolicyRequest) (VaultBrowserPolicy, error) {
	var empty VaultBrowserPolicy
	if err := profileOperator(a); err != nil {
		return empty, err
	}
	if a.WorkspaceID == "" || !browserSecretRef(r.Ref) || len(r.AllowedOrigins) == 0 {
		return empty, invalidAction()
	}
	for _, o := range r.AllowedOrigins {
		if !exactVaultOrigin(o) {
			return empty, invalidAction()
		}
	}
	r.AllowedOrigins = slices.Clone(r.AllowedOrigins)
	p := VaultBrowserPolicy{ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID, SetVaultPolicyRequest: r}
	if err := v.Store.SaveBrowserPolicy(ctx, p); err != nil {
		return empty, err
	}
	return p, nil
}
func (v VaultPolicy) DeleteVaultPolicy(ctx context.Context, a Actor, ref string) error {
	if err := profileOperator(a); err != nil {
		return err
	}
	if a.WorkspaceID == "" || !browserSecretRef(ref) {
		return invalidAction()
	}
	return v.Store.RemoveBrowserPolicy(ctx, a.ProfileID, a.WorkspaceID, ref)
}

func originMismatch() error {
	return failure(ErrorCodeSecretOriginMismatch, "The focused field does not match the approved origin and document.")
}
func (v VaultPolicy) authorize(ctx context.Context, a Actor, ref, origin string) error {
	p, exists, err := v.Store.BrowserPolicy(ctx, a.ProfileID, a.WorkspaceID, ref)
	if err != nil {
		return err
	}
	if !exists {
		return failure(ErrorCodeVaultSecretNotFound, "The browser secret does not exist.")
	}
	if p.ProfileID != a.ProfileID || p.WorkspaceID != a.WorkspaceID || p.Ref != ref || !exactVaultOrigin(origin) ||
		!slices.Contains(p.AllowedOrigins, origin) ||
		len(v.AllowedOrigins) > 0 && !slices.Contains(v.AllowedOrigins, origin) {
		return originMismatch()
	}
	return nil
}

// VaultTarget comes from trusted node resolution under the tab writer lock.
type VaultTarget struct {
	TabID, SessionID string
	Epoch            uint64
	Binding          FocusedReceiverBinding
}

type VaultReceiver interface {
	FocusAndInspect(ctx context.Context, target VaultTarget) (FocusedReceiverBinding, error)
	FillFocusedIfMatched(
		ctx context.Context,
		session string,
		epoch uint64,
		binding FocusedReceiverBinding,
		plaintext string,
	) error
}

// VaultSurfaces must discard queued raw frames before returning from Protect.
// PersistTaint atomically sets vault_tainted and tainted_secret_refs_json.
// RestoreValue is for redaction only and never sends a value to a page.
type VaultSurfaces interface {
	Protect(ctx context.Context, key ProcessKey, tab string) error
	PersistTaint(ctx context.Context, key ProcessKey, tab string, refs json.RawMessage) error
	RestoreValue(ctx context.Context, key ProcessKey, ref string) ([]byte, error)
	ReloadTaintedGuest(ctx context.Context, tab string) error
}

type vaultTab struct {
	refs    []string
	blocked bool
}

// VaultFill belongs to one browser profile. An incognito context owns its own
// instance and drops it when the last tab closes.
type VaultFill struct {
	Key      ProcessKey
	Policy   VaultPolicy
	Reader   VaultReader
	Surfaces VaultSurfaces
	Values   RedactedValues
	write    sync.Mutex
	mu       sync.RWMutex
	tabs     map[string]vaultTab
}

func (v *VaultFill) state(tab string) vaultTab {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.tabs[tab]
}
func (v *VaultFill) set(tab string, s vaultTab) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.tabs == nil {
		v.tabs = make(map[string]vaultTab)
	}
	v.tabs[tab] = s
}
func (v *VaultFill) Tainted(tab string) bool { s := v.state(tab); return s.blocked || len(s.refs) > 0 }
func (v *VaultFill) CanRead(tab string) bool { return !v.state(tab).blocked }
func (v *VaultFill) ValidateEvaluate(tab string, r EvaluateRequest) error {
	return ValidateEvaluateRequest(r, v.Tainted(tab))
}

func (v *VaultFill) protect(ctx context.Context, tab string, refs []string, persist bool) error {
	v.set(tab, vaultTab{refs: refs, blocked: true})
	if err := v.Surfaces.Protect(ctx, v.Key, tab); err != nil {
		return err
	}
	if persist && v.Key.BrowserProfile != profileIncognito {
		data, err := json.Marshal(refs)
		if err != nil {
			return err
		}
		if err := v.Surfaces.PersistTaint(ctx, v.Key, tab, data); err != nil {
			return err
		}
	}
	return nil
}

func (v *VaultFill) Fill(ctx context.Context, a Actor, req ActRequest, target VaultTarget, driver VaultReceiver) error {
	if err := ValidateActRequest(req); err != nil {
		return err
	}
	if req.Action != actionFill || !browserSecretRef(req.SecretRef) {
		return invalidAction()
	}
	if err := v.validateTarget(a, target); err != nil {
		return err
	}
	b := target.Binding
	if err := v.Policy.authorize(ctx, a, req.SecretRef, b.Origin); err != nil {
		return err
	}
	actual, err := driver.FocusAndInspect(ctx, target)
	if err != nil || actual != b {
		return originMismatch()
	}
	v.write.Lock()
	defer v.write.Unlock()
	s := v.state(target.TabID)
	if s.blocked {
		return denied()
	}
	if err := v.Policy.authorize(ctx, a, req.SecretRef, actual.Origin); err != nil {
		return err
	}
	secret, err := v.Reader.ReadBrowserSecret(ctx, a, req.SecretRef, b.Origin)
	defer clear(secret)
	if err != nil {
		return err
	}
	if len(secret) == 0 {
		return originMismatch()
	}
	value := string(secret)
	v.Values.Register(value)
	refs := slices.Clone(s.refs)
	if !slices.Contains(refs, req.SecretRef) {
		refs = append(refs, req.SecretRef)
	}
	if err := v.protect(ctx, target.TabID, refs, true); err != nil {
		return err
	}
	v.set(target.TabID, vaultTab{refs: refs})
	if err = driver.FillFocusedIfMatched(ctx, target.SessionID, target.Epoch, b, value); err != nil {
		if errors.Is(err, &Error{Code: ErrorCodeControlLost}) {
			return controlLost()
		}
		return originMismatch()
	}
	return nil
}

func (v *VaultFill) InheritPopup(ctx context.Context, opener, tab string) error {
	v.write.Lock()
	defer v.write.Unlock()
	s := v.state(opener)
	if s.blocked {
		return denied()
	}
	if len(s.refs) == 0 {
		return nil
	}
	if err := v.protect(ctx, tab, s.refs, true); err != nil {
		return err
	}
	v.set(tab, s)
	return nil
}

// Restore runs before a persistent tab becomes visible to readers.
func (v *VaultFill) Restore(ctx context.Context, tab string, data json.RawMessage, desktop bool) error {
	v.write.Lock()
	defer v.write.Unlock()
	v.set(tab, vaultTab{blocked: true})
	var refs []string
	if v.Key.BrowserProfile == profileIncognito || json.Unmarshal(data, &refs) != nil || len(refs) == 0 {
		return denied()
	}
	if err := v.protect(ctx, tab, refs, false); err != nil {
		return err
	}
	for _, ref := range refs {
		if !browserSecretRef(ref) {
			return denied()
		}
		secret, err := v.Surfaces.RestoreValue(ctx, v.Key, ref)
		if err != nil || len(secret) == 0 {
			clear(secret)
			return denied()
		}
		v.Values.Register(string(secret))
		clear(secret)
	}
	if desktop {
		if err := v.Surfaces.ReloadTaintedGuest(ctx, tab); err != nil {
			return err
		}
	}
	v.set(tab, vaultTab{refs: refs})
	return nil
}

// MaskCapture applies verified input and reflected-text bounds in output
// coordinates. An incomplete scan requires a fully opaque frame.
func (v *VaultFill) MaskCapture(tab string, dst draw.Image, regions []image.Rectangle, complete bool) {
	s := v.state(tab)
	if !s.blocked && len(s.refs) == 0 {
		return
	}
	if s.blocked || !complete {
		regions = []image.Rectangle{dst.Bounds()}
	}
	for _, r := range regions {
		draw.Draw(dst, r.Intersect(dst.Bounds()), image.Black, image.Point{}, draw.Src)
	}
}

// OfferFrame selects an already masked image for tainted streams. Producers
// must call this method for every frame, including those for new viewers.
func (v *VaultFill) OfferFrame(tab string, viewer *Viewer, raw, masked []byte, offer func([]byte) error) error {
	v.mu.RLock()
	defer v.mu.RUnlock()
	s := v.tabs[tab]
	if s.blocked ||
		len(s.refs) > 0 && (viewer.mode == AttachRead || viewer.actor.Kind == ActorApp || len(masked) == 0) {
		viewer.window.Pause(true)
		return nil
	}
	if len(s.refs) > 0 {
		return offer(masked)
	}
	return offer(raw)
}

func (v *VaultFill) validateTarget(a Actor, target VaultTarget) error {
	if !validActor(a) || a.Kind == ActorApp || a.ProfileID == "" || v.Key.BrowserProfile == "" ||
		a.ProfileID != v.Key.ProfileID ||
		WorkspaceStorageID(a.ProfileID, a.WorkspaceID) != WorkspaceStorageID(v.Key.ProfileID, v.Key.WorkspaceID) {
		return denied()
	}
	b := target.Binding
	if target.TabID == "" || target.Epoch == 0 || b.DocumentGen == 0 || b.BackendNodeID <= 0 || b.FrameID == "" {
		return originMismatch()
	}
	return nil
}
