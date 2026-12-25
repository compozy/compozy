package worktree

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/execabs"
)

const (
	gitHubHost    = "github.com"
	gitLabHost    = "gitlab.com"
	bitbucketHost = "bitbucket.org"

	sshLookupTimeout = 2 * time.Second
	sshLookupTTL     = 10 * time.Minute
)

// forgeHost returns the web host of a known forge, or an empty string. A forge can have a second host for SSH
// through port 443.
func forgeHost(name string) string {
	switch strings.ToLower(name) {
	case gitHubHost, "ssh." + gitHubHost:
		return gitHubHost
	case gitLabHost, "altssh." + gitLabHost:
		return gitLabHost
	case bitbucketHost, "altssh." + bitbucketHost:
		return bitbucketHost
	}
	return ""
}

// sshHosts finds the forge behind an SSH host alias, for example github.com-work. Only a known forge replaces the
// host of a remote, because any other host name in the SSH configuration can be an address without a web page.
type sshHosts struct {
	mu      sync.Mutex
	aliases map[string]sshAlias
	lookup  func(ctx context.Context, alias string) (string, error)
}

type sshAlias struct {
	forge string
	until time.Time
}

func newSSHHosts() *sshHosts {
	return &sshHosts{aliases: make(map[string]sshAlias), lookup: lookupSSHHost}
}

// remote returns the address of the forge for an SSH remote with an alias, and each other remote as it is. Git
// itself must use the original remote, because the alias selects the SSH key.
func (h *sshHosts) remote(ctx context.Context, raw string) string {
	parsed, ok := parseSSHRemote(raw)
	if !ok {
		return raw
	}
	forge := h.forge(ctx, parsed.Hostname())
	if forge == "" || strings.EqualFold(forge, parsed.Host) {
		return raw
	}
	parsed.Host = forge
	return parsed.String()
}

func (h *sshHosts) remotes(ctx context.Context, raw []string) []string {
	result := make([]string, len(raw))
	for i, remote := range raw {
		result[i] = h.remote(ctx, remote)
	}
	return result
}

func (h *sshHosts) forge(ctx context.Context, host string) string {
	if forge := forgeHost(host); forge != "" {
		return forge
	}
	h.mu.Lock()
	cached, ok := h.aliases[host]
	h.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		return cached.forge
	}
	lookupCtx, cancel := context.WithTimeout(ctx, sshLookupTimeout)
	defer cancel()
	name, err := h.lookup(lookupCtx, host)
	if err != nil && lookupCtx.Err() != nil {
		return "" // A lookup that did not end says nothing about the alias.
	}
	forge := forgeHost(name)
	h.mu.Lock()
	h.aliases[host] = sshAlias{forge: forge, until: time.Now().Add(sshLookupTTL)}
	h.mu.Unlock()
	return forge
}

func lookupSSHHost(ctx context.Context, alias string) (string, error) {
	if strings.HasPrefix(alias, "-") {
		return "", errors.New("worktree: invalid SSH host")
	}
	// #nosec G204 -- fixed OpenSSH executable, and the alias comes after the end of the options.
	cmd := execabs.CommandContext(ctx, "ssh", "-G", "-o", "CanonicalizeHostname=no", "--", alias)
	// OpenSSH runs Match exec with -G too. A lookup must not run commands from the SSH configuration.
	cmd.Env = append(os.Environ(), "SHELL=/usr/bin/false")
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("worktree: read the SSH configuration: %w", err)
	}
	for line := range strings.Lines(string(output)) {
		if name, ok := strings.CutPrefix(line, "hostname "); ok {
			return strings.TrimSpace(name), nil
		}
	}
	return "", errors.New("worktree: the SSH configuration has no host name")
}

// parseSSHRemote reads an ssh:// address and the user@host:path form of Git.
func parseSSHRemote(raw string) (*url.URL, bool) {
	value := strings.TrimSpace(raw)
	if !strings.Contains(value, "://") {
		host, path, ok := strings.Cut(value, ":")
		// A drive letter, a slash before the colon and a transport helper are not SSH.
		if !ok || len(host) < 2 || path == "" || strings.ContainsAny(host, `/\`) || strings.HasPrefix(path, ":") {
			return nil, false
		}
		value = "ssh://" + host + "/" + strings.TrimPrefix(path, "/")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != sshTransport || parsed.Hostname() == "" {
		return nil, false
	}
	return parsed, true
}

// ForgeOrigin replaces the host of an SSH origin with the forge of the repository key. It gives a computer that
// does not know the alias of another computer an address that it can clone.
func ForgeOrigin(origin, repository string) string {
	parsed, ok := parseSSHRemote(origin)
	host, _, _ := strings.Cut(repository, "/")
	if !ok || forgeHost(host) != host {
		return origin
	}
	parsed.Host = host
	return parsed.String()
}

// OriginKey returns the repository key of an origin. An SSH host alias of a known forge gives the key of the forge.
func (s *Service) OriginKey(ctx context.Context, origin string) (string, error) {
	return NormalizeRepoKey(s.hosts.remote(ctx, origin))
}

// aliasForge gives the provider the forge address of each remote. The plan and the delivery journal keep the
// original remote, which is the push destination.
type aliasForge struct {
	ForgeProvider
	hosts *sshHosts
}

func (f aliasForge) Capabilities(ctx context.Context, remotes []string) (*ForgeCapabilities, error) {
	return f.ForgeProvider.Capabilities(ctx, f.hosts.remotes(ctx, remotes))
}

func (f aliasForge) Status(ctx context.Context, request ForgeStatusRequest) (*ForgeStatus, error) {
	request.RemoteURLs = f.hosts.remotes(ctx, request.RemoteURLs)
	return f.ForgeProvider.Status(ctx, request)
}

func (f aliasForge) CreatePR(ctx context.Context, request ForgePRRequest) (*ForgePRResult, error) {
	request.RemoteURLs = f.hosts.remotes(ctx, request.RemoteURLs)
	return f.ForgeProvider.CreatePR(ctx, request)
}
