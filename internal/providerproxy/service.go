package providerproxy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/ctxlock"
)

const (
	ClientRef     = "vault:providers/provider-proxy/client-key"
	ManagementRef = "vault:providers/provider-proxy/management-key"

	defaultRequestTimeout   = 5 * time.Second
	defaultVerifyTimeout    = time.Minute
	defaultIdlePollInterval = 5 * time.Minute
	defaultActivePoll       = 30 * time.Second
	defaultFailureThreshold = 3
	defaultMaxResponseBytes = 4 << 20
)

type ConnectRequest struct {
	BaseURL       string            `json:"base_url"`
	ClientKey     string            `json:"client_key,omitempty"`
	ManagementKey string            `json:"management_key,omitempty"`
	KeysFromVault bool              `json:"keys_from_vault,omitempty"`
	Providers     map[string]string `json:"providers,omitempty"`
}

func (ConnectRequest) LogValue() slog.Value       { return slog.StringValue("[redacted]") }
func (ConnectRequest) Format(w fmt.State, _ rune) { _, _ = fmt.Fprint(w, "[redacted]") }

type Patch struct {
	Enabled         *bool             `json:"enabled,omitempty"`
	Providers       map[string]string `json:"providers,omitempty"`
	RecheckAccounts *bool             `json:"recheck_accounts,omitempty"`
	ResumeSessions  *bool             `json:"resume_sessions,omitempty"`
}

type Options struct {
	Config             config.ProviderProxyConfig
	Providers          map[string]config.ProviderConfig
	Resolve            func(context.Context, string) (string, error)
	Save               func(context.Context, config.ProviderProxyConfig, map[string]string) error
	WithSaveLock       func(context.Context, func(context.Context) error) error
	Logger             *slog.Logger
	Now                func() time.Time
	RequestTimeout     time.Duration
	VerifyTimeout      time.Duration
	IdlePollInterval   time.Duration
	ActivePollInterval time.Duration
	FailureThreshold   int
	MaxResponseBytes   int64
}

type Service struct {
	op             ctxlock.Mutex
	mu             sync.RWMutex
	opt            Options
	cfg            config.ProviderProxyConfig
	client         *client
	gate           gate
	info           ServerInfo
	status         Status
	routeCheckedAt time.Time
	verifyMissing  bool
	changes        uint64
	failures       int
	subs           map[int]func(string)
	next           int
	activity       int
	wake           chan struct{}
}

func New(opt Options) *Service {
	opt = normalizeOptions(opt)
	s := &Service{opt: opt, cfg: opt.Config, subs: map[int]func(string){}, wake: make(chan struct{}, 1)}
	s.status = s.project(nil, nil)
	if s.cfg.Enabled {
		s.status.State = StateChecking
	}
	return s
}

func (s *Service) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v := s.status
	v.Providers = slices.Clone(v.Providers)
	v.Warnings = slices.Clone(v.Warnings)
	if v.Error != nil {
		e := *v.Error
		v.Error = &e
	}
	v.CheckedAt = copyTime(v.CheckedAt)
	for i := range v.Providers {
		p := &v.Providers[i].Pool
		p.ReopensAt = copyTime(p.ReopensAt)
	}
	return v
}

