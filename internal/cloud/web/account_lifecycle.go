// SPDX-License-Identifier: FSL-1.1-MIT

package web

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/cloud/control"
	"github.com/compozy/compozy/internal/cloud/email"
	"github.com/compozy/compozy/internal/uilocale"
)

const (
	signInNoticePath   = "/account/sign-ins/"
	signInNoticeCookie = "__Host-compozy_notice"
	accountPageTimeout = 5 * time.Second
)

type accountPages struct {
	auth     *auth.Service
	accounts *control.Service
	links    *email.UnsubscribeLinks
	view     *template.Template
	csrf     *http.CrossOriginProtection
}

type accountPage struct {
	Locale                             uilocale.Locale
	Title, Description, Action, Button string
	ErrorCode                          string
	Notice                             bool
}

func registerAccountPages(
	mux *http.ServeMux, authService *auth.Service, service *control.Service, links *email.UnsubscribeLinks,
) (accountPages, error) {
	view, err := template.ParseFS(pages, "account-lifecycle.html")
	if err != nil {
		return accountPages{}, err
	}
	p := accountPages{
		auth:     authService,
		accounts: service,
		links:    links,
		view:     view,
		csrf:     http.NewCrossOriginProtection(),
	}
	mux.HandleFunc("GET "+email.UnsubscribePath, p.unsubscribe)
	mux.HandleFunc("POST "+email.UnsubscribePath, p.unsubscribe)
	mux.HandleFunc("GET "+signInNoticePath+"{event_id}", p.signInNotice)
	mux.HandleFunc("POST "+signInNoticePath+"{event_id}", p.signInNotice)
	return p, nil
}

