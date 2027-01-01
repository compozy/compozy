package providerproxy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/config"
)

type wireBlock struct {
	Scope   string     `json:"scope"`
	Model   string     `json:"model_key"`
	Reason  string     `json:"reason"`
	RetryAt *time.Time `json:"retry_at"`
}

type credential struct {
	AuthIndex                           string `json:"auth_index"`
	Name, Email, Provider, Plan, Status string
	Disabled, Unavailable               bool
	QuotaBlocked                        bool        `json:"quota_blocked"`
	NeedsLogin                          bool        `json:"requires_sign_in"`
	RecoveryStage                       string      `json:"recovery_stage"`
	NextRetry                           *time.Time  `json:"next_retry_after"`
	Blocks                              []wireBlock `json:"cooldowns"`
	ProjectID                           string      `json:"project_id"`
	IDToken                             struct {
		AccountID string `json:"chatgpt_account_id"`
		Plan      string `json:"plan_type"`
	} `json:"id_token"`
}

func family(owner string) string {
	switch strings.ToLower(owner) {
	case ProviderClaude, apiTypeAnthropic:
		return ProviderClaude
	case ProviderCodex, apiTypeOpenAI:
		return ProviderCodex
	case ProviderAgy, "antigravity", "google":
		return ProviderAgy
	}
	return ""
}

// IsAgyModelOwner reports whether a /v1/models owned_by value belongs to Antigravity.
func IsAgyModelOwner(owner string) bool {
	switch strings.ToLower(strings.TrimSpace(owner)) {
	case ProviderAgy, "antigravity":
		return true
	default:
		return false
	}
}

// AgyModels returns the sorted model IDs owned by Antigravity in owners.
func AgyModels(owners map[string]string) []string {
	if len(owners) == 0 {
		return nil
	}
	models := make([]string, 0, len(owners))
	for id, owner := range owners {
		if IsAgyModelOwner(owner) {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				models = append(models, trimmed)
			}
		}
	}
	slices.Sort(models)
	return models
}

// AgyModelsForRoute returns the sorted Antigravity model IDs advertised by the proxy only when
// routeID still matches the active Antigravity proxy route under the same read lock.
func (s *Service) AgyModelsForRoute(routeID string) ([]string, bool) {
	if routeID == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.routed(ProviderAgy) || s.client == nil || s.client.keys.client == "" {
		return nil, false
	}
	if s.activeRuntimeRouteIDLocked(ProviderAgy) != routeID {
		return nil, false
	}
	models := AgyModels(s.info.Owners)
	if len(models) == 0 {
		return nil, false
	}
	return models, true
}

func (c *client) accounts(ctx context.Context) ([]Account, http.Header, error) {
	var result struct {
		Files       []credential
		Credentials []credential
	}
	h, err := c.request(ctx, management+"credentials", nil, &result)
	if err != nil {
		return nil, nil, err
	}
	files := result.Files
	if files == nil {
		files = result.Credentials
	}
	if files == nil {
		return nil, nil, ProblemForState(StateUnreachable, c.origin)
	}
	server := c.clean(h.Get("X-CPA-SERVER-ID"), 128)
	if server == "" {
		server = c.origin
	}
	accounts := make([]Account, 0, len(files))
	seen := map[string]bool{}
	for _, f := range files {
		a, ok, err := c.buildAccount(server, f, seen)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			accounts = append(accounts, a)
		}
	}
	return accounts, h, nil
}

func (c *client) buildAccount(server string, f credential, seen map[string]bool) (Account, bool, error) {
	id := family(f.Provider)
	if id == "" {
		return Account{}, false, nil
	}
	idx := c.clean(f.AuthIndex, 128)
	if idx == "" || seen[idx] {
		return Account{}, false, ProblemForState(StateUnreachable, c.origin)
	}
	seen[idx] = true
	digest := sha256.Sum256([]byte(server + "\x00" + idx))
	a := Account{
		ID:         fmt.Sprintf("acc_%x", digest[:8]),
		Family:     id,
		authIndex:  idx,
		name:       c.clean(f.Name, 255),
		upstreamID: c.clean(f.IDToken.AccountID, 128),
		project:    c.clean(strings.TrimSpace(f.ProjectID), 128),
		Label:      c.clean(f.Email, 254),
		Plan:       c.clean(f.Plan, 48),
		State:      AccountStateAvailable,
	}
	if a.Plan == "" {
		a.Plan = c.clean(f.IDToken.Plan, 48)
	}
	if !config.IsSafeProviderProxyPlan(a.Plan) || a.Plan == a.upstreamID || a.Plan == idx {
		a.Plan = ""
	}
	if a.Label == a.upstreamID || a.Label == idx {
		a.Label = ""
	}
	if err := c.applyAccountState(&a, f); err != nil {
		return Account{}, false, err
	}
	return a, true, nil
}

// agyQuotaBody names the Google Cloud project of the login. Without it, the quota summary can omit
// the Gemini group. A server that reports no project keeps the empty request.
func (a Account) agyQuotaBody() (string, error) {
	body, err := json.Marshal(struct {
		Project string `json:"project,omitempty"`
	}{Project: a.project})
	if err != nil {
		return "", fmt.Errorf("providerproxy: encode Antigravity quota request: %w", err)
	}
	return string(body), nil
}

func (c *client) applyAccountState(a *Account, f credential) error {
	switch {
	case f.Disabled || f.Status == "disabled" || f.Status == string(AccountStateOff):
		a.State = AccountStateOff
	case f.NeedsLogin || f.Status == string(AccountStateNeedsSignIn) || f.RecoveryStage == "reauth_required":
		a.State = AccountStateNeedsSignIn
	default:
		blocks, err := c.parseBlocks(f)
		if err != nil {
			return err
		}
		a.Blocks = blocks
		p := ComputePool([]Account{*a}, a.Family, "", time.Now())
		if p.Available == 0 {
			a.State = AccountStateWaiting
			a.AvailableAt = p.ReopensAt
		}
	}
	return nil
}

func (c *client) parseBlocks(f credential) ([]Block, error) {
	blocks := make([]Block, 0, len(f.Blocks))
	for _, b := range f.Blocks {
		model := c.clean(b.Model, 200)
		// Never widen a malformed model cooldown to the whole credential.
		if model != b.Model || (b.Scope != "model" && b.Scope != "credential") ||
			(b.Scope == "model") != (model != "") {
			return nil, ProblemForState(StateUnreachable, c.origin)
		}
		blocks = append(
			blocks,
			Block{
				Model:   model,
				Quota:   b.Reason == "quota" || b.Reason == "credential_quota",
				RetryAt: b.RetryAt,
			},
		)
	}
	if len(blocks) == 0 && (f.QuotaBlocked || f.Unavailable || f.Status == "error") {
		blocks = append(blocks, Block{"", f.QuotaBlocked, f.NextRetry})
	}
	return blocks, nil
}
