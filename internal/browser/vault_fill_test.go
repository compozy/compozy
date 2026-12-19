package browser

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"testing"
)

type vaultFixture struct {
	policy                                       VaultBrowserPolicy
	current                                      FocusedReceiverBinding
	missing, drift, focused, protected, reloaded bool
	reads, inputs, writes                        int
	saved                                        json.RawMessage
}

func (f *vaultFixture) BrowserPolicy(context.Context, string, string, string) (VaultBrowserPolicy, bool, error) {
	return f.policy, !f.missing, nil
}
func (f *vaultFixture) SaveBrowserPolicy(_ context.Context, p VaultBrowserPolicy) error {
	f.policy = p
	return nil
}
func (f *vaultFixture) RemoveBrowserPolicy(context.Context, string, string, string) error {
	f.policy = VaultBrowserPolicy{}
	return nil
}
func (f *vaultFixture) ReadBrowserSecret(context.Context, Actor, string, string) ([]byte, error) {
	f.reads++
	return []byte("fixture value"), nil
}
func (f *vaultFixture) RestoreValue(context.Context, ProcessKey, string) ([]byte, error) {
	return []byte("fixture value"), nil
}
func (f *vaultFixture) ReloadTaintedGuest(context.Context, string) error {
	f.reloaded = true
	return nil
}
func (f *vaultFixture) Protect(context.Context, ProcessKey, string) error {
	f.protected = true
	return nil
}
func (f *vaultFixture) PersistTaint(_ context.Context, _ ProcessKey, _ string, refs json.RawMessage) error {
	f.writes++
	f.saved = refs
	if f.drift {
		f.current.DocumentGen++
	}
	return nil
}
func (f *vaultFixture) FocusAndInspect(context.Context, VaultTarget) (FocusedReceiverBinding, error) {
	f.focused = true
	return f.current, nil
}

