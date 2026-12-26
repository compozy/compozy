package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
)

var githubTemplatePaths = []string{
	".github/pull_request_template.md",
	".github/pull_request_template.txt",
	"pull_request_template.md",
	"pull_request_template.txt",
	"docs/pull_request_template.md",
	"docs/pull_request_template.txt",
}

const (
	githubProviderName    = "github"
	githubPullLookupPages = 10
	githubPullPageSize    = 100
	// The daemon reuses capabilities for ten minutes. Keep the matching target for one extra minute.
	defaultTargetCacheLifetime = 11 * time.Minute
)

const prStateMerged = "merged"
const prStateOpen = "open"

type Provider struct {
	credentials credentialResolver
	api         githubClient
	now         func() time.Time
	batchMu     sync.Mutex
	batches     map[pullBatchKey]*pullBatch
	batchWG     sync.WaitGroup
	// batchFlush, when set by tests, replaces the batch window so a batch flushes only on demand.
	batchFlush  <-chan struct{}
	batchCtx    context.Context
	batchCancel context.CancelFunc
	batchClosed bool
	// credentialFlight is the running native lookup. batchMu guards it.
	credentialFlight    *credentialFlight
	targets             map[string]repositoryTarget
	targetCacheLifetime time.Duration
}

type repositoryPayload struct {
	DefaultBranch string             `json:"default_branch"`
	FullName      string             `json:"full_name"`
	Fork          bool               `json:"fork"`
	Parent        *repositoryPayload `json:"parent"`
}

type pullPayload struct {
	Mergeable      *bool      `json:"mergeable"`
	MergeableState string     `json:"mergeable_state"`
	Title          string     `json:"title"`
	Number         int        `json:"number"`
	UpdatedAt      time.Time  `json:"updated_at"`
	HTMLURL        string     `json:"html_url"`
	State          string     `json:"state"`
	MergedAt       *time.Time `json:"merged_at"`
	Head           pullRef    `json:"head"`
	Base           pullRef    `json:"base"`
	Draft          *bool      `json:"draft"`
}

type pullRef struct {
	Repo *struct {
		FullName string `json:"full_name"`
	} `json:"repo"`
	Ref string `json:"ref"`
	SHA string `json:"sha"`
}

type providerOption func(*Provider)

func withTargetCacheLifetime(lifetime time.Duration) providerOption {
	return func(p *Provider) {
		p.targetCacheLifetime = max(defaultTargetCacheLifetime, lifetime)
	}
}

func newProvider(options ...providerOption) *Provider {
	p := &Provider{
		credentials: newCredentialResolver(), api: newGitHubClient(), now: time.Now,
		targetCacheLifetime: defaultTargetCacheLifetime,
	}
	for _, option := range options {
		option(p)
	}
	return p
}

func (p *Provider) Capabilities(
	ctx context.Context,
	request extensioncontract.ForgeCapabilitiesRequest,
) (extensioncontract.ForgeCapabilitiesResponse, error) {
	ctx = context.WithValue(ctx, forgeSourceKey{}, "forge/capabilities")
	repo, served := selectRepository(request.RemoteURLs)
	if !served {
		return extensioncontract.ForgeCapabilitiesResponse{
			Cause: extensioncontract.ForgeCauseUnsupportedRemote,
		}, nil
	}
	response := extensioncontract.ForgeCapabilitiesResponse{
		Served: true, Provider: githubProviderName, ServedRemote: repo.url,
		RequestNoun: "PR", OpenActionLabel: "Open PR", ViewActionLabel: "View PR",
		SupportsPRDiscovery: true,
		SupportsDraft:       true, CompareURLTemplate: repo.url + "/compare/{base}...{head}",
		TemplatePaths: append([]string(nil), githubTemplatePaths...),
	}
	credential, err := p.sharedCredential(ctx)
	if err != nil {
		return response, err
	}
	if credential.token == "" {
		response.Cause = extensioncontract.ForgeCauseCredentialAbsent
		return response, nil
	}
	response.CredentialSource = credential.source
	var repositoryDetails repositoryPayload
	if err := p.api.request(
		ctx, http.MethodGet, repositoryAPIPath(repo, ""), credential.token, nil, &repositoryDetails,
	); err != nil {
		if response.Cause = githubErrorCause(err); response.Cause != "" {
			if apiErr, ok := errors.AsType[*githubAPIError](err); ok {
				response.RetryAfter = apiErr.retryAfter
			}
			return response, nil
		}
		return response, err
	}
	response.Available = true
	target := p.rememberTarget(request.RemoteURLs, repo, &repositoryDetails)
	response.DefaultBranch = target.defaultBranch
	response.ServedRemote = target.base.url
	response.BaseRepository = target.base.owner + "/" + target.base.name
	response.HeadOwner = target.headOwner
	response.CompareURLTemplate = target.base.url + "/compare/{base}..." + target.head("{head}")
	return response, nil
}

