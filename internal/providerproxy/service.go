package providerproxy

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
)

const (
	ClientRef     = "vault:providers/provider-proxy/client-key"
	ManagementRef = "vault:providers/provider-proxy/management-key"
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
	Config    config.ProviderProxyConfig
	Providers map[string]config.ProviderConfig
	Resolve   func(context.Context, string) (string, error)
	Save      func(context.Context, config.ProviderProxyConfig, map[string]string) error
	Logger    *slog.Logger
	Now       func() time.Time
}

type Service struct {
	op             chan struct{}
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
	if opt.Logger == nil {
		opt.Logger = slog.Default()
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	s := &Service{
		op:   make(chan struct{}, 1),
		opt:  opt,
		cfg:  opt.Config,
		subs: map[int]func(string){},
		wake: make(chan struct{}, 1),
	}
	s.status = s.project(nil, nil)
	if s.cfg.Enabled {
		s.status.State = "checking"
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
			return credentials{}, Failure("client_key_refused", "")
		}
		if cfg.ManagementKeyRef != "" {
			k.management, err = s.opt.Resolve(ctx, cfg.ManagementKeyRef)
			if err != nil {
				return credentials{}, Failure("management_key_refused", "")
			}
		}
	}
	if k.client == "" {
		return k, Failure("client_key_refused", "")
	}
	if cfg.ManagementKeyRef != "" && k.management == "" {
		return k, Failure("management_key_refused", "")
	}
	return k, nil
}

func (s *Service) Connect(ctx context.Context, r ConnectRequest) (Status, error) {
	s.lockOpBlocking()
	defer s.unlockOp()
	if s.opt.Save == nil {
		return Status{}, Failure("operator_only", "")
	}
	cfg := config.DefaultProviderProxyConfig()
	cfg.Enabled = true
	cfg.BaseURL = r.BaseURL
	cfg.ClientKeyRef = ClientRef
	cfg.Providers = maps.Clone(r.Providers)
	if _, ok := config.ProviderProxyOrigin(cfg.BaseURL); !ok {
		return Status{}, Failure("address_not_allowed", "")
	}
	if cfg.Validate() != nil {
		return Status{}, Failure("provider_unsupported", "")
	}
	keys := credentials{r.ClientKey, r.ManagementKey}
	writes := map[string]string{ClientRef: r.ClientKey, ManagementRef: r.ManagementKey}
	if r.KeysFromVault {
		var err error
		keys, err = s.resolve(ctx, cfg)
		if err != nil {
			return Status{}, err
		}
		keys.management, err = s.opt.Resolve(ctx, ManagementRef)
		if err != nil {
			return Status{}, Failure("management_key_refused", "")
		}
		writes = nil
	}
	if keys.client != "" && strings.Contains(cfg.BaseURL, keys.client) ||
		keys.management != "" && strings.Contains(cfg.BaseURL, keys.management) {
		return Status{}, Failure("address_not_allowed", "")
	}
	if keys.management != "" {
		cfg.ManagementKeyRef = ManagementRef
	}
	cl := &client{cfg.BaseURL, keys, &s.gate}
	info, err := cl.Check(ctx)
	if err != nil {
		return Status{}, err
	}
	cfg.Providers = map[string]string{}
	for _, id := range []string{"claude", "codex", "agy"} {
		has := slices.ContainsFunc(info.Accounts, func(a Account) bool { return a.Family == id })
		if keys.management == "" {
			for _, owner := range info.Owners {
				if family(owner) == id {
					has = true
					break
				}
			}
		}
		route := "direct"
		if has && r.Providers[id] != "direct" && !s.bound(id) {
			route = "automatic"
		}
		cfg.Providers[id] = route
	}
	if err = s.opt.Save(ctx, cfg, writes); err != nil {
		return Status{}, err
	}
	s.publish(cfg, cl, info, nil)
	s.signal()
	return s.Status(), nil
}

func (s *Service) bound(id string) bool {
	p := s.opt.Providers[id]
	return p.EffectiveAuthMode() == config.ProviderAuthModeBoundSecret
}

func (s *Service) Update(ctx context.Context, p Patch) (Status, error) {
	s.lockOpBlocking()
	defer s.unlockOp()
	cfg := s.cfg
	if cfg.BaseURL == "" {
		return Status{}, Failure("address_not_allowed", "")
	}
	if p.Enabled != nil {
		cfg.Enabled = *p.Enabled
	}
	if p.RecheckAccounts != nil {
		cfg.RecheckAccounts = *p.RecheckAccounts
	}
	if p.ResumeSessions != nil {
		cfg.ResumeSessions = *p.ResumeSessions
	}
	cfg.Providers = maps.Clone(cfg.Providers)
	if cfg.Providers == nil {
		cfg.Providers = map[string]string{}
	}
	for id, route := range p.Providers {
		if s.bound(id) && route == "automatic" {
			return Status{}, Failure("provider_unsupported", "")
		}
		cfg.Providers[id] = route
	}
	if cfg.Validate() != nil {
		return Status{}, Failure("provider_unsupported", "")
	}
	if s.opt.Save == nil {
		return Status{}, Failure("operator_only", "")
	}
	if err := s.opt.Save(ctx, cfg, nil); err != nil {
		return Status{}, err
	}
	if !cfg.Enabled {
		s.publish(cfg, nil, ServerInfo{}, nil)
		return s.Status(), nil
	}
	status, _ := s.poll(ctx, cfg)
	return status, nil
}