func (p accountPages) unsubscribe(w http.ResponseWriter, r *http.Request) {
	locale := uilocale.FromRequest(r)
	token := r.URL.Query().Get("t")
	id, ok := p.links.AccountID(token)
	if !ok {
		p.render(w, r, accountPage{Title: locale.Text("native_cloud_unsubscribe_invalid")}, http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		p.render(w, r, accountPage{
			Title: locale.Text("native_cloud_unsubscribe_question"), Button: locale.Text("native_cloud_unsubscribe"),
			Action: email.UnsubscribePath + "?" + url.Values{"t": {token}}.Encode(),
		}, http.StatusOK)
		return
	}
	if !parseUnsubscribeForm(w, r) {
		p.render(w, r, accountPage{Title: locale.Text("native_cloud_unsubscribe_request")}, http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), accountPageTimeout)
	defer cancel()
	if err := p.accounts.Unsubscribe(ctx, id); err != nil {
		p.fail(w, r, err)
		return
	}
	p.render(w, r, accountPage{Title: locale.Text("native_cloud_unsubscribed")}, http.StatusOK)
}

func parseUnsubscribeForm(w http.ResponseWriter, r *http.Request) bool {
	const formLimit = 4 << 10
	const field = "List-Unsubscribe"
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	var values []string
	switch mediaType {
	case "application/x-www-form-urlencoded":
		if err := r.ParseForm(); err != nil {
			return false
		}
		values = r.PostForm[field]
	case "multipart/form-data":
		reader, err := r.MultipartReader()
		if err != nil {
			return false
		}
		form, err := reader.ReadForm(formLimit)
		if err != nil || form.RemoveAll() != nil {
			return false
		}
		values = form.Value[field]
	default:
		return false
	}
	return len(values) == 1 && values[0] == "One-Click"
}

func (p accountPages) signInNotice(w http.ResponseWriter, r *http.Request) {
	locale := uilocale.FromRequest(r)
	id, err := strconv.ParseInt(r.PathValue("event_id"), 10, 64)
	if err != nil || id <= 0 || r.Method == http.MethodHead {
		p.fail(w, r, auth.ErrSignInNotice)
		return
	}
	if r.Method == http.MethodPost && p.csrf.Check(r) != nil {
		p.fail(w, r, auth.ErrInvalidRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), accountPageTimeout)
	defer cancel()
	token := readCookie(r, signInNoticeCookie)
	accountID, notice, err := p.auth.SignInNotice(ctx, token, id)
	if errors.Is(err, auth.ErrWebSession) && r.Method == http.MethodGet {
		p.beginNoticeOAuth(ctx, w, r, id)
		return
	}
	if err != nil {
		p.fail(w, r, err)
		return
	}
	if r.Method == http.MethodPost {
		if err := p.accounts.RevokeSignInNotice(ctx, p.auth, token, accountID, id); err != nil {
			p.fail(w, r, err)
			return
		}
		p.render(
			w,
			r,
			accountPage{Title: locale.Format("native_cloud_device_removed", map[string]string{"device": notice.Name})},
			http.StatusOK,
		)
		return
	}
	if r.URL.Query().Get("confirmed") == "1" {
		p.render(
			w,
			r,
			accountPage{
				Title:       locale.Text("native_cloud_login_confirmed"),
				Description: locale.Text("native_cloud_can_close"),
			},
			http.StatusOK,
		)
		return
	}
	layout := "Jan 2, 15:04 UTC"
	if locale == uilocale.Portuguese {
		layout = "02/01, 15:04 UTC"
	}
	details := notice.At.UTC().Format(layout)
	if notice.Location != "" {
		details = notice.Location + " · " + details
	}
	p.render(w, r, accountPage{
		Title: locale.Format(
			"native_cloud_new_login",
			map[string]string{"device": notice.Name},
		),
		Description: details,
		Action:      noticePath(id),
		Button:      locale.Text("native_cloud_revoke"),
		Notice:      true,
	}, http.StatusOK)
}

func (p accountPages) beginNoticeOAuth(ctx context.Context, w http.ResponseWriter, r *http.Request, eventID int64) {
	browser := activationBrowser(w, r)
	next, err := p.auth.BeginSignInNoticeOAuth(ctx, eventID, browser)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	setPageHeaders(w)
	// #nosec G710 -- The OAuth service uses the configured provider origin.
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (p signInPages) afterNoticeOAuth(w http.ResponseWriter, r *http.Request, result auth.CallbackResult, err error) {
	if err != nil {
		p.lifecycle.fail(w, r, err)
		return
	}
	setCookie(w, signInNoticeCookie, result.WebSession, auth.NoticeSessionTTL)
	setPageHeaders(w)
	// #nosec G710 -- A fixed relative path followed by a formatted numeric ID.
	http.Redirect(w, r, noticePath(result.NoticeEventID), http.StatusSeeOther)
}

func noticePath(id int64) string {
	return signInNoticePath + strconv.FormatInt(id, 10)
}

func (p accountPages) fail(w http.ResponseWriter, r *http.Request, err error) {
	locale := uilocale.FromRequest(r)
	switch {
	case errors.Is(err, auth.ErrWebSession):
		p.render(w, r, accountPage{Title: locale.Text("native_cloud_remove_login")}, http.StatusUnauthorized)
	default:
		if f, ok := errors.AsType[*auth.Failure](err); ok {
			p.render(w, r, accountPage{
				Title: signInFailure(locale, f), Description: locale.Text("native_cloud_sign_in_notice_help"),
				ErrorCode: f.Code,
			}, f.Status)
			return
		}
		if f, ok := errors.AsType[*control.Error](err); ok {
			p.render(
				w,
				r,
				accountPage{Title: cloudFailure(locale, "control", f.Code, f.Message), ErrorCode: f.Code},
				f.Status,
			)
			return
		}
		logPageFailure(r, err)
		w.Header().Set("Retry-After", "1")
		p.render(w, r, accountPage{Title: locale.Text("native_cloud_unavailable")}, http.StatusServiceUnavailable)
	}
}

func (p accountPages) render(w http.ResponseWriter, r *http.Request, page accountPage, status int) {
	page.Locale = pageLocale(w, r)
	setPageHeaders(w)
	var body bytes.Buffer
	if err := p.view.Execute(&body, page); err != nil {
		http.Error(w, page.Locale.Text("native_cloud_unavailable"), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(body.Bytes()); err != nil {
		slog.Debug("Cloud account page response interrupted", "status", status)
	}
}