func (p *Provider) Status(
	ctx context.Context,
	request extensioncontract.ForgeStatusRequest,
) (extensioncontract.ForgeStatusResponse, error) {
	ctx = context.WithValue(ctx, forgeSourceKey{}, "forge/status")
	target, ok := p.pullRequestTarget(request.RemoteURLs, request.Branch)
	repo := target.base
	request.Branch = target.head(request.Branch)
	if !ok {
		return extensioncontract.ForgeStatusResponse{Cause: extensioncontract.ForgeCauseUnsupportedRemote}, nil
	}
	credential, err := p.sharedCredential(ctx)
	if err != nil {
		return extensioncontract.ForgeStatusResponse{}, err
	}
	if credential.token == "" {
		return extensioncontract.ForgeStatusResponse{Cause: extensioncontract.ForgeCauseCredentialAbsent}, nil
	}

	if request.Base == "" && request.HeadSHA == "" {
		response, handled, err := p.tryGraphStatus(ctx, repo, request.Branch, credential.token)
		if handled {
			return response, err
		}
		return p.restDisplayStatus(ctx, repo, request.Branch, credential.token)
	}

	stateFilter := "all"
	if request.Base != "" || request.HeadSHA != "" {
		stateFilter = "open"
	}
	pulls, err := p.listPulls(ctx, repo, request.Branch, stateFilter, credential.token)
	if err != nil {
		if cause := githubErrorCause(err); cause != "" {
			response := extensioncontract.ForgeStatusResponse{Cause: cause}
			if apiErr, ok := errors.AsType[*githubAPIError](err); ok {
				response.RetryAfter = apiErr.retryAfter
			}
			return response, nil
		}
		return extensioncontract.ForgeStatusResponse{}, err
	}
	response := extensioncontract.ForgeStatusResponse{Provider: githubProviderName, FetchedAt: p.now().UTC()}
	if len(pulls) == 0 {
		return response, nil
	}
	pull := pulls[0]
	if request.Base != "" || request.HeadSHA != "" {
		var matchErr error
		pull, matchErr = exactPull(pulls, request.Branch, request.Base, request.HeadSHA, nil)
		if matchErr != nil {
			return extensioncontract.ForgeStatusResponse{}, matchErr
		}
	}
	state, merged := pull.State, pull.MergedAt != nil
	if merged {
		state = prStateMerged
	}
	response.PRNumber, response.PRState = &pull.Number, &state
	response.PRURL, response.Merged = pull.HTMLURL, &merged
	response.Head, response.Base = pull.Head.Ref, pull.Base.Ref
	response.HeadSHA, response.Draft = pull.Head.SHA, pull.Draft
	return response, nil
}

