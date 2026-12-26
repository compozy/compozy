package extensionpkg

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	forgeStatusCreated     = "created"
	forgeCredentialBinding = "binding"
	forgePRStateOpen       = "open"
	forgePRStateClosed     = "closed"
	forgePRStateMerged     = "merged"
	forgeURLSchemeHTTP     = "http"
	forgeURLSchemeHTTPS    = "https"
)

type ForgeRuntime interface {
	ForgeCapabilities(context.Context, []string) (extensioncontract.ForgeCapabilitiesResponse, error)
	ForgeStatus(context.Context, extensioncontract.ForgeStatusRequest) (ForgeStatusResult, error)
	ForgeCreatePR(
		context.Context,
		worktree.ForgePRRequest,
	) (extensioncontract.ForgePRCreateResponse, error)
}

// ForgeStatusResult pairs the provider reply with the origin selected for this call.
// The extension cannot supply this evidence in its RPC response.
type ForgeStatusResult struct {
	extensioncontract.ForgeStatusResponse
	OriginCapabilities extensioncontract.ForgeCapabilitiesResponse `json:"-"`
}

type ForgeProviderError struct {
	RetryAfter  *time.Time
	cause       string
	unavailable bool
}

func (e *ForgeProviderError) Error() string {
	if e.unavailable {
		return fmt.Sprintf("extension: forge provider unavailable (%s)", e.cause)
	}
	return fmt.Sprintf("extension: forge provider failed (%s)", e.cause)
}

func (e *ForgeProviderError) Unwrap() error {
	if e.unavailable {
		return toolspkg.ErrToolUnavailable
	}
	return nil
}

func ForgeProviderErrorCause(err error) string {
	if failure, ok := errors.AsType[*ForgeProviderError](err); ok {
		return failure.cause
	}
	return ""
}

var _ ForgeRuntime = (*Manager)(nil)

func (m *Manager) ForgeCapabilities(
	ctx context.Context,
	remoteURLs []string,
) (extensioncontract.ForgeCapabilitiesResponse, error) {
	response, _, err := m.forgeCapabilities(ctx, remoteURLs, false)
	return response, err
}

// forgeCapabilities permits writes to reuse known capabilities during a read quota hold.
// A cache miss still obeys the hold because discovering capabilities is itself a read.
// The key identifies the remote set and provider generation that selected the response.
func (m *Manager) forgeCapabilities(
	ctx context.Context, remoteURLs []string, allowLimitedCached bool,
) (extensioncontract.ForgeCapabilitiesResponse, string, error) {
	remotes, err := normalizeForgeRemoteURLs(remoteURLs)
	if err != nil {
		return extensioncontract.ForgeCapabilitiesResponse{}, "", err
	}
	names, generation, err := m.forgeProviderNames(ctx)
	if err != nil {
		return extensioncontract.ForgeCapabilitiesResponse{}, "", err
	}
	key := forgeCapabilitiesKey(generation, remotes)
	release, err := m.forgeQuota.acquireCapabilities(ctx, key)
	if err != nil {
		return extensioncontract.ForgeCapabilitiesResponse{}, "", err
	}
	defer release()
	if cached, ok := m.forgeQuota.cachedCapabilities(key, m.now()); ok {
		// A limited winner falls through to the provider loop, which reports the limit, so callers such
		// as the exit plan do not offer forge actions the provider would refuse.
		if _, limited := m.forgeQuota.limitedUntil(cached.Winner, m.now()); allowLimitedCached || !limited {
			return cached, key, nil
		}
	}
	var providerErrors error
	for _, name := range names {
		if until, limited := m.forgeQuota.limitedUntil(name, m.now()); limited {
			providerErrors = errors.Join(providerErrors, forgeRateLimitedError(until))
			continue
		}
		process, resolvedName, processErr := m.extensionServiceProcess(
			ctx, name, extensionprotocol.ExtensionServiceMethodForgeCapabilities,
		)
		if processErr != nil {
			providerErrors = errors.Join(providerErrors, processErr)
			continue
		}
		var response extensioncontract.ForgeCapabilitiesResponse
		if callErr := process.Call(
			ctx,
			string(extensionprotocol.ExtensionServiceMethodForgeCapabilities),
			extensioncontract.ForgeCapabilitiesRequest{RemoteURLs: remotes},
			&response,
		); callErr != nil {
			providerErrors = errors.Join(
				providerErrors,
				fmt.Errorf("extension: forge capabilities via %q: %w", resolvedName, callErr),
			)
			continue
		}
		if !response.Served {
			continue
		}
		response.Winner = resolvedName
		response.TemplatePaths = slices.Clone(response.TemplatePaths)
		if err := validateForgeCapabilitiesResponse(response); err != nil {
			return response, "", err
		}
		switch {
		case response.Cause == extensioncontract.ForgeCauseRateLimited:
			response.RetryAfter = new(m.forgeQuota.limit(resolvedName, response.RetryAfter, m.now()))
		case response.Available:
			m.forgeQuota.storeCapabilities(key, response, m.now())
		}
		return response, key, nil
	}
	if providerErrors != nil {
		return extensioncontract.ForgeCapabilitiesResponse{}, "", providerErrors
	}
	unsupported := extensioncontract.ForgeCapabilitiesResponse{
		Cause: extensioncontract.ForgeCauseUnsupportedRemote,
	}
	m.forgeQuota.storeCapabilities(key, unsupported, m.now())
	return unsupported, key, nil
}

