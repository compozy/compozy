package computers

import (
	"errors"
	"maps"
	"net/http"
	"strings"
)

// bridgedContentSecurityPolicy matches the policy that core puts on raw project files, which this package
// may not import. A document from another computer gets no script and an opaque origin.
const bridgedContentSecurityPolicy = "sandbox; default-src 'none'; style-src 'unsafe-inline'"

// originHeaders act on the page or on the origin that receives them, not on the response body.
var originHeaders = []string{"Clear-Site-Data", "Location", "Refresh", "Service-Worker-Allowed", "Set-Cookie"}

// isolateResponse prepares a response of another computer for the local origin. The browser puts every
// /c/ response in the origin of this daemon, so a remote document must not run or act as a local one.
// Images, media, downloads, JSON, and event streams do not use these headers and work as before.
func isolateResponse(response *http.Response) (*http.Response, error) {
	for _, header := range localHeaders {
		response.Header.Del(header)
		response.Trailer.Del(header)
	}
	for _, header := range originHeaders {
		response.Header.Del(header)
	}
	maps.DeleteFunc(response.Header, func(name string, _ []string) bool {
		return strings.HasPrefix(name, "Access-Control-")
	})
	if response.StatusCode == http.StatusSwitchingProtocols {
		return response, nil
	}
	if response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest &&
		response.StatusCode != http.StatusNotModified {
		// The remote API never redirects. A client that followed one would send its request to the local daemon.
		return nil, errors.Join(ErrRequestFailed, response.Body.Close())
	}
	response.Header.Set("Content-Security-Policy", bridgedContentSecurityPolicy)
	response.Header.Set("Cross-Origin-Resource-Policy", "same-origin")
	response.Header.Set("X-Content-Type-Options", "nosniff")
	return response, nil
}
