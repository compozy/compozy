package providerproxy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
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
	BaseURL                string            `json:"base_url"`
	ClientKey              string            `json:"client_key,omitempty"`
	ManagementKey          string            `json:"management_key,omitempty"`
	KeysFromVault          bool              `json:"keys_from_vault,omitempty"`
	AcknowledgePrivateHTTP bool              `json:"acknowledge_private_http,omitempty"`
	Providers              map[string]string `json:"providers,omitempty"`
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
	Config                 config.ProviderProxyConfig
	Providers              map[string]config.ProviderConfig
	Resolve                func(context.Context, string) (string, error)
	Save                   func(context.Context, config.ProviderProxyConfig, map[string]string) error
	WithSaveLock           func(context.Context, func(context.Context) error) error
	QuotaAvailable         func(family string, statusCode int, body, agyModelsBody []byte, blocks []Block) bool
	Logger                 *slog.Logger
	Now                    func() time.Time
	RequestTimeout         time.Duration
	VerifyTimeout          time.Duration
	RouteFreshnessWindow   time.Duration
	RouteCheckDeadline     time.Duration
	IdlePollInterval       time.Duration
	ActivePollInterval     time.Duration
	RecheckUsageInterval   time.Duration
	RecheckFailureCooldown time.Duration
	UsageRateLimitFloor    time.Duration
	UsageRateLimitCap      time.Duration
	FailureThreshold       int
	MaxResponseBytes       int64
}

type Service struct {
	op             ctxlock.Mutex
	recheckMu      ctxlock.Mutex
	mu             sync.RWMutex
	opt            Options
	cfg            config.ProviderProxyConfig
	client         *client
	gate           gate
	info           ServerInfo
	status         Status
	routeCheckedAt time.Time
	routeGen       uint64
	clientRouteGen uint64
	verifyMissing  bool
	recheckState   map[string]*accountRecheckState
	recheckCounts  map[string]uint64
	changes        uint64
	failures       int
	subs           map[int]func(string)
	next           int
	activity       int
	wake           chan struct{}
}

func New(opt Options) *Service {
	opt = normalizeOptions(opt)
	s := &Service{
		opt:            opt,
		cfg:            opt.Config,
		clientRouteGen: 1,
		recheckState:   map[string]*accountRecheckState{},
		recheckCounts:  map[string]uint64{},
		subs:           map[int]func(string){},
		wake:           make(chan struct{}, 1),
	}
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

func (s *Service) Update(ctx context.Context, p Patch) (Status, error) {
	if s.opt.Save == nil {
		return Status{}, ProblemForState(ReasonOperatorOnly, "")
	}
	if err := s.validateAgyProxyEnable(ctx, p); err != nil {
		return Status{}, err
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
			s.publish(cfg, nil, ServerInfo{})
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
		s.publish(cfg, nil, ServerInfo{})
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
	s.gate.clearAll()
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
				s.publishResult(cfg, cl, ServerInfo{}, modelErr, false, false)
				return s.Status(), modelErr
			}
			s.publishResult(cfg, cl, ServerInfo{Owners: owners}, err, true, false)
			return s.Status(), err
		}
		s.publishResult(cfg, cl, ServerInfo{}, err, false, false)
		return s.Status(), err
	}
	cl := s.newClient(cfg.BaseURL, k)
	info, err := cl.Check(ctx)
	if err != nil && ctx.Err() != nil {
		return s.Status(), ctx.Err()
	}
	clientChecked := err == nil || isManagementKeyRefused(err)
	s.publishResult(cfg, cl, info, err, clientChecked, false)
	return s.Status(), err
}

func (s *Service) publish(cfg config.ProviderProxyConfig, cl *client, info ServerInfo) {
	clientChecked := cfg.Enabled && cl != nil && cl.keys.client != ""
	s.publishResult(cfg, cl, info, nil, clientChecked, false)
}

func (s *Service) publishConnect(cfg config.ProviderProxyConfig, cl *client, info ServerInfo, keyWritten bool) {
	clientChecked := cfg.Enabled && cl != nil && cl.keys.client != ""
	s.publishResult(cfg, cl, info, nil, clientChecked, keyWritten)
}

