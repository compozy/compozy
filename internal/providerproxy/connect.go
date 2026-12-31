package providerproxy

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/config"
)

func (s *Service) resolve(ctx context.Context, cfg config.ProviderProxyConfig) (credentials, error) {
	clientKey, err := s.resolveClientKey(ctx, cfg.ClientKeyRef)
	if err != nil {
		return credentials{}, err
	}
	k := credentials{client: clientKey}
	if cfg.ManagementKeyRef != "" {
		k.management, err = s.opt.Resolve(ctx, cfg.ManagementKeyRef)
		if err != nil {
			if ctx.Err() != nil {
				return credentials{}, ctx.Err()
			}
			return k, ProblemForState(StateManagementKeyRefused, "")
		}
		if k.management == "" {
			return k, ProblemForState(StateManagementKeyRefused, "")
		}
	}
	return k, nil
}

func (s *Service) resolveClientKey(ctx context.Context, ref string) (string, error) {
	if s.opt.Resolve == nil {
		return "", ProblemForState(StateClientKeyRefused, "")
	}
	key, err := s.opt.Resolve(ctx, ref)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ProblemForState(StateClientKeyRefused, "")
	}
	if key == "" {
		return "", ProblemForState(StateClientKeyRefused, "")
	}
	return key, nil
}

func (s *Service) Connect(ctx context.Context, r ConnectRequest) (Status, error) {
	if s.opt.Save == nil {
		return Status{}, ProblemForState(ReasonOperatorOnly, "")
	}
	candidate := config.DefaultProviderProxyConfig()
	candidate.Enabled = true
	candidate.BaseURL = r.BaseURL
	candidate.ClientKeyRef = ClientRef
	candidate.Providers = maps.Clone(r.Providers)
	private, ok := config.ProviderProxyOrigin(candidate.BaseURL)
	if !ok {
		return Status{}, ProblemForState(ReasonAddressNotAllowed, "")
	}
	if private && !r.AcknowledgePrivateHTTP {
		return Status{}, ProblemForState(ReasonPrivateHTTPAcknowledgementRequired, "")
	}
	if candidate.Validate() != nil {
		return Status{}, ProblemForState(ReasonProviderUnsupported, "")
	}
	keys, writes, err := s.connectCredentials(ctx, candidate, r)
	if err != nil {
		return Status{}, err
	}
	if keys.management != "" {
		candidate.ManagementKeyRef = ManagementRef
		s.gate.clear(candidate.BaseURL, keys.management)
	}
	cl := s.newClient(candidate.BaseURL, keys)
	info, err := cl.Check(ctx)
	if err != nil {
		return Status{}, err
	}
	if err := s.withSaveLock(ctx, func(saveCtx context.Context) error {
		if err := s.op.LockContext(saveCtx); err != nil {
			return err
		}
		defer s.op.Unlock()
		if err := saveCtx.Err(); err != nil {
			return err
		}
		if err := s.revalidateReusedCredentials(saveCtx, r, keys); err != nil {
			return err
		}
		cfg := candidate
		sameServer := s.cfg.BaseURL != "" && strings.EqualFold(s.cfg.BaseURL, candidate.BaseURL)
		if s.cfg.Kind != "" || s.cfg.BaseURL != "" {
			cfg.RecheckAccounts = s.cfg.RecheckAccounts
			cfg.ResumeSessions = s.cfg.ResumeSessions
		}
		cfg.Providers, err = s.discoverRoutes(info, keys.management, r.Providers, sameServer)
		if err != nil {
			return err
		}
		if err := s.opt.Save(saveCtx, cfg, writes); err != nil {
			return err
		}
		s.publishConnect(cfg, cl, info, writes[ClientRef] != "")
		s.signal()
		return nil
	}); err != nil {
		return Status{}, err
	}
	return s.Status(), nil
}

func (s *Service) revalidateReusedCredentials(
	ctx context.Context,
	r ConnectRequest,
	checked credentials,
) error {
	if !r.KeysFromVault {
		return nil
	}
	if r.ClientKey == "" {
		current, err := s.resolveClientKey(ctx, ClientRef)
		if err != nil {
			return err
		}
		if current != checked.client {
			return ProblemForState(StateClientKeyRefused, "")
		}
	}
	if r.ManagementKey == "" && s.opt.Resolve != nil {
		current, err := s.opt.Resolve(ctx, ManagementRef)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ProblemForState(StateManagementKeyRefused, "")
		}
		if current != checked.management {
			return ProblemForState(StateManagementKeyRefused, "")
		}
	}
	return nil
}

func (s *Service) connectCredentials(
	ctx context.Context,
	cfg config.ProviderProxyConfig,
	r ConnectRequest,
) (credentials, map[string]string, error) {
	if !r.KeysFromVault {
		keys := credentials{client: r.ClientKey, management: r.ManagementKey}
		if hasSecretInURL(cfg.BaseURL, keys) {
			return credentials{}, nil, ProblemForState(ReasonAddressNotAllowed, "")
		}
		return keys, map[string]string{ClientRef: r.ClientKey, ManagementRef: r.ManagementKey}, nil
	}
	keys, writes, err := s.vaultConnectCredentials(ctx, cfg, r)
	if err != nil {
		return credentials{}, nil, err
	}
	if hasSecretInURL(cfg.BaseURL, keys) {
		return credentials{}, nil, ProblemForState(ReasonAddressNotAllowed, "")
	}
	return keys, writes, nil
}