func (s *Service) resolve(ctx context.Context, cfg config.ProviderProxyConfig) (credentials, error) {
	var k credentials
	if s.opt.Resolve != nil {
		var err error
		k.client, err = s.opt.Resolve(ctx, cfg.ClientKeyRef)
		if err != nil {
			if ctx.Err() != nil {
				return credentials{}, ctx.Err()
			}
			return credentials{}, ProblemForState(StateClientKeyRefused, "")
		}
		if cfg.ManagementKeyRef != "" {
			k.management, err = s.opt.Resolve(ctx, cfg.ManagementKeyRef)
			if err != nil {
				if ctx.Err() != nil {
					return credentials{}, ctx.Err()
				}
				return k, ProblemForState(StateManagementKeyRefused, "")
			}
		}
	}
	if k.client == "" {
		return k, ProblemForState(StateClientKeyRefused, "")
	}
	if cfg.ManagementKeyRef != "" && k.management == "" {
		return k, ProblemForState(StateManagementKeyRefused, "")
	}
	return k, nil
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
	if _, ok := config.ProviderProxyOrigin(candidate.BaseURL); !ok {
		return Status{}, ProblemForState(ReasonAddressNotAllowed, "")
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
		cfg := candidate
		if s.cfg.Kind != "" || s.cfg.BaseURL != "" {
			cfg.RecheckAccounts = s.cfg.RecheckAccounts
			cfg.ResumeSessions = s.cfg.ResumeSessions
		}
		cfg.Providers = s.discoverRoutes(info, keys.management, r.Providers)
		if err := s.opt.Save(saveCtx, cfg, writes); err != nil {
			return err
		}
		s.publish(cfg, cl, info, nil)
		s.signal()
		return nil
	}); err != nil {
		return Status{}, err
	}
	return s.Status(), nil
}

func (s *Service) connectCredentials(
	ctx context.Context,
	cfg config.ProviderProxyConfig,
	r ConnectRequest,
) (credentials, map[string]string, error) {
	keys := credentials{r.ClientKey, r.ManagementKey}
	writes := map[string]string{ClientRef: r.ClientKey, ManagementRef: r.ManagementKey}
	if r.KeysFromVault {
		var err error
		keys, err = s.resolve(ctx, cfg)
		if err != nil {
			return credentials{}, nil, err
		}
		keys.management, err = s.opt.Resolve(ctx, ManagementRef)
		if err != nil {
			return credentials{}, nil, ProblemForState(StateManagementKeyRefused, "")
		}
		writes = nil
	}
	if keys.client != "" && strings.Contains(cfg.BaseURL, keys.client) ||
		keys.management != "" && strings.Contains(cfg.BaseURL, keys.management) {
		return credentials{}, nil, ProblemForState(ReasonAddressNotAllowed, "")
	}
	return keys, writes, nil
}

func (s *Service) discoverRoutes(info ServerInfo, managementKey string, requested map[string]string) map[string]string {
	providers := map[string]string{}
	for _, id := range []string{ProviderClaude, ProviderCodex, ProviderAgy} {
		has := slices.ContainsFunc(info.Accounts, func(a Account) bool { return a.Family == id })
		if managementKey == "" {
			for _, owner := range info.Owners {
				if id == ProviderAgy {
					if IsAgyModelOwner(owner) {
						has = true
						break
					}
					continue
				}
				if family(owner) == id {
					has = true
					break
				}
			}
		}
		route := RouteDirect
		if has && requested[id] != RouteDirect && !s.bound(id) {
			route = RouteAutomatic
		}
		providers[id] = route
	}
	return providers
}

func (s *Service) bound(id string) bool {
	p := s.opt.Providers[id]
	return p.EffectiveAuthMode() == config.ProviderAuthModeBoundSecret
}

func (s *Service) Update(ctx context.Context, p Patch) (Status, error) {
	if s.opt.Save == nil {
		return Status{}, ProblemForState(ReasonOperatorOnly, "")
	}
	var enabled bool
	if err := s.withSaveLock(ctx, func(saveCtx context.Context) error {
		if err := s.op.LockContext(saveCtx); err != nil {
			return err
		}
		defer s.op.Unlock()
		cfg, err := s.prepareUpdateConfig(p)
		if err != nil {
			return err
		}
		if err := saveCtx.Err(); err != nil {
			return err
		}
		if err := s.opt.Save(saveCtx, cfg, nil); err != nil {
			return err
		}
		enabled = cfg.Enabled
		if !cfg.Enabled {
			s.publish(cfg, nil, ServerInfo{}, nil)
			return nil
		}
		s.applySavedConfig(cfg)
		return nil
	}); err != nil {
		return Status{}, err
	}
	if !enabled {
		return s.Status(), nil
	}
	if err := s.op.LockContext(ctx); err != nil {
		return s.Status(), nil
	}
	defer s.op.Unlock()
	status, err := s.poll(ctx, s.cfg)
	if err != nil && ctx.Err() == nil {
		s.logPollError(err)
	}
	return status, nil
}

