package procutil

import (
	"cmp"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// ProxyVariableWithheldEvent is the log event of a proxy variable that other programs do not receive.
const ProxyVariableWithheldEvent = "network.proxy_variable_withheld"

const (
	noProxyEnv      = "NO_PROXY"
	noProxyLowerEnv = "no_proxy"
	proxyBypassAll  = "*"
)

var (
	proxyAddressEnvKeys = []string{
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy",
	}
	// loopbackAddresses stay direct, because some clients also send local requests to the proxy.
	loopbackAddresses = []string{"localhost", "127.0.0.1", "::1"}

	withheldProxyWarnings sync.Map
)

// NetworkEnvKeys returns the CA trust and proxy variables that a program needs on a filtered network.
func NetworkEnvKeys() []string {
	return slices.Concat(CATrustEnvKeys(), proxyAddressEnvKeys, []string{noProxyEnv, noProxyLowerEnv})
}

// NetworkEnv returns the network variables that lookup finds and that another program can receive.
// A proxy address with a user name or a password stays out. One warning for each name reports it.
func NetworkEnv(lookup func(string) (string, bool)) map[string]string {
	env := make(map[string]string)
	for _, name := range NetworkEnvKeys() {
		// An empty SSL_CERT_FILE would make OpenSSL clients trust nothing.
		value, _ := lookup(name)
		if strings.TrimSpace(value) == "" {
			continue
		}
		if proxyHasCredentials(name, value) {
			warnWithheldProxy(name)
			continue
		}
		env[name] = value
	}
	return env
}

// ChildInheritsNetworkEnv checks one name without logging a warning or building the child's environment.
func ChildInheritsNetworkEnv(name, value string, explicit ...map[string]string) bool {
	return strings.TrimSpace(value) != "" && slices.Contains(NetworkEnvKeys(), name) &&
		!setsEnvName(explicit, name) && !proxyHasCredentials(name, value)
}

func proxyHasCredentials(name, value string) bool {
	// Each "@" separates a user name from the host, also in an address without a scheme.
	return slices.Contains(proxyAddressEnvKeys, name) && strings.Contains(value, "@")
}

// ChildNetworkEnv returns the network variables for a child process with an allowlisted environment.
// A variable that explicit sets stays out in each letter case, because programs differ in the case that
// they read first. With a proxy, the child reaches loopback addresses without it.
func ChildNetworkEnv(lookup func(string) (string, bool), explicit ...map[string]string) map[string]string {
	env := NetworkEnv(func(name string) (string, bool) {
		if setsEnvName(explicit, name) {
			return "", false
		}
		return lookup(name)
	})
	hasProxy := slices.ContainsFunc(proxyAddressEnvKeys, func(name string) bool { return env[name] != "" })
	if hasProxy && !setsEnvName(explicit, noProxyEnv) {
		upper, lower := env[noProxyEnv], env[noProxyLowerEnv]
		env[noProxyEnv] = withLoopback(cmp.Or(upper, lower))
		env[noProxyLowerEnv] = withLoopback(cmp.Or(lower, upper))
	}
	return env
}

func setsEnvName(explicit []map[string]string, name string) bool {
	for _, values := range explicit {
		for key := range values {
			if strings.EqualFold(strings.TrimSpace(key), name) {
				return true
			}
		}
	}
	return false
}

func withLoopback(list string) string {
	entries := strings.FieldsFunc(list, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	if slices.Contains(entries, proxyBypassAll) {
		return list
	}
	for _, address := range loopbackAddresses {
		if !slices.Contains(entries, address) {
			entries = append(entries, address)
		}
	}
	return strings.Join(entries, ",")
}

func warnWithheldProxy(name string) {
	if _, warned := withheldProxyWarnings.LoadOrStore(name, struct{}{}); warned {
		return
	}
	slog.Warn(ProxyVariableWithheldEvent,
		"variable", name, "reason", "the address contains a user name or a password")
}

// LookupIn reads variables from env, a list of NAME=value entries. The last entry of a name wins.
func LookupIn(env []string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		for _, entry := range slices.Backward(env) {
			key, value, found := strings.Cut(entry, "=")
			if found && key == name {
				return value, true
			}
		}
		return "", false
	}
}

func childNetworkEntries(env []string) []string {
	network := ChildNetworkEnv(LookupIn(env))
	entries := make([]string, 0, len(network))
	for _, name := range slices.Sorted(maps.Keys(network)) {
		entries = append(entries, name+"="+network[name])
	}
	return entries
}
