// Package cookiesite owns the rule that maps a cookie domain to its site.
package cookiesite

import (
	"net/netip"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Of returns the registrable domain of a host or a cookie domain, with or without the first dot.
// An IP address, a single label and a public suffix are their own site.
func Of(host string) string {
	host = strings.ToLower(strings.TrimPrefix(host, "."))
	if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return host
	}
	site, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return host
	}
	return site
}