func (m *Manager) ForgeStatus(
	ctx context.Context,
	request extensioncontract.ForgeStatusRequest,
) (ForgeStatusResult, error) {
	remotes, err := normalizeForgeRemoteURLs(request.RemoteURLs)
	if err != nil {
		return ForgeStatusResult{}, err
	}
	request.RemoteURLs = remotes
	if strings.TrimSpace(request.Branch) == "" {
		return ForgeStatusResult{}, errors.New("extension: forge branch is required")
	}
	capabilities, key, err := m.forgeCapabilities(ctx, request.RemoteURLs, false)
	if err != nil {
		return ForgeStatusResult{}, err
	}
	if err := requireAvailableForgeProvider(capabilities); err != nil {
		return ForgeStatusResult{}, err
	}
	if until, limited := m.forgeQuota.limitedUntil(capabilities.Winner, m.now()); limited {
		return ForgeStatusResult{}, forgeRateLimitedError(until)
	}
	process, name, err := m.extensionServiceProcess(
		ctx, capabilities.Winner, extensionprotocol.ExtensionServiceMethodForgeStatus,
	)
	if err != nil {
		return ForgeStatusResult{}, err
	}
	origin := m.forgeQuota.statusOrigin(key, remotes, capabilities, m.now())
	target, err := forgePullTarget(capabilities, nil, remotes, request.Branch)
	if err != nil {
		return ForgeStatusResult{}, err
	}
	request.RemoteURLs, request.Branch = target.remotes, target.head
	var response extensioncontract.ForgeStatusResponse
	if err := process.Call(
		ctx,
		string(extensionprotocol.ExtensionServiceMethodForgeStatus),
		request,
		&response,
	); err != nil {
		return ForgeStatusResult{}, fmt.Errorf("extension: forge status via %q: %w", name, err)
	}
	if response.Provider == "" {
		response.Provider = name
	}
	if response.Cause != "" {
		if response.Cause == extensioncontract.ForgeCauseRateLimited {
			return ForgeStatusResult{}, forgeRateLimitedError(
				m.forgeQuota.limit(capabilities.Winner, response.RetryAfter, m.now()),
			)
		}
		failure := forgeProviderFailure(response.Cause)
		if typed, ok := errors.AsType[*ForgeProviderError](failure); ok {
			typed.RetryAfter = response.RetryAfter
		}
		return ForgeStatusResult{}, failure
	}
	if err := validateForgeStatusResponse(response); err != nil {
		return ForgeStatusResult{}, fmt.Errorf("extension: forge status via %q: %w", name, err)
	}
	if response.PRNumber != nil && !target.matches(*response.PRNumber, response.PRURL) {
		return ForgeStatusResult{}, errForgeTargetChanged
	}
	return ForgeStatusResult{ForgeStatusResponse: response, OriginCapabilities: origin}, nil
}

