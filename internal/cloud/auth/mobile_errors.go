// SPDX-License-Identifier: FSL-1.1-MIT

package auth

import "net/http"

var (
	errInvalidGrant = failure(http.StatusBadRequest, "invalid_grant",
		"This sign-in code is used, expired, or wrong. Sign in again.")
	errInvalidRedirectURI = failure(http.StatusBadRequest, "invalid_redirect_uri",
		"This app redirect address is not allowed.")
	errAppleTokenInvalid = failure(http.StatusUnauthorized, "apple_token_invalid",
		"Sign in with Apple failed. Try again.")
	errFreshAuthRequired = failure(http.StatusForbidden, "fresh_auth_required", "Sign in again to continue.")
	errEmailCodeInvalid  = failure(http.StatusForbidden, "fresh_auth_required", "That code is wrong or expired.")
	errReauthMismatch    = failure(http.StatusForbidden, "reauth_account_mismatch",
		"Sign in with the account on this phone.")
	errMobileOnly = failure(http.StatusForbidden, "operation_not_allowed_for_device_kind",
		"Only a phone can use this operation.")
)
