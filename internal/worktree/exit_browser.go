package worktree

import (
	"net/url"
	"strings"
)

const (
	httpsScheme = "https"
	httpScheme  = "http"
)

func browserCompareURL(remotes []string, base, head string, forge *ForgeCapabilities) string {
	if len(remotes) == 0 || strings.TrimSpace(head) == "" {
		return ""
	}
	if forge != nil && strings.TrimSpace(forge.CompareURLTemplate) != "" {
		candidate := strings.NewReplacer(
			"{base}", url.PathEscape(base),
			"{head}", url.PathEscape(head),
		).Replace(forge.CompareURLTemplate)
		sanitized, err := sanitizeForgeWebURL(candidate)
		if err != nil {
			return ""
		}
		return sanitized
	}
	remote, ok := parseRemoteWebURL(remotes[0])
	if !ok {
		return ""
	}
	root := strings.TrimRight(remote.String(), "/")
	basePath, headPath := url.PathEscape(base), url.PathEscape(head)
	switch strings.ToLower(remote.Hostname()) {
	case gitHubHost:
		return root + "/compare/" + basePath + "..." + headPath + "?expand=1"
	case gitLabHost:
		return root + "/-/compare/" + basePath + "..." + headPath
	case bitbucketHost:
		return root + "/branches/compare/" + headPath + ".." + basePath
	}
	return root
}

func sanitizeGitRemote(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || strings.HasPrefix(value, "git@") {
		return value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return value
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

// sanitizeForgeWebURL accepts only an absolute HTTP(S) URL and strips the
// credential-bearing URL parts that must never cross the worktree boundary.
func sanitizeForgeWebURL(raw string) (string, error) {
	parsed, err := url.ParseRequestURI(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || (parsed.Scheme != httpsScheme && parsed.Scheme != httpScheme) {
		return "", ErrForge
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func parseRemoteWebURL(raw string) (*url.URL, bool) {
	value := strings.TrimSpace(raw)
	if strings.Contains(value, "@") && !strings.Contains(value, "://") {
		value = normalizeSCPRemote(value)
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return nil, false
	}
	if parsed.Scheme == sshTransport || parsed.Scheme == "git" {
		parsed.Scheme = httpsScheme
		parsed.Host = parsed.Hostname()
		if strings.Contains(parsed.Host, ":") {
			parsed.Host = "[" + parsed.Host + "]"
		}
	}
	if parsed.Scheme != httpsScheme && parsed.Scheme != httpScheme {
		return nil, false
	}
	parsed.User = nil
	parsed.Path = strings.TrimSuffix(parsed.Path, ".git")
	parsed.RawQuery, parsed.Fragment = "", ""
	return parsed, true
}