func (f *vaultFixture) FillFocusedIfMatched(
	_ context.Context,
	_ string,
	_ uint64,
	b FocusedReceiverBinding,
	_ string,
) error {
	if f.current != b || !f.protected {
		return originMismatch()
	}
	f.inputs++
	return nil
}
func vaultSetup() (*VaultFill, *vaultFixture, Actor, ActRequest, VaultTarget) {
	a := Actor{Kind: ActorHuman, ID: "operator", IsOperator: true, ProfileID: "p", WorkspaceID: "w"}
	req := ActRequest{Action: "fill", Selector: "#field", SecretRef: "vault:browser/test"}
	b := FocusedReceiverBinding{Origin: "https://test.invalid", FrameID: "f", BackendNodeID: 7, DocumentGen: 1}
	f := &vaultFixture{
		current: b,
		policy: VaultBrowserPolicy{
			ProfileID:             "p",
			WorkspaceID:           "w",
			SetVaultPolicyRequest: SetVaultPolicyRequest{Ref: req.SecretRef, AllowedOrigins: []string{b.Origin}},
		},
	}
	v := &VaultFill{Key: ProcessKey{"p", "w", "default"}, Reader: f, Surfaces: f, Policy: VaultPolicy{Store: f}}
	return v, f, a, req, VaultTarget{TabID: "tab", Epoch: 1, Binding: b}
}
func TestVaultPolicyAndNamespace(t *testing.T) {
	t.Parallel()
	for _, kind := range []ActorKind{ActorAgent, ActorExtension, ActorApp} {
		t.Run("Should reject policy changes by "+string(kind), func(t *testing.T) {
			t.Parallel()
			v, f, a, _, _ := vaultSetup()
			a.Kind = kind
			_, err := v.Policy.SetVaultPolicy(t.Context(), a, f.policy.SetVaultPolicyRequest)
			requireCode(t, err, ErrorCodeOperatorOnly)
		})
	}
	t.Run("Should deny deleted, unbound, foreign and globally disallowed secrets before focus", func(t *testing.T) {
		t.Parallel()
		v, f, a, r, target := vaultSetup()
		fill := func() error { return v.Fill(t.Context(), a, r, target, f) }
		f.missing = true
		requireCode(t, fill(), ErrorCodeVaultSecretNotFound)
		f.missing = false
		f.policy.WorkspaceID = "other"
		requireCode(t, fill(), ErrorCodeSecretOriginMismatch)
		f.policy.WorkspaceID = a.WorkspaceID
		v.Policy.AllowedOrigins = []string{"https://other.invalid"}
		requireCode(t, fill(), ErrorCodeSecretOriginMismatch)
		v.Policy.AllowedOrigins = nil
		requireOK(t, v.Policy.DeleteVaultPolicy(t.Context(), a, r.SecretRef))
		requireCode(t, fill(), ErrorCodeSecretOriginMismatch)
		if f.reads != 0 || f.focused {
			t.Fatal("unauthorized access reached the page or Vault")
		}
	})
}
func TestVaultFocusFirstFillAndTaint(t *testing.T) {
	t.Parallel()
	t.Run("Should verify focus before decryption and again after the taint transaction", func(t *testing.T) {
		t.Parallel()
		v, f, a, r, target := vaultSetup()
		f.current.BackendNodeID++
		requireCode(t, v.Fill(t.Context(), a, r, target, f), ErrorCodeSecretOriginMismatch)
		if f.reads != 0 {
			t.Fatal("decrypted before focus verification")
		}
		f.current = target.Binding
		f.drift = true
		requireCode(t, v.Fill(t.Context(), a, r, target, f), ErrorCodeSecretOriginMismatch)
		if f.inputs != 0 || f.writes != 1 || !f.protected || !v.Tainted("tab") {
			t.Fatal("recipient drift exposed input")
		}
		recovered, _, _, _, _ := vaultSetup()
		recovered.Surfaces = f
		requireOK(t, recovered.Restore(t.Context(), "tab", f.saved, true))
		if !f.reloaded || recovered.Values.Scrub("fixture+value") != "[redacted]" {
			t.Fatal("restart missed redaction or reload")
		}
	})
	t.Run("Should protect incognito popups, stream viewers and captures without persistence", func(t *testing.T) {
		t.Parallel()
		v, f, a, r, target := vaultSetup()
		v.Key.BrowserProfile = "incognito"
		requireOK(t, v.Fill(t.Context(), a, r, target, f))
		requireOK(t, v.InheritPopup(t.Context(), "tab", "child"))
		if f.writes != 0 || f.inputs != 1 {
			t.Fatal("incorrect incognito side effects")
		}
		for _, id := range []string{"tab", "child"} {
			requireCode(
				t,
				v.ValidateEvaluate(id, EvaluateRequest{Expression: "String(1)"}),
				ErrorCodeTabTaintedEvaluateDenied,
			)
		}
		tab := &liveTab{id: "tab", vault: v}
		mask, err := tab.maskedLoginImage(5000, 200)
		requireOK(t, err)
		if !mask.Opaque() || mask.RGBAAt(4999, 199) != (color.RGBA{A: 255}) {
			t.Fatal("incomplete 2x mask")
		}
		_, err = tab.maskedLoginImage(5000, 5000)
		requireCode(t, err, ErrorCodeInvalidRequest)
		pixels := image.NewRGBA(image.Rect(0, 0, 3, 1))
		v.MaskCapture("child", pixels, []image.Rectangle{image.Rect(0, 0, 1, 1), image.Rect(2, 0, 3, 1)}, true)
		if pixels.RGBAAt(0, 0) != (color.RGBA{A: 255}) || pixels.RGBAAt(2, 0).A != 255 || pixels.RGBAAt(1, 0).A != 0 {
			t.Fatal("capture masks missed the field or echo")
		}
		viewer := &Viewer{window: &viewerBuffer{}, mode: AttachRead}
		var delivered string
		send := func(data []byte) error { delivered = string(data); return nil }
		requireOK(t, v.OfferFrame("tab", viewer, []byte("raw"), []byte("safe"), send))
		if delivered != "" {
			t.Fatal("read viewer received a tainted frame")
		}
		viewer.mode = AttachOperate
		requireOK(t, v.OfferFrame("tab", viewer, []byte("raw"), []byte("safe"), send))
		if delivered != "safe" {
			t.Fatal("operator received an unmasked frame")
		}
	})
}