func (s *Service) Disconnect(ctx context.Context) (Status, error) {
	s.lockOpBlocking()
	defer s.unlockOp()
	cfg := config.DefaultProviderProxyConfig()
	if s.opt.Save == nil {
		return Status{}, Failure("operator_only", "")
	}
	if err := s.opt.Save(ctx, cfg, map[string]string{ClientRef: "", ManagementRef: ""}); err != nil {
		return Status{}, err
	}
	s.publish(cfg, nil, ServerInfo{}, nil)
	return s.Status(), nil
}

func (s *Service) Check(ctx context.Context) (Status, error) {
	s.lockOpBlocking()
	defer s.unlockOp()
	s.gate.mu.Lock()
	clear(s.gate.refused)
	s.gate.mu.Unlock()
	return s.poll(ctx, s.cfg)
}

func (s *Service) Poll(ctx context.Context) (Status, error) {
	if err := s.lockOp(ctx); err != nil {
		return s.Status(), err
	}
	defer s.unlockOp()
	return s.poll(ctx, s.cfg)
}

func (s *Service) poll(ctx context.Context, cfg config.ProviderProxyConfig) (Status, error) {
	if !cfg.Enabled {
		return s.Status(), nil
	}
	k, err := s.resolve(ctx, cfg)
	cl := &client{cfg.BaseURL, k, &s.gate}
	var info ServerInfo
	clientChecked := false
	if err == nil {
		info, err = cl.Check(ctx)
		if err == nil || isManagementKeyRefused(err) {
			clientChecked = true
		}
	} else if isManagementKeyRefused(err) && k.client != "" {
		owners, modelErr := cl.ModelOwners(ctx)
		if modelErr != nil {
			err = modelErr
		} else {
			info.Owners = owners
			clientChecked = true
		}
	}
	if clientChecked && isManagementKeyRefused(err) && len(info.Owners) == 0 {
		if owners, modelErr := cl.ModelOwners(ctx); modelErr == nil {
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
		State:            "off",
		Version:          s.info.Version,
		CheckedAt:        now,
		HasClientKey:     cfg.ClientKeyRef != "",
		HasManagementKey: cfg.ManagementKeyRef != "",
		ResumeSessions:   cfg.ResumeSessions,
		Recheck:          RecheckStatus{cfg.RecheckAccounts, s.info.Recheck},
		Warnings:         []string{},
	}
	if cfg.Enabled {
		v.State = "connected"
	}
	if e, ok := err.(*Problem); ok {
		v.Error = e
		v.State = strings.TrimPrefix(e.Code, "provider_proxy_")
	}
	if private, _ := config.ProviderProxyOrigin(cfg.BaseURL); private {
		v.Warnings = append(v.Warnings, "private_http")
	}
	for _, id := range []string{"claude", "codex", "agy"} {
		p := s.opt.Providers[id]
		item := ProviderStatus{
			ProviderID:      id,
			Route:           cfg.Providers[id],
			ActiveRoute:     "direct",
			CommandOverride: p.Command != "" && !p.CommandIsBuiltin,
			Pool:            s.pool(id, ""),
		}
		if item.Route == "" {
			item.Route = "direct"
		}
		if item.CommandOverride {
			item.ActiveRoute = "custom_command"
		}
		if cfg.Enabled && item.Route == "automatic" && !s.bound(id) {
			if id == "agy" {
				v.Warnings = append(v.Warnings, "agy_route_unavailable")
			} else {
				item.ActiveRoute = "proxy"
			}
		}
		if slices.ContainsFunc(
			s.info.Accounts,
			func(a Account) bool { return a.Family == id && a.State == "needs_sign_in" },
		) {
			v.Warnings = append(v.Warnings, id+"_needs_sign_in")
		}
		v.Providers = append(v.Providers, item)
	}
	return v
}

// Apply refreshes routing facts when operator settings change.
func (s *Service) Apply(ctx context.Context, next *config.Config, connectionChanged bool) {
	s.lockOpBlocking()
	defer s.unlockOp()
	cfg := s.cfg
	clone := config.CloneConfig(next)
	s.opt.Providers = clone.Providers
	if connectionChanged {
		cfg = clone.ProviderProxy
	}
	if cfg.Enabled {
		_, _ = s.poll(ctx, cfg)
	} else {
		s.publish(cfg, nil, ServerInfo{}, nil)
	}
	s.signal()
}

func (s *Service) Metrics() (map[string]map[AccountState]int, uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := map[string]map[AccountState]int{}
	for _, a := range s.info.Accounts {
		if counts[a.Family] == nil {
			counts[a.Family] = map[AccountState]int{}
		}
		counts[a.Family][a.State]++
	}
	return counts, s.changes
}
