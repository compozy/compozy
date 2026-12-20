// SPDX-License-Identifier: FSL-1.1-MIT

package web

import (
	"net/http"

	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/uilocale"
)

func pageLocale(w http.ResponseWriter, r *http.Request) uilocale.Locale {
	locale := uilocale.FromRequest(r)
	w.Header().Set("Content-Language", locale.Tag())
	return locale
}

func signInFailure(locale uilocale.Locale, failure *auth.Failure) string {
	code := failure.Code
	if code == "reauth_required" {
		switch failure.Reason {
		case "device_revoked", "account_deleted", "token_revoked":
			code = "reauth_" + failure.Reason
		case "account_suspended":
			code = failure.Reason
		}
	}
	return cloudFailure(locale, "", code, failure.Message)
}

func cloudFailure(locale uilocale.Locale, service, code, original string) string {
	if locale == uilocale.English || original == "" {
		return original
	}
	if (code == "invalid_request" || code == "unauthorized") && service != "" {
		code = service + "_" + code
	}
	return locale.TextOr("native_cloud_error_"+code, original)
}

func retryMessage(locale uilocale.Locale, key string, count int) string {
	if count != 1 {
		key += "s"
	}
	return locale.Format(key, map[string]string{"count": locale.Number(int64(count))})
}
