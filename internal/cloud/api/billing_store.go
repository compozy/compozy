// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"context"
	"io"
	"net/http"

	"github.com/compozy/compozy/internal/cloud/control"
)

// revenueCatBodyLimit bounds one RevenueCat webhook event.
const revenueCatBodyLimit = 1 << 20

// billingStorePurchaseIntent closes open Stripe checkouts and records a store purchase intent
// before the app opens the store sheet (Business Rule 11).
func (r *controlRoutes) billingStorePurchaseIntent(
	w http.ResponseWriter, req *http.Request, principal control.DevicePrincipal,
) {
	var input struct{}
	if _, ok := r.decode(w, req, &input, true); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), billingTimeout)
	defer cancel()
	result, err := r.config.Billing.StorePurchaseIntent(ctx, principal.AccountID, billingDevice(principal))
	if err != nil {
		r.billingError(w, req, err)
		return
	}
	w.Header().Set(cacheControl, noStore)
	WriteJSON(w, http.StatusOK, result)
}

// billingStoreSync reconciles the caller's store purchase and returns the account plan.
func (r *controlRoutes) billingStoreSync(w http.ResponseWriter, req *http.Request, principal control.DevicePrincipal) {
	var input struct{}
	if _, ok := r.decode(w, req, &input, true); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), billingTimeout)
	defer cancel()
	if err := r.config.Billing.StoreSync(ctx, principal.AccountID, billingDevice(principal)); err != nil {
		r.billingError(w, req, err)
		return
	}
	account, err := r.config.Service.Account(ctx, principal)
	r.respond(w, req, http.StatusOK, account, err)
}

// revenueCatWebhook applies one RevenueCat event. RevenueCat retries every answer other than 200.
func (r *controlRoutes) revenueCatWebhook(w http.ResponseWriter, req *http.Request) {
	w.Header().Set(cacheControl, noStore)
	ctx, cancel := context.WithTimeout(req.Context(), billingTimeout)
	defer cancel()
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, revenueCatBodyLimit))
	if err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "Invalid RevenueCat event.")
		return
	}
	if err := r.config.Billing.RevenueCatWebhook(ctx, req.Header.Get("Authorization"), body); err != nil {
		r.billingError(w, req, err)
		return
	}
	WriteJSON(w, http.StatusOK, struct{}{})
}
