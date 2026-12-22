// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"net/http"

	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/cloud/control"
	"github.com/compozy/compozy/internal/remoteproto"
)

// RegisterMobileRoutes registers the mobile app sign-in and re-authentication routes.
func RegisterMobileRoutes(
	mux *http.ServeMux, service *auth.Service, accounts *control.Service, limiter *AccountLimiter,
) {
	h := mobileRoutes{service: service, accounts: accounts}
	h.appleReauthHandler = RequireDevice(service, limiter, http.HandlerFunc(h.appleReauth))
	mux.HandleFunc("GET /v1/mobile/authorize", LimitSignIn(service, auth.ActivationRate, h.authorize, nil))
	mux.HandleFunc("POST /v1/mobile/token", LimitSignIn(service, auth.ActivationRate, h.token, nil))
	mux.Handle("POST /v1/mobile/reauth", RequireDevice(service, limiter, http.HandlerFunc(h.reauth)))
	mux.Handle("POST /v1/mobile/reauth/email-code", RequireDevice(service, limiter, http.HandlerFunc(h.emailCode)))
	mux.HandleFunc("POST /v1/mobile/sign-in/apple", h.appleSignIn)
}

type mobileRoutes struct {
	service            *auth.Service
	accounts           *control.Service
	appleReauthHandler http.Handler
}

func (h mobileRoutes) authorize(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	next, err := h.service.BeginMobileOAuth(r.Context(), auth.MobileAuthorizeRequest{
		Provider: query.Get("provider"), Purpose: query.Get("purpose"), RedirectURI: query.Get("redirect_uri"),
		CodeChallenge: query.Get("code_challenge"), ChallengeMethod: query.Get("code_challenge_method"),
		State: query.Get("state"),
	})
	if err != nil {
		WriteAuthError(w, err)
		return
	}
	w.Header().Set(cacheControl, noStore)
	w.Header().Set("Referrer-Policy", "no-referrer")
	// #nosec G710 -- the provider URL comes from configured endpoints with an encoded query.
	http.Redirect(w, r, next, http.StatusFound)
}

func (h mobileRoutes) token(w http.ResponseWriter, r *http.Request) {
	var input remoteproto.MobileTokenRequest
	if !decodeAuthRequest(w, r, &input) {
		return
	}
	enrollment, err := h.service.MobileToken(
		r.Context(), auth.RequestDeviceProof(r), input, h.service.RequestLocation(r.Header),
	)
	h.writeEnrollment(w, r, enrollment, err)
}

func (h mobileRoutes) writeEnrollment(
	w http.ResponseWriter, r *http.Request, enrollment auth.MobileEnrollment, err error,
) {
	if err != nil {
		writeAuthResult(w, nil, err)
		return
	}
	ctx, cancel := controlContext(r)
	defer cancel()
	account, err := h.accounts.MobileAccount(ctx, enrollment.AccountID)
	if err != nil {
		writeUnavailable(w)
		return
	}
	writeAuthResult(w, remoteproto.MobileTokenResponse{
		DeviceEnrollResponse: enrollment.DeviceEnrollResponse, ExpiresAt: enrollment.ExpiresAt, Account: account,
	}, nil)
}

func (h mobileRoutes) reauth(w http.ResponseWriter, r *http.Request) {
	principal, _ := DevicePrincipalFromContext(r.Context())
	var input remoteproto.MobileReauthRequest
	if !decodeAuthRequest(w, r, &input) {
		return
	}
	next, err := h.service.MobileReauth(r.Context(), principal, input)
	if err == nil && next != nil {
		w.Header().Set(cacheControl, noStore)
		WriteJSON(w, http.StatusAccepted, next)
		return
	}
	writeAuthResult(w, nil, err)
}

func (h mobileRoutes) emailCode(w http.ResponseWriter, r *http.Request) {
	principal, _ := DevicePrincipalFromContext(r.Context())
	var input remoteproto.MobileEmailCodeRequest
	if !decodeAuthRequest(w, r, &input) {
		return
	}
	writeAuthResult(w, nil, h.service.MobileReauthEmailCode(r.Context(), principal, input.Code))
}

// appleSignIn enrolls a device, or re-authenticates the calling device when the request has
// X-Compozy-Purpose: reauth.
func (h mobileRoutes) appleSignIn(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(remoteproto.MobilePurposeHeader) == remoteproto.MobilePurposeReauth {
		h.appleReauthHandler.ServeHTTP(w, r)
		return
	}
	if err := h.service.LimitSignIn(r, auth.ActivationRate); err != nil {
		WriteAuthError(w, err)
		return
	}
	var input remoteproto.AppleSignInRequest
	if !decodeAuthRequest(w, r, &input) {
		return
	}
	enrollment, err := h.service.AppleNativeSignIn(
		r.Context(), auth.RequestDeviceProof(r), input, h.service.RequestLocation(r.Header),
	)
	h.writeEnrollment(w, r, enrollment, err)
}

func (h mobileRoutes) appleReauth(w http.ResponseWriter, r *http.Request) {
	principal, _ := DevicePrincipalFromContext(r.Context())
	var input remoteproto.AppleSignInRequest
	if !decodeAuthRequest(w, r, &input) {
		return
	}
	writeAuthResult(w, nil, h.service.AppleNativeReauth(r.Context(), principal, input))
}
