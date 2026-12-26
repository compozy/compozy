// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/uilocale"
)

const (
	CodeUnavailable = "cloud_unavailable"
	contentType     = "Content-Type"
	cacheControl    = "Cache-Control"
	jsonType        = "application/json"
	noStore         = "no-store"
)

type EndpointStore interface {
	Ping(context.Context) error
	GatePolicy(context.Context) (remoteproto.GatePolicy, error)
}

type Router struct {
	currentKeys      func(context.Context) (remoteproto.JWKS, error)
	probeKeys        func(context.Context) error
	revision         string
	instance         string
	deployedAt       string
	metrics          *observe.Metrics
	reporter         *observe.Sentry
	mux              *http.ServeMux
	store            EndpointStore
	keys             *SigningKeys
	ready            func() bool
	draining         func() bool
	now              func() time.Time
	probe            readiness
	mobileMinVersion *semver.Version
}

var _ http.Handler = (*Router)(nil)

func NewRouter(
	db EndpointStore, keys *SigningKeys, ready, draining func() bool, now func() time.Time,
) *Router {
	r := &Router{mux: http.NewServeMux(), store: db, keys: keys, ready: ready, draining: draining, now: now}
	r.mux.HandleFunc("GET /healthz", r.health)
	r.mux.HandleFunc("GET /v1/jwks", r.jwks)
	r.mux.HandleFunc("GET /.well-known/jwks.json", r.jwks)
	r.mux.HandleFunc("GET /v1/gate-policy", r.gatePolicy)
	r.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusNotFound, "not_found", "Route not found.")
	})
	return r
}

func (r *Router) SetDeployment(revision, instance, deployedAt string) {
	r.revision, r.instance, r.deployedAt = revision, instance, deployedAt
}

// SetMobileMinVersion sets the compatibility policy for app enrollment and computer access.
func (r *Router) SetMobileMinVersion(version *semver.Version) { r.mobileMinVersion = version }

// Keep account recovery, sign-out and provider callbacks available. The version is not a credential.
func (r *Router) updateRequired(req *http.Request) bool {
	if r.mobileMinVersion == nil {
		return false
	}
	platform := req.Header.Get("X-Compozy-Platform")
	if platform != remoteproto.MobilePlatformAndroid && platform != remoteproto.MobilePlatformIOS {
		return false
	}
	path := req.URL.Path
	enrollment := req.Method == http.MethodPost && (path == "/v1/mobile/token" || path == "/v1/mobile/sign-in/apple") &&
		req.Header.Get(remoteproto.MobilePurposeHeader) != remoteproto.MobilePurposeReauth
	list := req.Method == http.MethodGet && path == "/v1/computers"
	grant := req.Method == http.MethodPost && strings.HasPrefix(path, "/v1/computers/") &&
		strings.HasSuffix(path, "/grants")
	if !enrollment && !list && !grant {
		return false
	}
	version, err := semver.StrictNewVersion(req.Header.Get("X-Compozy-Version"))
	return err != nil || version.LessThan(r.mobileMinVersion)
}

func (r *Router) Routes() *http.ServeMux {
	return r.mux
}

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if r.instance != "" {
		w.Header().Set("X-Compozy-Cloud-Instance", r.instance)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set(cacheControl, noStore)
	if r.draining() {
		writeDrainResponse(w, req)
		return
	}
	observed := &observedResponse{ResponseWriter: w, router: r, request: req, started: time.Now()}
	defer observed.finish()
	if rejectAccountTokenOutsideExchange(req) {
		WriteAuthError(observed, auth.AccountTokenRouteError())
		return
	}
	if r.updateRequired(req) {
		WriteError(
			observed,
			http.StatusUpgradeRequired,
			remoteproto.AppUpdateRequired,
			"Update the CompozyOS phone app to continue.",
		)
		return
	}
	r.mux.ServeHTTP(observed, req)
}

// UseSigningKeySource sets the key reader of the requests and the key check of the readiness route.
func (r *Router) UseSigningKeySource(
	source func(context.Context) (remoteproto.JWKS, error), probe func(context.Context) error,
) {
	r.currentKeys, r.probeKeys = source, probe
}

func (r *Router) jwks(w http.ResponseWriter, request *http.Request) {
	ctx, cancel := context.WithTimeout(request.Context(), 2*time.Second)
	defer cancel()
	keys, err := r.signingKeys(ctx)
	if err != nil {
		writeUnavailable(w)
		return
	}
	w.Header().Set(cacheControl, noStore)
	WriteJSON(w, http.StatusOK, keys)
}

func (r *Router) signingKeys(ctx context.Context) (remoteproto.JWKS, error) {
	if r.currentKeys == nil {
		return r.keys.JWKS(), nil
	}
	return r.currentKeys(ctx)
}

func (r *Router) gatePolicy(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
	defer cancel()
	policy, err := r.store.GatePolicy(ctx)
	if err != nil {
		writeUnavailable(w)
		return
	}
	policy.IssuedAt = r.now().Unix()
	token, err := r.keys.Signer().SignGatePolicy(policy)
	if err != nil {
		writeUnavailable(w)
		return
	}
	w.Header().Set(contentType, "application/jose")
	w.Header().Set(cacheControl, "public, max-age=0, s-maxage=60")
	if _, err := io.WriteString(w, token); err != nil {
		slog.Debug("Cloud gate policy response interrupted")
	}
}

type ErrorResponse struct {
	Error   string         `json:"error"`
	Code    string         `json:"code"`
	Reason  string         `json:"reason,omitempty"`
	Details map[string]any `json:"details,omitempty"`
	// Source names the Pro source of an already_pro billing refusal.
	Source string `json:"source,omitempty"`
}

func WriteJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value, jsontext.EscapeForHTML(true))
	if err != nil {
		slog.Error("Cloud response encoding failed")
		http.Error(w, "Internal server error.", http.StatusInternalServerError)
		return
	}
	w.Header().Set(contentType, jsonType)
	w.WriteHeader(status)
	// #nosec G705 -- The JSON encoder escapes HTML and the router sets nosniff.
	if _, err := w.Write(body); err != nil {
		slog.Debug("Cloud response interrupted", "status", status)
	}
}

func WriteError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set(cacheControl, noStore)
	WriteJSON(w, status, ErrorResponse{Code: code, Error: message})
}

func writeUnavailable(w http.ResponseWriter) {
	setRetryAfter(w, 1)
	WriteError(w, http.StatusServiceUnavailable, CodeUnavailable, "Compozy Cloud is temporarily unavailable.")
}

func setRetryAfter(w http.ResponseWriter, seconds int) {
	w.Header().Set("Retry-After", fmt.Sprint(seconds))
}

var unavailablePage = template.Must(template.New("unavailable").Parse(
	`<!doctype html><html lang="{{.Tag}}"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Text "native_cloud_unavailable"}}</title><main><h1>{{.Text "native_cloud_unavailable"}}</h1><a href="/activate">{{.Text "native_cloud_retry"}}</a></main></html>`,
),
)

func writeDrainResponse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Vary", "Accept, Accept-Language")
	if !prefersSignInHTML(r.Header.Values("Accept")) {
		writeUnavailable(w)
		return
	}
	setRetryAfter(w, 1)
	w.Header().Set(contentType, "text/html; charset=utf-8")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	w.WriteHeader(http.StatusServiceUnavailable)
	if err := unavailablePage.Execute(w, uilocale.FromRequest(r)); err != nil {
		slog.Debug("Cloud drain response interrupted")
	}
}