func (m *Manager) ForgeCreatePR(
	ctx context.Context,
	request worktree.ForgePRRequest,
) (extensioncontract.ForgePRCreateResponse, error) {
	remotes, err := normalizeForgeRemoteURLs(request.RemoteURLs)
	if err != nil {
		return extensioncontract.ForgePRCreateResponse{}, err
	}
	if strings.TrimSpace(request.Head) == "" || strings.TrimSpace(request.Base) == "" ||
		strings.TrimSpace(request.Title) == "" {
		return extensioncontract.ForgePRCreateResponse{}, errors.New(
			"extension: forge head, base, and title are required",
		)
	}
	capabilities, _, err := m.forgeCapabilities(ctx, remotes, true)
	if err != nil {
		return extensioncontract.ForgePRCreateResponse{}, err
	}
	if err := requireAvailableForgeProvider(capabilities); err != nil {
		return extensioncontract.ForgePRCreateResponse{}, err
	}
	target, err := forgePullTarget(capabilities, request.Selection, remotes, request.Head)
	if err != nil {
		return extensioncontract.ForgePRCreateResponse{}, err
	}
	process, name, err := m.extensionServiceProcess(
		ctx, capabilities.Winner, extensionprotocol.ExtensionServiceMethodForgePRCreate,
	)
	if err != nil {
		return extensioncontract.ForgePRCreateResponse{}, err
	}
	var response extensioncontract.ForgePRCreateResponse
	if err := process.Call(
		ctx,
		string(extensionprotocol.ExtensionServiceMethodForgePRCreate),
		extensioncontract.ForgePRCreateRequest{
			RemoteURLs: target.remotes, Head: target.head, HeadSHA: request.HeadSHA,
			Base: request.Base, Title: request.Title, Body: request.Body, Draft: request.Draft,
		},
		&response,
	); err != nil {
		return extensioncontract.ForgePRCreateResponse{}, fmt.Errorf(
			"extension: forge PR create via %q: %w", name, forgeCallError(err),
		)
	}
	if response.Cause != "" {
		return extensioncontract.ForgePRCreateResponse{}, forgeProviderFailure(response.Cause)
	}
	if response.Status != forgeStatusCreated && response.Status != "opened_existing" {
		return extensioncontract.ForgePRCreateResponse{}, fmt.Errorf(
			"extension: forge PR create via %q returned invalid status %q", name, response.Status,
		)
	}
	parsedURL, parseErr := url.ParseRequestURI(strings.TrimSpace(response.URL))
	if response.Number <= 0 || parseErr != nil || parsedURL.Host == "" || parsedURL.Scheme == "" {
		return extensioncontract.ForgePRCreateResponse{}, fmt.Errorf(
			"extension: forge PR create via %q returned an invalid pull request", name,
		)
	}
	if !target.matches(response.Number, response.URL) {
		return extensioncontract.ForgePRCreateResponse{}, errForgeTargetChanged
	}
	return response, nil
}

// forgeProviderNames lists enabled forge providers in selection order. The generation identifies
// that set, including each provider's start, so cached capabilities never outlive a restart.
func (m *Manager) forgeProviderNames(ctx context.Context) ([]string, string, error) {
	if ctx == nil {
		return nil, "", ErrContextRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if m == nil {
		return nil, "", ErrManagerRequired
	}
	m.mu.RLock()
	type candidate struct {
		name      string
		startedAt time.Time
	}
	candidates := make([]candidate, 0)
	for name, ext := range m.extensions {
		if ext == nil || !ext.active || ext.process == nil || ext.initialize == nil {
			continue
		}
		provides := ext.info.Capabilities.Provides
		if ext.manifest != nil && len(ext.manifest.Capabilities.Provides) > 0 {
			provides = ext.manifest.Capabilities.Provides
		}
		if slices.Contains(provides, extensionprotocol.CapabilityProvideForgeProvider) {
			candidates = append(candidates, candidate{name: name, startedAt: ext.lastStartedAt})
		}
	}
	m.mu.RUnlock()
	slices.SortFunc(candidates, func(left, right candidate) int {
		if order := left.startedAt.Compare(right.startedAt); order != 0 {
			return order
		}
		return strings.Compare(left.name, right.name)
	})
	names := make([]string, len(candidates))
	generations := make([]string, len(candidates))
	for index, candidate := range candidates {
		names[index] = candidate.name
		generations[index] = forgeProviderGeneration(candidate.name, candidate.startedAt)
	}
	if len(names) == 0 {
		return nil, "", &ForgeProviderError{cause: "provider_disabled", unavailable: true}
	}
	return names, strings.Join(generations, ","), nil
}

func normalizeForgeRemoteURLs(values []string) ([]string, error) {
	normalized := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}
	if len(normalized) == 0 {
		return nil, errors.New("extension: at least one forge remote URL is required")
	}
	return normalized, nil
}

