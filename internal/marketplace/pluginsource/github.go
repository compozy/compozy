package pluginsource

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/githubauth"
	"github.com/compozy/compozy/internal/outboundpolicy"
	"github.com/compozy/compozy/internal/registry"
	"github.com/compozy/compozy/internal/registry/github"
	"github.com/compozy/compozy/internal/registry/gitsrc"
)

// fetchTimeout bounds the small requests that read a marketplace document. A repository archive has its own limits.
const fetchTimeout = 10 * time.Second

type GitHubSource struct {
	ref    string
	repo   string
	client *github.Client
}

var _ io.Closer = (*GitHubSource)(nil)

type GitHubOption func(*gitHubOptions)

type gitHubOptions struct {
	baseURL     string
	client      *http.Client
	credentials *githubauth.Resolver
	rateLimits  *githubauth.RateLimitGate
	now         func() time.Time
}

func WithGitHubBaseURL(baseURL string) GitHubOption {
	return func(options *gitHubOptions) { options.baseURL = baseURL }
}

func WithGitHubHTTPClient(client *http.Client) GitHubOption {
	return func(options *gitHubOptions) { options.client = client }
}

// WithGitHubNow injects the clock used for upstream quota deadlines.
func WithGitHubNow(now func() time.Time) GitHubOption {
	return func(options *gitHubOptions) { options.now = now }
}

func NewGitHubSource(ref string, options ...GitHubOption) (*GitHubSource, error) {
	normalized, err := NormalizeRef(ref)
	if err != nil {
		return nil, err
	}
	repo, ok := strings.CutPrefix(normalized, "github:")
	if !ok {
		return nil, ErrInvalidRef
	}
	configuration := gitHubOptions{}
	for _, option := range options {
		if option != nil {
			option(&configuration)
		}
	}
	client := http.Client{Timeout: fetchTimeout}
	if configuration.client != nil {
		client = *configuration.client
		client.Timeout = fetchTimeout
		client.Jar = nil
	}
	clientOptions := []github.Option{
		github.WithHTTPClient(&client),
		github.WithRateLimitGate(configuration.rateLimits),
		github.WithNow(configuration.now),
	}
	if configuration.credentials != nil {
		clientOptions = append(clientOptions, github.WithCredentials(configuration.credentials))
	}
	return &GitHubSource{
		ref: normalized, repo: repo,
		client: github.NewClient(configuration.baseURL, clientOptions...),
	}, nil
}

func (s *GitHubSource) Fetch(ctx context.Context) (Document, error) {
	if ctx == nil {
		return Document{}, errors.New("pluginsource: context is required")
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	commit, err := s.client.ResolveCommit(ctx, s.repo, "HEAD")
	if err != nil {
		return Document{}, remoteSourceError(err)
	}
	for _, path := range []string{rootDocumentPath, clientDocumentPath, codexDocumentPath} {
		raw, err := s.client.ReadFile(ctx, s.repo, commit, path, MaxDocumentBytes)
		if errors.Is(err, registry.ErrPackageNotFound) {
			continue
		}
		if errors.Is(err, github.ErrContentTooLarge) {
			return Document{}, ErrDocumentTooLarge
		}
		if err != nil {
			return Document{}, remoteSourceError(err)
		}
		document, err := DecodeDocument(raw)
		if err != nil {
			return Document{}, err
		}
		document.Path, document.SourceRef, document.ResolvedRef = path, s.ref, s.ref+"@"+commit
		return document, nil
	}
	return Document{}, missingMarketplaceDocument()
}

func (s *GitHubSource) Close() error {
	return s.client.Close()
}

type SourceError struct {
	Reason string
	Cause  error
}

var _ error = &SourceError{}

func (e *SourceError) Error() string {
	if limited, ok := errors.AsType[*githubauth.RateLimitError](e.Cause); ok {
		return fmt.Sprintf("%s: %s: %s", ErrSourceUnreachable, e.Reason, limited)
	}
	if errors.Is(e.Cause, outboundpolicy.ErrInsecureTransport) {
		return fmt.Sprintf("%s: %s: use HTTPS; HTTP is allowed only on 127.0.0.1, ::1, or localhost",
			ErrSourceUnreachable, e.Reason)
	}
	for _, known := range gitFailures {
		if e.Reason == known.reason {
			return fmt.Sprintf("%s: %s: %s", ErrSourceUnreachable, e.Reason, known.advice)
		}
	}
	return fmt.Sprintf("%s: %s", ErrSourceUnreachable, e.Reason)
}

func (e *SourceError) Unwrap() []error {
	return []error{ErrSourceUnreachable, e.Cause}
}

// remoteSourceError exposes a safe failure class while retaining the private cause for error inspection.
func remoteSourceError(err error) error {
	reason := "fetch_failed"
	if errors.Is(err, github.ErrRateLimited) {
		reason = "rate_limited"
	} else if response, ok := errors.AsType[*github.ResponseError](err); ok {
		reason = fmt.Sprintf("http_%d", response.StatusCode)
	} else if errors.Is(err, outboundpolicy.ErrBlockedDestination) || errors.Is(err, outboundpolicy.ErrInsecureTransport) {
		reason = "network_blocked"
	} else if failure, ok := errors.AsType[*net.DNSError](err); ok && failure != nil {
		reason = "dns_failed"
	} else if failure, ok := errors.AsType[*tls.CertificateVerificationError](err); ok && failure != nil {
		reason = "tls_failed"
	} else {
		for _, known := range gitFailures {
			if errors.Is(err, known.cause) {
				reason = known.reason
			}
		}
	}
	return &SourceError{Reason: reason, Cause: err}
}

// gitFailures are the failures of a Git repository that a person can correct. The web catalog translates each advice.
var gitFailures = []struct {
	cause  error
	reason string
	advice string
}{
	{gitsrc.ErrRepositoryNotFound, "repository_not_found", "the host does not have this repository"},
	{
		gitsrc.ErrAuthenticationRequired,
		"authentication_required",
		"the repository requires a sign-in or does not exist",
	},
	{gitsrc.ErrRefNotFound, "ref_not_found", "the repository does not have the requested branch, tag or commit"},
	{gitsrc.ErrHostUnreachable, "host_unreachable", "the repository host does not answer"},
}