func (s *Service) publishResult(
	cfg config.ProviderProxyConfig,
	cl *client,
	info ServerInfo,
	err error,
	clientChecked bool,
	keyWritten bool,
) {
	s.mu.Lock()
	before := s.status
	beforeRouteIDs := s.activeRuntimeRouteIDsLocked()
	oldAccounts := s.info.Accounts
	now := s.now().UTC()
	s.applyPublishedStateLocked(cfg, cl, info, err, clientChecked, keyWritten, now)
	after := s.project(&now, err)
	for i, p := range after.Providers {
		if i >= len(before.Providers) || !reflect.DeepEqual(before.Providers[i].Pool, p.Pool) {
			s.changes++
		}
	}
	s.status = after
	afterRouteIDs := s.activeRuntimeRouteIDsLocked()
	newAccounts := s.info.Accounts
	subs := maps.Clone(s.subs)
	s.mu.Unlock()
	if before.State != after.State {
		s.opt.Logger.Info("provider_proxy.state_changed", "state", after.State, "checked_at", now)
	}
	for i, p := range after.Providers {
		if i < len(before.Providers) && reflect.DeepEqual(before.Providers[i], p) &&
			before.BaseURL == after.BaseURL &&
			before.State == after.State &&
			before.ResumeSessions == after.ResumeSessions &&
			beforeRouteIDs[p.ProviderID] == afterRouteIDs[p.ProviderID] &&
			reflect.DeepEqual(oldAccounts, newAccounts) {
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
	s.signal()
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
		Recheck:          RecheckStatus{Enabled: cfg.RecheckAccounts, Available: s.info.Recheck},
		Warnings:         []string{},
	}
	if cfg.Enabled {
		v.State = StateConnected
	}
	if e, ok := errors.AsType[*Problem](err); ok {
		v.Error = e
		v.State = stateForProblem(e)
	}
	switch {
	case !cfg.Enabled:
		v.Recheck.Available = false
		v.Recheck.Reason = ""
	case s.verifyMissing:
		v.Recheck.Available = false
		v.Recheck.Reason = RecheckReasonEndpointUnavailable
	case v.State == StateManagementKeyRefused:
		v.Recheck.Available = false
		v.Recheck.Reason = RecheckReasonManagementKeyRefused
	case cfg.ManagementKeyRef == "":
		v.Recheck.Available = false
		v.Recheck.Reason = RecheckReasonManagementKeyMissing
	}
	if private, _ := config.ProviderProxyOrigin(cfg.BaseURL); private {
		v.Warnings = append(v.Warnings, "private_http")
	}
	for _, id := range []string{ProviderClaude, ProviderCodex, ProviderAgy} {
		item, warnings := s.projectProviderLocked(cfg, id)
		v.Warnings = append(v.Warnings, warnings...)
		v.Providers = append(v.Providers, item)
	}
	return v
}

func (s *Service) projectProviderLocked(
	cfg config.ProviderProxyConfig,
	id string,
) (ProviderStatus, []string) {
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
	var warnings []string
	if cfg.Enabled && item.Route == RouteAutomatic && !s.bound(id) {
		if id != ProviderAgy || !item.CommandOverride {
			item.ActiveRoute = ActiveRouteProxy
		}
	}
	if cfg.Enabled && id == ProviderAgy && !s.bound(id) && !item.CommandOverride &&
		item.ActiveRoute == RouteDirect &&
		s.info.Owners != nil && len(AgyModels(s.info.Owners)) == 0 &&
		slices.ContainsFunc(s.info.Accounts, func(a Account) bool { return a.Family == ProviderAgy }) {
		warnings = append(warnings, WarningAgyNoModels)
	}
	if slices.ContainsFunc(
		s.info.Accounts,
		func(a Account) bool { return a.Family == id && a.State == AccountStateNeedsSignIn },
	) {
		warnings = append(warnings, id+"_needs_sign_in")
	}
	return item, warnings
}

func (s *Service) withSaveLock(ctx context.Context, fn func(context.Context) error) error {
	if s.opt.WithSaveLock != nil {
		return s.opt.WithSaveLock(ctx, fn)
	}
	return fn(ctx)
}
