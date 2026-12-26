package gitsrc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/outboundpolicy"
	"github.com/compozy/compozy/internal/registry"
)

const (
	sourceName         = "git"
	cloneTimeout       = 10 * time.Minute
	archiveContentType = "application/gzip"
)

type commandRunner func(context.Context, string, ...string) error
type gitVersionProbe func(context.Context, string) (string, error)

// Option configures a git registry client.
type Option func(*Client)

// Client downloads extension trees from public git repositories.
type Client struct {
	lookPath func(string) (string, error)
	run      commandRunner
	output   func(context.Context, string, ...string) (string, error)
	version  gitVersionProbe
	resolver outboundpolicy.Resolver

	maxUncompressedSize int64
	maxFileCount        int
	archiveTempDir      string
	checkoutTempDir     string
}

var _ registry.Source = (*Client)(nil)
var _ registry.VersionSource = (*Client)(nil)

// NewClient constructs a git registry source.
func NewClient(opts ...Option) *Client {
	client := &Client{
		lookPath: exec.LookPath,
		run:      runGitCommand,
		output:   runGitOutput,
		version:  probeGitVersion,
		resolver: net.DefaultResolver,

		maxUncompressedSize: registry.DefaultMaxDecompressedSize,
		maxFileCount:        registry.DefaultMaxFileCount,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(client)
		}
	}
	if client.lookPath == nil {
		client.lookPath = exec.LookPath
	}
	if client.run == nil {
		client.run = runGitCommand
	}
	if client.version == nil {
		client.version = probeGitVersion
	}
	if client.resolver == nil {
		client.resolver = net.DefaultResolver
	}
	if client.maxUncompressedSize <= 0 {
		client.maxUncompressedSize = registry.DefaultMaxDecompressedSize
	}
	if client.maxFileCount <= 0 {
		client.maxFileCount = registry.DefaultMaxFileCount
	}
	return client
}

// WithLookPath overrides executable discovery.
func WithLookPath(lookPath func(string) (string, error)) Option {
	return func(client *Client) {
		client.lookPath = lookPath
	}
}

// WithRunner overrides command execution.
func WithRunner(run commandRunner) Option {
	return func(client *Client) {
		client.run = run
	}
}

// WithMaxOutputBytes limits the size of each Git ref lookup. Nonpositive values select 16 MiB.
func WithMaxOutputBytes(limit int) Option {
	return func(client *Client) {
		if limit <= 0 {
			client.output = runGitOutput
			return
		}
		client.output = func(ctx context.Context, executable string, args ...string) (string, error) {
			return runGitOutputWithLimit(ctx, executable, limit, args...)
		}
	}
}

func withGitVersionProbe(probe gitVersionProbe) Option {
	return func(client *Client) {
		client.version = probe
	}
}

func withRepositoryResolver(resolver outboundpolicy.Resolver) Option {
	return func(client *Client) {
		client.resolver = resolver
	}
}

// Name returns the registry source identifier.
func (c *Client) Name() string {
	return sourceName
}

// Capabilities reports that arbitrary git repositories are not searchable.
func (c *Client) Capabilities() registry.SourceCaps {
	return registry.SourceCaps{Search: false}
}

// Search is not supported for arbitrary git repositories.
func (c *Client) Search(context.Context, string, registry.SearchOpts) ([]registry.Listing, error) {
	return nil, registry.ErrNotSupported
}

// Info projects repository metadata without making a network request.
func (c *Client) Info(_ context.Context, slug string) (*registry.Detail, error) {
	repository, err := parseRepositoryRef(slug)
	if err != nil {
		return nil, err
	}
	name := repositoryName(repository.raw)
	return &registry.Detail{
		Slug:       repository.raw,
		Name:       name,
		Source:     sourceName,
		Type:       registry.PackageTypeExtension,
		Repository: repository.raw,
	}, nil
}

