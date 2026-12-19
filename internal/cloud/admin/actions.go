// SPDX-License-Identifier: FSL-1.1-MIT

package admin

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/billing"
	"github.com/compozy/compozy/internal/cloud/control"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/uilocale"
)

type confirmation struct {
	Kind, Label, Consequence              string
	AccountID, Target, Provider, Hostname string
	Generation                            int64
	Cap                                   int32
	Policy                                remoteproto.GatePolicy
	GraceUntil                            string
}

const (
	suspendAction = "suspend"
	emailParam    = "email"
	providerParam = "provider"
	reasonParam   = "reason"
)

func (c *console) confirm(w http.ResponseWriter, r *http.Request) {
	locale := uilocale.FromRequest(r)
	ctx, query := r.Context(), r.URL.Query()
	action := confirmation{
		Kind: r.PathValue("action"), AccountID: query.Get("account_id"),
		Target: query.Get("target"), Provider: query.Get("provider"),
	}
	data := page{Confirm: &action, Back: adminPath}
	switch action.Kind {
	case "gate-policy":
		policy, err := c.db.GatePolicy(ctx)
		if err != nil {
			c.fail(w, r, err)
			return
		}
		action.Label = "native_admin_gate_action"
		action.Consequence = locale.Text("native_admin_gate_notice")
		action.Policy = policy
		if policy.Until != nil {
			action.GraceUntil = policy.Until.UTC().Format("2006-01-02T15:04")
		}
	case "delete-tunnel":
		tunnel, err := c.db.AdminTunnel(ctx, strings.ToLower(strings.TrimSpace(action.Target)))
		if err != nil {
			c.fail(w, r, err)
			return
		}
		action.AccountID, action.Hostname, action.Generation = tunnel.AccountID, tunnel.Hostname, tunnel.Generation
		action.Label = "native_admin_delete_tunnel"
		action.Consequence = locale.Format(
			"native_admin_delete_tunnel_notice",
			map[string]string{"host": tunnel.Hostname, emailParam: tunnel.Email},
		)
		data.Back = "/admin/accounts/" + tunnel.AccountID
	default:
		account, err := c.db.AdminAccount(ctx, action.AccountID)
		if err != nil {
			c.fail(w, r, err)
			return
		}
		if !accountConfirmation(&action, account, locale) {
			c.fail(w, r, store.ErrNotFound)
			return
		}
		data.Back = "/admin/accounts/" + account.ID
	}
	data.Title = action.Label
	c.render(w, r, http.StatusOK, data)
}

func accountConfirmation(a *confirmation, account store.AdminAccount, locale uilocale.Locale) bool {
	values := map[string]string{emailParam: account.Email, "target": a.Target, providerParam: a.Provider}
	switch a.Kind {
	case suspendAction:
		a.Label = "native_admin_suspend"
		a.Consequence = locale.Format("native_admin_suspend_notice", values)
	case "unsuspend":
		a.Label = "native_admin_unsuspend"
		a.Consequence = locale.Format("native_admin_unsuspend_notice", values)
	case "revoke-device":
		a.Label = "native_admin_revoke_device"
		a.Consequence = locale.Format("native_admin_revoke_device_notice", values)
	case "revoke-session":
		a.Label = "native_admin_revoke_session"
		a.Consequence = locale.Format("native_admin_revoke_session_notice", values)
	case "hosted-route-cap":
		a.Label = "native_admin_route_cap"
		a.Consequence = locale.Format("native_admin_route_cap_notice", values)
		a.Cap = account.CloudRoutesMax
	case "complimentary-pro":
		a.Label = "native_admin_grant_pro"
		a.Consequence = locale.Format("native_admin_grant_pro_notice", values)
	case "detach-identity":
		a.Label = "native_admin_detach"
		a.Consequence = locale.Format("native_admin_detach_notice", values)
	case "start-deletion":
		a.Label = "native_admin_delete"
		a.Consequence = locale.Format("native_admin_delete_notice", values)
	default:
		return false
	}
	return true
}