func (s *Service) vaultConnectCredentials(
	ctx context.Context,
	cfg config.ProviderProxyConfig,
	r ConnectRequest,
) (credentials, map[string]string, error) {
	var keys credentials
	var writes map[string]string
	setWrite := func(ref, val string) {
		if writes == nil {
			writes = map[string]string{}
		}
		writes[ref] = val
	}
	if r.ClientKey != "" {
		keys.client = r.ClientKey
		setWrite(ClientRef, r.ClientKey)
	} else {
		clientKey, err := s.resolveClientKey(ctx, cfg.ClientKeyRef)
		if err != nil {
			return credentials{}, nil, err
		}
		keys.client = clientKey
	}
	if r.ManagementKey != "" {
		keys.management = r.ManagementKey
		setWrite(ManagementRef, r.ManagementKey)
	} else if s.opt.Resolve != nil {
		mgmtKey, err := s.opt.Resolve(ctx, ManagementRef)
		if err != nil {
			if ctx.Err() != nil {
				return credentials{}, nil, ctx.Err()
			}
			return credentials{}, nil, ProblemForState(StateManagementKeyRefused, "")
		}
		keys.management = mgmtKey
	}
	return keys, writes, nil
}

func hasSecretInURL(baseURL string, keys credentials) bool {
	return keys.client != "" && strings.Contains(baseURL, keys.client) ||
		keys.management != "" && strings.Contains(baseURL, keys.management)
}

func (s *Service) discoverRoutes(
	info ServerInfo,
	managementKey string,
	requested map[string]string,
	sameServer bool,
) (map[string]string, error) {
	providers := map[string]string{}
	for _, id := range []string{ProviderClaude, ProviderCodex, ProviderAgy} {
		route, err := s.resolveProviderRoute(id, info, managementKey, requested[id], sameServer)
		if err != nil {
			return nil, err
		}
		providers[id] = route
	}
	return providers, nil
}

func (s *Service) resolveProviderRoute(
	id string,
	info ServerInfo,
	managementKey string,
	requested string,
	sameServer bool,
) (string, error) {
	if s.bound(id) {
		return RouteDirect, nil
	}
	if requested == RouteDirect {
		return RouteDirect, nil
	}
	if requested == RouteAutomatic {
		if id == ProviderAgy && !s.hasCustomCommand(id) &&
			(!sameServer || s.cfg.Providers[id] != RouteAutomatic) &&
			len(AgyModels(info.Owners)) == 0 {
			return "", agyNoModelsProblem()
		}
		return RouteAutomatic, nil
	}
	if sameServer {
		if s.cfg.Providers[id] == RouteAutomatic {
			return RouteAutomatic, nil
		}
		return RouteDirect, nil
	}
	if providerHasAccounts(id, info, managementKey) {
		if id == ProviderAgy && len(AgyModels(info.Owners)) == 0 {
			return RouteDirect, nil
		}
		return RouteAutomatic, nil
	}
	return RouteDirect, nil
}

func (s *Service) hasCustomCommand(id string) bool {
	p := s.opt.Providers[id]
	return p.Command != "" && !p.CommandIsBuiltin
}

func (s *Service) validateAgyProxyEnable(ctx context.Context, p Patch) error {
	if p.Providers[ProviderAgy] != RouteAutomatic {
		return nil
	}
	s.mu.RLock()
	cfg := s.cfg
	bound := s.bound(ProviderAgy)
	custom := s.hasCustomCommand(ProviderAgy)
	alreadyAutomatic := cfg.Providers[ProviderAgy] == RouteAutomatic
	s.mu.RUnlock()
	if cfg.BaseURL == "" || bound || custom || alreadyAutomatic {
		return nil
	}
	enabled := cfg.Enabled
	if p.Enabled != nil {
		enabled = *p.Enabled
	}
	if !enabled {
		return nil
	}
	clientKey, err := s.resolveClientKey(ctx, cfg.ClientKeyRef)
	if err != nil {
		return err
	}
	owners, err := s.newClient(cfg.BaseURL, credentials{client: clientKey}).ModelOwners(ctx)
	if err != nil {
		return err
	}
	if len(AgyModels(owners)) == 0 {
		return agyNoModelsProblem()
	}
	return nil
}

func agyNoModelsProblem() *Problem {
	return &Problem{
		Code:    ProblemCodeNoAccount,
		Message: "The provider proxy has no Antigravity models.",
		Action:  "Add an Antigravity model in CLIProxyAPI, or keep Google Antigravity on direct sign-in.",
	}
}

func providerHasAccounts(id string, info ServerInfo, managementKey string) bool {
	if slices.ContainsFunc(info.Accounts, func(a Account) bool { return a.Family == id }) {
		return true
	}
	if managementKey == "" {
		for _, owner := range info.Owners {
			if id == ProviderAgy {
				if IsAgyModelOwner(owner) {
					return true
				}
				continue
			}
			if family(owner) == id {
				return true
			}
		}
	}
	return false
}

func (s *Service) bound(id string) bool {
	p := s.opt.Providers[id]
	return p.EffectiveAuthMode() == config.ProviderAuthModeBoundSecret
}