func validateForgeCapabilitiesResponse(value extensioncontract.ForgeCapabilitiesResponse) error {
	if !value.Served {
		return nil
	}
	if strings.TrimSpace(value.Winner) == "" || strings.TrimSpace(value.Provider) == "" ||
		strings.TrimSpace(value.ServedRemote) == "" || strings.TrimSpace(value.RequestNoun) == "" ||
		strings.TrimSpace(value.OpenActionLabel) == "" || strings.TrimSpace(value.ViewActionLabel) == "" {
		return errors.New("extension: served forge capabilities are incomplete")
	}
	if value.Cause != "" && !validForgeProviderCause(value.Cause) {
		return fmt.Errorf("extension: forge capabilities returned invalid cause %q", value.Cause)
	}
	if value.Available && value.CredentialSource != forgeCredentialBinding && value.CredentialSource != "gh" {
		return errors.New("extension: available forge provider has invalid credential source")
	}
	return nil
}

func requireAvailableForgeProvider(value extensioncontract.ForgeCapabilitiesResponse) error {
	if value.Served && value.Available && value.Winner != "" {
		return nil
	}
	cause := strings.TrimSpace(value.Cause)
	if cause == "" {
		cause = extensioncontract.ForgeCauseUnsupportedRemote
	}
	failure := forgeProviderFailure(cause)
	if typed, ok := errors.AsType[*ForgeProviderError](
		failure,
	); ok &&
		cause == extensioncontract.ForgeCauseRateLimited {
		typed.RetryAfter = value.RetryAfter
	}
	return failure
}

func forgeProviderFailure(cause string) error {
	value := strings.TrimSpace(cause)
	if value == "" {
		value = extensioncontract.ForgeCauseUnsupportedRemote
	}
	if !validForgeProviderCause(value) {
		return fmt.Errorf("extension: forge provider returned invalid cause %q", value)
	}
	unavailable := value == extensioncontract.ForgeCauseUnsupportedRemote ||
		value == extensioncontract.ForgeCauseCredentialAbsent
	return &ForgeProviderError{cause: value, unavailable: unavailable}
}

func validForgeProviderCause(value string) bool {
	return slices.Contains(extensioncontract.ForgeProviderCauses(), strings.TrimSpace(value))
}

func validateForgeStatusResponse(value extensioncontract.ForgeStatusResponse) error {
	if err := validateForgeStatusFacts(value); err != nil {
		return err
	}
	if strings.TrimSpace(value.Provider) == "" || value.FetchedAt.IsZero() {
		return errors.New("provider and fetched_at are required")
	}
	if forgeStatusHasNoPR(value) {
		return nil
	}
	if !forgeStatusHasCompletePR(value) {
		return errors.New("pull request number, state, URL, and merged state must be returned together")
	}
	if !validForgePRState(*value.PRState) {
		return errors.New("invalid pull request state")
	}
	if !validForgePRURL(value.PRURL) {
		return errors.New("pull request URL must be an absolute credential-free HTTP(S) URL")
	}
	if (*value.PRState == forgePRStateMerged) != *value.Merged {
		return errors.New("pull request state and merged flag disagree")
	}
	return nil
}

func forgeStatusHasNoPR(value extensioncontract.ForgeStatusResponse) bool {
	return value.PRNumber == nil && value.PRState == nil &&
		strings.TrimSpace(value.PRURL) == "" && value.Merged == nil
}

func forgeStatusHasCompletePR(value extensioncontract.ForgeStatusResponse) bool {
	return value.PRNumber != nil && *value.PRNumber > 0 && value.PRState != nil &&
		strings.TrimSpace(value.PRURL) != "" && value.Merged != nil
}

func validForgePRState(value string) bool {
	return value == forgePRStateOpen || value == forgePRStateClosed || value == forgePRStateMerged
}

func validForgePRURL(value string) bool {
	parsedURL, err := url.ParseRequestURI(strings.TrimSpace(value))
	return err == nil && parsedURL.Host != "" &&
		(parsedURL.Scheme == forgeURLSchemeHTTPS || parsedURL.Scheme == forgeURLSchemeHTTP) &&
		parsedURL.User == nil && parsedURL.RawQuery == "" && parsedURL.Fragment == ""
}
