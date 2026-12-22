// SPDX-License-Identifier: FSL-1.1-MIT

package web

import (
	"net/http"

	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/cloud/store"
)

const signInTitle = "native_cloud_sign_in"

func (p signInPages) activate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()
	browser := activationBrowser(w, r)
	code, provider, fresh := query.Get("user_code"), query.Get("provider"), query.Get("max_age") == "0"
	if code == "" {
		p.render(w, r, signInPage{Title: signInTitle, EnterCode: true, Fresh: fresh}, nil)
		return
	}
	grant, err := p.service.FindActivation(r.Context(), browser, code)
	p.render(w, r, p.activationPage(grant, provider, fresh, err), err)
}

func (p signInPages) continueActivation(w http.ResponseWriter, r *http.Request) {
	browser := readCookie(r, activationCookie)
	if browser == "" || !parseForm(w, r) {
		p.render(w, r, signInPage{Title: signInTitle, EnterCode: true}, auth.ErrInvalidRequest)
		return
	}
	code, provider := r.PostForm.Get("user_code"), r.PostForm.Get("provider")
	fresh := r.PostForm.Get("max_age") == "0"
	grant, err := p.service.FindActivation(r.Context(), browser, code)
	if err == nil {
		err = p.service.VerifyBrowser(r, r.PostForm.Get("cf-turnstile-response"), auth.ActivateAction)
	}
	if err == nil {
		var next string
		next, err = p.service.BeginDeviceOAuth(r.Context(), grant, provider, browser, fresh)
		if err == nil {
			bindAppleCallback(w, provider, browser)
			setPageHeaders(w)
			// #nosec G710 -- OAuth uses a configured endpoint and encodes the query parameters.
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
	}
	p.render(w, r, p.activationPage(grant, provider, fresh, err), err)
}

func (p signInPages) activationPage(grant store.DeviceGrant, provider string, fresh bool, err error) signInPage {
	if err != nil && err != auth.ErrTurnstile {
		page := signInPage{Code: grant.UserCode, Installation: grant.ClientName}
		if f, ok := err.(*auth.Failure); ok {
			page.CodeUsed = f.Code == "device_code_used"
			page.EnterCode = f.Code == "user_code_invalid"
		}
		return page
	}
	if grant.Provider != "" {
		provider = grant.Provider
	}
	if fresh && provider == "" {
		provider = auth.Google
	}
	page := signInPage{
		Title: signInTitle, Action: activatePath, SiteKey: p.service.TurnstileSiteKey(), Fresh: fresh,
		Code: grant.UserCode, Installation: grant.ClientName, Platform: grant.ClientPlatform, Location: grant.Location,
		Providers: providerButtons(provider, p.service.AppleEnabled()), TurnstileAction: auth.ActivateAction,
	}
	if !fresh && (provider == "" || provider == auth.Google) {
		page.RecoveryURL = activatePath + "?" + auth.ActivationQuery(grant.UserCode, auth.Google, true)
	}
	return page
}

func (p signInPages) callback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()
	p.finishCallback(w, r, auth.Callback{
		Provider: r.PathValue("provider"), State: query.Get("state"), Code: query.Get("code"),
		Denied: query.Get("error") != "", Cookie: readCookie(r, activationCookie),
	})
}

// appleCallback receives Apple's form_post. The Lax activation cookie does not survive the
// cross-site POST, so browser and activation attempts use the SameSite=None Apple cookie.
func (p signInPages) appleCallback(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		p.render(w, r, callbackError(store.DeviceGrant{}, auth.Apple, auth.ErrInvalidRequest), auth.ErrInvalidRequest)
		return
	}
	form := r.PostForm
	p.finishCallback(w, r, auth.Callback{
		Provider: auth.Apple, State: form.Get("state"), Code: form.Get("code"), Denied: form.Get("error") != "",
		Cookie: readCookie(r, appleCallbackCookie),
		Apple:  auth.AppleForm{IDToken: form.Get("id_token"), User: form.Get("user")},
	})
}

func (p signInPages) finishCallback(w http.ResponseWriter, r *http.Request, cb auth.Callback) {
	cb.BrowserBinding, cb.UserAgent = readCookie(r, browserCookie), r.UserAgent()
	cb.Location, cb.Locale = p.service.RequestLocation(r.Header), pageLocale(w, r).Tag()
	result, err := p.service.CompleteOAuth(r.Context(), cb)
	if result.MobileRedirect != "" {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// #nosec G710 -- the redirect URI is on the configured mobile allowlist.
		http.Redirect(w, r, result.MobileRedirect, http.StatusSeeOther)
		return
	}
	if result.NoticeEventID != 0 {
		p.afterNoticeOAuth(w, r, result, err)
		return
	}
	if result.WebSession != "" {
		setCookie(w, webSessionCookie, result.WebSession, auth.WebSessionTTL)
	}
	if result.PurchaseReturn != "" {
		p.billing.afterOAuth(w, r, result.PurchaseReturn, err)
		return
	}
	if result.Browser.Redirect != "" {
		redirectBrowser(w, r, result.Browser)
		return
	}
	if err != nil {
		p.render(w, r, callbackError(result.Grant, cb.Provider, err), err)
		return
	}
	p.render(w, r, signInPage{
		Title: "native_cloud_signed_in", SignedIn: true,
		Installation: result.Grant.ClientName, AccountEmail: result.Account.Email,
	}, nil)
}

func callbackError(grant store.DeviceGrant, provider string, err error) signInPage {
	page := signInPage{Code: grant.UserCode, Installation: grant.ClientName}
	if f, ok := err.(*auth.Failure); ok {
		page.CodeUsed = f.Code == "device_code_used"
		switch f.Code {
		case "sign_in_email_unverified":
			page.UnverifiedProvider = providerButtons(provider, true)[0].Name
			if grant.UserCode != "" {
				page.RetryURL = activatePath + "?" + auth.ActivationQuery(grant.UserCode, provider, false)
			}
		case "fresh_sign_in_required":
			if grant.UserCode != "" {
				page.RetryURL = activatePath + "?" + auth.ActivationQuery(grant.UserCode, provider, true)
			}
		}
	}
	return page
}