func (s *Service) Disconnect(ctx context.Context) (Status, error) {
	if s.opt.Save == nil {
		return Status{}, ProblemForState(ReasonOperatorOnly, "")
	}
	if err := s.withSaveLock(ctx, func(saveCtx context.Context) error {
		if err := s.op.LockContext(saveCtx); err != nil {
			return err
		}
		defer s.op.Unlock()
		if err := saveCtx.Err(); err != nil {
			return err
		}
		cfg := config.DefaultProviderProxyConfig()
		if err := s.opt.Save(saveCtx, cfg, map[string]string{ClientRef: "", ManagementRef: ""}); err != nil {
			return err
		}
		s.publish(cfg, nil, ServerInfo{}, nil)
		return nil
	}); err != nil {
		return Status{}, err
	}
	return s.Status(), nil
}

func (s *Service) Check(ctx context.Context) (Status, error) {
	if err := s.op.LockContext(ctx); err != nil {
		return Status{}, err
	}
	defer s.op.Unlock()
	if err := s.gate.mu.LockContext(ctx); err != nil {
		return Status{}, err
	}
	clear(s.gate.refused)
	s.gate.mu.Unlock()
	return s.poll(ctx, s.cfg)
}

func (s *Service) Poll(ctx context.Context) (Status, error) {
	if err := s.op.LockContext(ctx); err != nil {
		return Status{}, err
	}
	defer s.op.Unlock()
	return s.poll(ctx, s.cfg)
}

func (s *Service) poll(ctx context.Context, cfg config.ProviderProxyConfig) (Status, error) {
	if !cfg.Enabled {
		return s.Status(), nil
	}
	k, err := s.resolve(ctx, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return s.Status(), ctx.Err()
		}
		cl := s.newClient(cfg.BaseURL, k)
		if isManagementKeyRefused(err) && k.client != "" {
			owners, modelErr := cl.ModelOwners(ctx)
			if modelErr != nil {
				if ctx.Err() != nil {
					return s.Status(), ctx.Err()
				}
				s.publishResult(cfg, cl, ServerInfo{}, modelErr, false)
				return s.Status(), modelErr
			}
			s.publishResult(cfg, cl, ServerInfo{Owners: owners}, err, true)
			return s.Status(), err
		}
		s.publishResult(cfg, cl, ServerInfo{}, err, false)
		return s.Status(), err
	}
	cl := s.newClient(cfg.BaseURL, k)
	info, err := cl.Check(ctx)
	if err != nil && ctx.Err() != nil {
		return s.Status(), ctx.Err()
	}
	clientChecked := err == nil || isManagementKeyRefused(err)
	if clientChecked && isManagementKeyRefused(err) && len(info.Owners) == 0 {
		owners, modelErr := cl.ModelOwners(ctx)
		if modelErr != nil && ctx.Err() != nil {
			return s.Status(), ctx.Err()
		}
		if modelErr == nil {
			info.Owners = owners
		}
	}
	s.publishResult(cfg, cl, info, err, clientChecked)
	return s.Status(), err
}

func (s *Service) publish(cfg config.ProviderProxyConfig, cl *client, info ServerInfo, err error) {
	clientChecked := cfg.Enabled && cl != nil && cl.keys.client != "" && (err == nil || isManagementKeyRefused(err))
	s.publishResult(cfg, cl, info, err, clientChecked)
}

