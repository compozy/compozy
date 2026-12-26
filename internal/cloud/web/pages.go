// SPDX-License-Identifier: FSL-1.1-MIT

package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/api"
	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/cloud/billing"
	"github.com/compozy/compozy/internal/cloud/control"
	"github.com/compozy/compozy/internal/cloud/email"
	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/compozy/compozy/packages/brand"
)

const (
	activationCookie     = "__Host-compozy_act"
	appleCallbackCookie  = "__Host-compozy_apple"
	webSessionCookie     = "__Host-compozy_ws"
	browserCookie        = "__Host-compozy_bd"
	activatePath         = "/activate"
	authorizePath        = "/v1/browser/authorize"
	revalidateBrowserTTL = 365 * 24 * time.Hour
)

//go:embed sign-in.html billing.html account-lifecycle.html assets/*
var pages embed.FS

type signInPages struct {
	service   *auth.Service
	template  *template.Template
	billing   billingPages
	lifecycle accountPages
}

func Register(
	mux *http.ServeMux, service *auth.Service, bills *billing.Service, limiter *api.AccountLimiter,
	accounts *control.Service, links *email.UnsubscribeLinks,
) error {
	t, err := template.ParseFS(pages, "sign-in.html")
	if err != nil {
		return err
	}
	purchase, err := registerBilling(mux, service, bills, limiter)
	if err != nil {
		return err
	}
	lifecycle, err := registerAccountPages(mux, service, accounts, links)
	if err != nil {
		return err
	}
	p := signInPages{service: service, template: t, billing: purchase, lifecycle: lifecycle}
	mux.HandleFunc("GET "+activatePath, api.LimitSignIn(service, auth.ActivationRate, p.activate, p.rejectActivation))
	mux.HandleFunc(
		"POST "+activatePath, api.LimitSignIn(service, auth.ActivationRate, p.continueActivation, p.rejectActivation),
	)
	mux.HandleFunc(
		"GET /v1/auth/callback/{provider}",
		api.LimitSignIn(service, auth.ActivationRate, p.callback, p.rejectActivation),
	)
	mux.HandleFunc(
		"POST /v1/auth/callback/apple",
		api.LimitSignIn(service, auth.ActivationRate, p.appleCallback, p.rejectActivation),
	)
	authorize := api.LimitSignIn(service, auth.BrowserAuthorizeRate, p.browserAuthorize, p.rejectBrowserAuthorize)
	mux.HandleFunc("GET "+authorizePath, authorize)
	mux.HandleFunc("POST "+authorizePath, authorize)
	assets, err := publicAssets(assetFiles(pages, "assets"))
	if err != nil {
		return err
	}
	logos, err := publicAssets(assetFiles(brand.CloudAssets, "public"))
	if err != nil {
		return err
	}
	mux.Handle("GET /auth-assets/", http.StripPrefix("/auth-assets/", assets))
	mux.Handle("GET /brand/", logos)
	return nil
}

func (p signInPages) rejectActivation(w http.ResponseWriter, r *http.Request, err error) {
	p.render(w, r, signInPage{Title: signInTitle, EnterCode: true}, err)
}

func publicAssets(files fs.FS) (http.Handler, error) {
	tags := map[string]string{}
	if err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		tags[name] = fmt.Sprintf(`"%x"`, sha256.Sum256(data))
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read public cloud assets: %w", err)
	}
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tag, ok := tags[strings.TrimPrefix(r.URL.Path, "/")]; ok {
			w.Header().Set("ETag", tag)
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		server.ServeHTTP(w, r)
	}), nil
}

func assetFiles(source fs.FS, path string) fs.FS {
	assets, err := fs.Sub(source, path)
	if err != nil {
		panic("invariant: invalid embedded cloud asset directory")
	}
	return assets
}

type signInPage struct {
	Locale                                         uilocale.Locale
	UnverifiedProvider                             string
	Title, Description, Status, ErrorCode          string
	Code, Installation, Platform, Location         string
	AccountEmail, SiteKey, Action, TurnstileAction string
	Providers                                      []providerButton
	Browser                                        auth.BrowserRequest
	Fresh, EnterCode, SignedIn, CodeUsed           bool
	RecoveryURL, RetryURL                          string
}

type providerButton struct{ ID, Name string }