func (c *console) apply(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) || r.PostForm.Get("confirm") != "yes" {
		c.render(w, r, http.StatusBadRequest, page{Title: "native_admin_confirm_required"})
		return
	}
	id, err := c.applyAction(r)
	if err != nil {
		c.fail(w, r, err)
		return
	}
	if id == 0 {
		back := adminPath
		if account := r.PostForm.Get("account_id"); strings.HasPrefix(account, "acc_") {
			back += "/accounts/" + account
		}
		c.render(w, r, http.StatusOK, page{Title: "native_admin_no_changes", Back: back})
		return
	}
	// #nosec G710 -- A fixed relative path with a formatted event ID.
	http.Redirect(w, r, eventURL(id), http.StatusSeeOther)
}

func (c *console) applyAction(r *http.Request) (int64, error) {
	ctx, form := r.Context(), r.PostForm
	account, email := form.Get("account_id"), operator(r)
	switch r.PathValue("action") {
	case suspendAction, "unsuspend":
		return c.accounts.SetAdminSuspension(ctx, account, email, r.PathValue("action") == suspendAction)
	case "revoke-device":
		return c.accounts.AdminRevokeDevice(ctx, account, email, remoteproto.DeviceID(form.Get("target")))
	case "revoke-session":
		return c.accounts.AdminRevokeSession(ctx, account, email, form.Get("target"))
	case "delete-tunnel":
		return c.takeDownTunnel(r)
	case "hosted-route-cap":
		routeCap, err := strconv.ParseInt(form.Get("cap"), 10, 32)
		if err != nil {
			return 0, control.ErrInvalidInput
		}
		return c.accounts.AdminSetHostedRouteCap(ctx, account, email, int32(routeCap))
	case "complimentary-pro":
		end, ok := parseAdminTime(form.Get("ends_at"))
		if !ok {
			return 0, billing.ErrComplimentaryEnd
		}
		return c.billing.GrantComplimentary(ctx, account, "admin:"+email, end)
	case "detach-identity":
		return c.accounts.AdminDetachIdentity(ctx, account, email,
			form.Get("provider"), form.Get("target"), form.Get("written_request"))
	case "start-deletion":
		return c.accounts.StartAccountDeletion(ctx, account, email)
	case "gate-policy":
		return c.changeGatePolicy(r)
	default:
		return 0, store.ErrNotFound
	}
}

func (c *console) takeDownTunnel(r *http.Request) (int64, error) {
	form := r.PostForm
	target, err := c.db.AdminTunnel(r.Context(), strings.ToLower(strings.TrimSpace(form.Get("hostname"))))
	if err != nil {
		return 0, err
	}
	if strconv.FormatInt(target.Generation, 10) != form.Get("generation") ||
		target.AccountID != form.Get("account_id") {
		return 0, control.ErrInvalidInput
	}
	return c.accounts.AdminTakeDownTunnel(r.Context(), target, operator(r))
}

func (c *console) changeGatePolicy(r *http.Request) (int64, error) {
	form := r.PostForm
	policy := remoteproto.GatePolicy{
		Mode:    remoteproto.GateMode(form.Get("mode")),
		Message: strings.TrimSpace(form.Get("message")),
	}
	if policy.Mode == remoteproto.GateGrace {
		until, ok := parseAdminTime(form.Get("until"))
		if !ok {
			return 0, remoteproto.ErrGatePolicyInvalid
		}
		policy.Until = &until
	}
	return c.db.ChangeGatePolicy(r.Context(), "admin:"+operator(r), policy, c.config.Now())
}

func parseAdminTime(raw string) (time.Time, bool) {
	value, err := time.Parse("2006-01-02T15:04", raw)
	if err != nil {
		value, err = time.Parse(time.RFC3339, raw)
	}
	return value, err == nil
}

func parseForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	return r.ParseForm() == nil
}

func eventURL(id int64) string { return "/admin/events/" + strconv.FormatInt(id, 10) }