func (p *Provider) CreatePR(
	ctx context.Context,
	request extensioncontract.ForgePRCreateRequest,
) (extensioncontract.ForgePRCreateResponse, error) {
	ctx = context.WithValue(ctx, forgeSourceKey{}, "forge/pr_create")
	target, ok := p.pullRequestTarget(request.RemoteURLs, request.Head)
	repo := target.base
	request.Head = target.head(request.Head)
	if !ok {
		return extensioncontract.ForgePRCreateResponse{Cause: extensioncontract.ForgeCauseUnsupportedRemote}, nil
	}
	credential, err := p.sharedCredential(ctx)
	if err != nil {
		return extensioncontract.ForgePRCreateResponse{}, err
	}
	if credential.token == "" {
		return extensioncontract.ForgePRCreateResponse{Cause: extensioncontract.ForgeCauseCredentialAbsent}, nil
	}
	existing, err := p.listPulls(ctx, repo, request.Head, "open", credential.token)
	if err != nil {
		if cause := githubErrorCause(err); cause != "" {
			return extensioncontract.ForgePRCreateResponse{Cause: cause}, nil
		}
		return extensioncontract.ForgePRCreateResponse{}, err
	}
	if len(existing) > 0 {
		pull := existing[0]
		if request.HeadSHA != "" {
			pull, err = exactPull(existing, request.Head, request.Base, request.HeadSHA, &request.Draft)
			if err != nil {
				return extensioncontract.ForgePRCreateResponse{}, err
			}
		}
		if !validPullPayload(pull) {
			return extensioncontract.ForgePRCreateResponse{}, errors.New("github forge: invalid existing pull request")
		}
		return pullCreateResponse("opened_existing", pull), nil
	}
	var created pullPayload
	err = p.api.request(ctx, http.MethodPost, repositoryAPIPath(repo, "/pulls"), credential.token, map[string]any{
		"head": request.Head, "base": request.Base, "title": request.Title,
		"body": request.Body, "draft": request.Draft,
	}, &created)
	if err != nil {
		if cause := githubErrorCause(err); cause != "" {
			return extensioncontract.ForgePRCreateResponse{Cause: cause}, nil
		}
		return extensioncontract.ForgePRCreateResponse{}, err
	}
	if !validPullPayload(created) {
		return extensioncontract.ForgePRCreateResponse{}, errors.New("github forge: invalid created pull request")
	}
	if request.HeadSHA != "" {
		if _, err := exactPull(
			[]pullPayload{created},
			request.Head,
			request.Base,
			request.HeadSHA,
			&request.Draft,
		); err != nil {
			return extensioncontract.ForgePRCreateResponse{}, err
		}
	}
	return pullCreateResponse("created", created), nil
}

func (p *Provider) listPulls(
	ctx context.Context,
	repo repository,
	branch string,
	state string,
	token string,
) ([]pullPayload, error) {
	var pulls []pullPayload
	for page := 1; page <= githubPullLookupPages; page++ {
		path, err := url.Parse(pullListPath(repo, branch, state))
		if err != nil {
			return nil, err
		}
		query := path.Query()
		query.Set("page", strconv.Itoa(page))
		path.RawQuery = query.Encode()
		var batch []pullPayload
		if err := p.api.request(ctx, http.MethodGet, path.String(), token, nil, &batch); err != nil {
			return nil, err
		}
		pulls = append(pulls, batch...)
		if len(batch) < githubPullPageSize {
			return pulls, nil
		}
	}
	return nil, errors.New(
		"github forge: pull request lookup exceeds 1000 candidates; narrow the branch before retrying",
	)
}

func exactPull(pulls []pullPayload, head, base, headSHA string, draft *bool) (pullPayload, error) {
	head = pullHeadBranch(head)
	var match *pullPayload
	for i := range pulls {
		pull := &pulls[i]
		if pull.Head.Ref != head || (base != "" && pull.Base.Ref != base) ||
			(headSHA != "" && pull.Head.SHA != headSHA) ||
			(draft != nil && (pull.Draft == nil || *pull.Draft != *draft)) {
			continue
		}
		if match != nil {
			return pullPayload{}, errors.New("github forge: multiple pull requests match the delivery candidate")
		}
		match = pull
	}
	if match == nil {
		return pullPayload{}, errors.New("github forge: existing pull request does not match the delivery candidate")
	}
	return *match, nil
}

func pullCreateResponse(status string, pull pullPayload) extensioncontract.ForgePRCreateResponse {
	return extensioncontract.ForgePRCreateResponse{
		Status: status, Number: pull.Number, URL: pull.HTMLURL,
	}
}

func validPullPayload(pull pullPayload) bool {
	return pull.Number > 0 && strings.TrimSpace(pull.HTMLURL) != ""
}

func githubErrorCause(err error) string {
	if apiErr, ok := errors.AsType[*githubAPIError](err); ok {
		return apiErr.cause
	}
	return ""
}