// LatestVersion returns the semantic tag and its commit from the same remote listing.
func (c *Client) LatestVersion(ctx context.Context, slug string) (string, string, error) {
	repository, executable, addresses, err := c.repositoryTarget(ctx, slug)
	if err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, gitStallLimit)
	defer cancel()
	args := append(repositoryArgs(repository, addresses), "ls-remote", "--tags", "--", repository.raw)
	output, err := c.output(ctx, executable, args...)
	if err != nil {
		return "", "", fmt.Errorf("gitsrc: read release tags: %w", err)
	}
	var latest, commit string
	for line := range strings.SplitSeq(output, "\n") {
		hash, tag, ok := strings.Cut(line, "\trefs/tags/")
		if ok && registry.VersionIsNewer(latest, tag) {
			latest, commit = tag, hash
		}
	}
	if latest == "" {
		return "", "", nil
	}
	// Annotated tags have a second entry with the commit behind the tag object.
	peeled := "\trefs/tags/" + latest + "^{}"
	for line := range strings.SplitSeq(output, "\n") {
		if hash, ok := strings.CutSuffix(line, peeled); ok {
			commit = hash
			break
		}
	}
	if !registry.IsGitCommit(commit) {
		return "", "", errors.New("gitsrc: invalid release tag commit")
	}
	return latest, commit, nil
}

func (c *Client) repositoryTarget(ctx context.Context, slug string) (repositoryRef, string, []netip.Addr, error) {
	if ctx == nil {
		return repositoryRef{}, "", nil, errors.New("gitsrc: context is required")
	}
	repository, err := parseRepositoryRef(slug)
	if err != nil {
		return repositoryRef{}, "", nil, err
	}
	executable, err := c.lookPath("git")
	if err != nil {
		return repositoryRef{}, "", nil, newGitUnavailableError(err)
	}
	if err := c.requireSupportedGit(ctx, executable); err != nil {
		return repositoryRef{}, "", nil, err
	}
	addresses, err := resolveRepositoryAddresses(ctx, c.resolver, repository)
	return repository, executable, addresses, err
}

// Download shallow-clones a repository and returns its working tree as a gzip archive.
func (c *Client) Download(
	ctx context.Context,
	slug string,
	opts registry.DownloadOpts,
) (_ *registry.DownloadResult, err error) {
	var checkout *Checkout
	if opts.GitCommit != "" {
		if !registry.IsGitCommit(opts.GitCommit) {
			return nil, errors.New("gitsrc: invalid release tag commit")
		}
		checkout, err = c.Checkout(ctx, slug, opts.GitCommit)
	} else {
		checkout, err = c.cloneRepository(ctx, slug, strings.TrimSpace(opts.Version))
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, checkout.Close())
	}()

	maxSize := opts.MaxArchiveSize
	if maxSize <= 0 {
		maxSize = registry.DefaultMaxArchiveSize
	}
	archive, archiveSize, err := createRepositoryArchive(ctx, checkout.Path, archiveLimits{
		maxCompressedSize:   maxSize,
		maxUncompressedSize: c.maxUncompressedSize,
		maxFileCount:        c.maxFileCount,
		tempDir:             c.archiveTempDir,
	})
	if err != nil {
		return nil, err
	}
	if err := checkout.Close(); err != nil {
		return nil, errors.Join(err, archive.Close())
	}
	return &registry.DownloadResult{
		Reader:      archive,
		Slug:        checkout.Repository,
		Version:     strings.TrimSpace(opts.Version),
		ContentSize: archiveSize,
		ContentType: archiveContentType,
	}, nil
}

// Close has no retained resources.
func (c *Client) Close() error {
	return nil
}

func cloneArgs(repository repositoryRef, addresses []netip.Addr, ref string, checkoutDir string) []string {
	args := append(repositoryArgs(repository, addresses), "clone", gitProgressFlag, "--depth", "1", "--single-branch")
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	return append(args, "--", repository.raw, checkoutDir)
}

func repositoryArgs(repository repositoryRef, addresses []netip.Addr) []string {
	return []string{
		"-c", "protocol.allow=never",
		"-c", "protocol.https.allow=always",
		"-c", "http.followRedirects=false",
		"-c", "http.proxy=",
		"-c", "http.curloptResolve=",
		"-c", "http.curloptResolve=" + curlResolveValue(repository, addresses),
		"-c", "credential.helper=",
		"-c", "credential.interactive=false",
		"-c", "core.hooksPath=" + os.DevNull,
	}
}

func removeCloneDirectory(path string) error {
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("gitsrc: remove clone directory %q: %w", path, err)
	}
	return nil
}