func (s *Service) publishResult(
	cfg config.ProviderProxyConfig,
	cl *client,
	info ServerInfo,
	err error,
	clientChecked bool,
) {
	s.mu.Lock()
	before := s.status
	oldAccounts := s.info.Accounts
	now := s.now().UTC()
	s.applyPublishedStateLocked(cfg, cl, info, err, clientChecked, now)
	after := s.project(&now, err)
	for i, p := range after.Providers {
		if i >= len(before.Providers) || !reflect.DeepEqual(before.Providers[i].Pool, p.Pool) {
			s.changes++
		}
	}
	s.status = after
	subs := maps.Clone(s.subs)
	s.mu.Unlock()
	if before.State != after.State {
		s.opt.Logger.Info("provider_proxy.state_changed", "state", after.State, "checked_at", now)
	}
	for i, p := range after.Providers {
		if i < len(before.Providers) && reflect.DeepEqual(before.Providers[i], p) && before.BaseURL == after.BaseURL &&
			before.State == after.State &&
			reflect.DeepEqual(oldAccounts, s.info.Accounts) {
			continue
		}
		s.opt.Logger.Info(
			"provider_proxy.pool_changed",
			"provider",
			p.ProviderID,
			"state",
			p.Pool.Status,
			"total",
			p.Pool.Total,
			"available",
			p.Pool.Available,
			"reopens_at",
			p.Pool.ReopensAt,
		)
		for _, fn := range subs {
			fn(p.ProviderID)
		}
	}
}

func (s *Service) project(now *time.Time, err error) Status {
	cfg := s.cfg
	v := Status{
		Kind:             "cliproxyapi",
		BaseURL:          cfg.BaseURL,
		Enabled:          cfg.Enabled,
		State:            StateOff,
		Version:          s.info.Version,
		CheckedAt:        now,
		HasClientKey:     cfg.ClientKeyRef != "",
		HasManagementKey: cfg.ManagementKeyRef != "",
		ResumeSessions:   cfg.ResumeSessions,
		Recheck:          RecheckStatus{cfg.RecheckAccounts, s.info.Recheck},
		Warnings:         []string{},
	}
	if cfg.Enabled {
		v.State = StateConnected
	}
	if e, ok := errors.AsType[*Problem](err); ok {
		v.Error = e
		v.State = stateForProblem(e)
	}
	if private, _ := config.ProviderProxyOrigin(cfg.BaseURL); private {
		v.Warnings = append(v.Warnings, "private_http")
	}
	for _, id := range []string{ProviderClaude, ProviderCodex, ProviderAgy} {
		p := s.opt.Providers[id]
		item := ProviderStatus{
			ProviderID:      id,
			Route:           cfg.Providers[id],
			ActiveRoute:     RouteDirect,
			CommandOverride: p.Command != "" && !p.CommandIsBuiltin,
			Pool:            s.pool(id, ""),
		}
		if item.Route == "" {
			item.Route = RouteDirect
		}
		if item.CommandOverride {
			item.ActiveRoute = ActiveRouteCustomCommand
		}
		if cfg.Enabled && item.Route == RouteAutomatic && !s.bound(id) {
			if id == ProviderAgy {
				if !item.CommandOverride {
					if s.info.Owners != nil && len(AgyModels(s.info.Owners)) == 0 {
						v.Warnings = append(v.Warnings, WarningAgyNoModels)
					} else {
						item.ActiveRoute = ActiveRouteProxy
					}
				}
			} else {
				item.ActiveRoute = ActiveRouteProxy
			}
		}
		if slices.ContainsFunc(
			s.info.Accounts,
			func(a Account) bool { return a.Family == id && a.State == AccountStateNeedsSignIn },
		) {
			v.Warnings = append(v.Warnings, id+"_needs_sign_in")
		}
		v.Providers = append(v.Providers, item)
	}
	return v
}

func (s *Service) withSaveLock(ctx context.Context, fn func(context.Context) error) error {
	if s.opt.WithSaveLock != nil {
		return s.opt.WithSaveLock(ctx, fn)
	}
	return fn(ctx)
}