// providerButtons lists the sign-in providers. Apple appears only when it is configured (Decision D2).
// providerButtons returns the button of the selected provider, or all buttons. Apple shows only while
// the cloud has Sign in with Apple configured, also when a link selects it.
func providerButtons(selected string, apple bool) []providerButton {
	google := providerButton{auth.Google, "Google"}
	github := providerButton{auth.GitHub, "GitHub"}
	appleButton := providerButton{auth.Apple, "Apple"}
	switch selected {
	case auth.Google:
		return []providerButton{google}
	case auth.GitHub:
		return []providerButton{github}
	case auth.Apple:
		if apple {
			return []providerButton{appleButton}
		}
	}
	if apple {
		return []providerButton{google, github, appleButton}
	}
	return []providerButton{google, github}
}

// bindAppleCallback sets the cookie that Apple's cross-site form_post callback carries back.
// SameSite=None is required because Apple posts from its own origin. The value is the same
// browser secret that binds the OAuth attempt.
func bindAppleCallback(w http.ResponseWriter, provider, value string) {
	if provider != auth.Apple || value == "" {
		return
	}
	const appleCallbackTTL = 15 * time.Minute
	// #nosec G124 -- Apple posts the callback from its own origin, so the cookie needs SameSite=None.
	http.SetCookie(w, &http.Cookie{
		Name: appleCallbackCookie, Value: value, Path: "/", MaxAge: int(appleCallbackTTL.Seconds()),
		Secure: true, HttpOnly: true, SameSite: http.SameSiteNoneMode,
	})
}

func setPageHeaders(w http.ResponseWriter, formOrigins ...string) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	formAction := "'self' https://accounts.google.com https://github.com https://appleid.apple.com"
	if len(formOrigins) > 0 {
		formAction += " " + strings.Join(formOrigins, " ")
	}
	h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; "+
		"script-src 'self' https://challenges.cloudflare.com; frame-src https://challenges.cloudflare.com; "+
		"style-src 'self'; img-src 'self'; form-action "+formAction)
}

func (p signInPages) render(w http.ResponseWriter, r *http.Request, page signInPage, err error) {
	page.Locale = pageLocale(w, r)
	if page.Title != "" {
		page.Title = page.Locale.Text(page.Title)
	}
	if page.UnverifiedProvider != "" {
		page.Description = page.Locale.Format(
			"native_cloud_verify_email",
			map[string]string{"provider": page.UnverifiedProvider},
		)
	}
	formOrigins := p.service.OAuthFormOrigins()
	if page.Browser.Hostname != "" {
		formOrigins = append(formOrigins, "https://"+page.Browser.Hostname)
	}
	setPageHeaders(w, formOrigins...)
	status := http.StatusOK
	switch f, ok := errors.AsType[*auth.Failure](err); {
	case ok:
		status, page.ErrorCode = f.Status, f.Code
		if page.Title == "" {
			page.Title = signInFailure(page.Locale, f)
		} else {
			page.Status = signInFailure(page.Locale, f)
		}
		if f.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(f.RetryAfter))
			minutes := (f.RetryAfter + 59) / 60
			page.Status = retryMessage(page.Locale, "native_cloud_retry_minute", minutes)
		}
	case err != nil:
		logPageFailure(r, err)
		status, page.ErrorCode = http.StatusServiceUnavailable, api.CodeUnavailable
		page.Title = page.Locale.Text("native_cloud_unavailable")
		w.Header().Set("Retry-After", "1")
	}
	var body bytes.Buffer
	if err := p.template.Execute(&body, page); err != nil {
		http.Error(w, page.Locale.Text("native_cloud_unavailable"), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(body.Bytes()); err != nil {
		slog.Debug("Cloud sign-in response interrupted", "status", status)
	}
}

// logPageFailure records the cause of a page that only says that the service is unavailable.
func logPageFailure(r *http.Request, err error) {
	slog.WarnContext(r.Context(), "Cloud page request failed", "route", r.Pattern, "cause", observe.ErrorClass(err))
}

func readCookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil || !auth.ValidSecret(c.Value) {
		return ""
	}
	return c.Value
}

func setCookie(w http.ResponseWriter, name, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: int(ttl.Seconds()),
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

func activationBrowser(w http.ResponseWriter, r *http.Request) string {
	const browserTTL = 15 * time.Minute
	value := readCookie(r, activationCookie)
	if value == "" {
		value = auth.Secret()
	}
	setCookie(w, activationCookie, value, browserTTL)
	return value
}

func parseForm(w http.ResponseWriter, r *http.Request) bool {
	const formLimit = 12 << 10
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	return r.ParseForm() == nil && strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded")
}
