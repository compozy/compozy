package providerproxy

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var safePlan = regexp.MustCompile(`^[a-zA-Z0-9_. -]{1,48}$`)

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
	IDToken                             struct {
		AccountID string `json:"chatgpt_account_id"`
		Plan      string `json:"plan_type"`
	} `json:"id_token"`
}

func family(owner string) string {
	switch strings.ToLower(owner) {
	case "claude", "anthropic":
		return "claude"
	case "codex", "openai":
		return "codex"
	case "agy", "antigravity", "google":
		return "agy"
	}
	return ""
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
		id := family(f.Provider)
		if id == "" {
			continue
		}
		idx := c.clean(f.AuthIndex, 128)
		if idx == "" || seen[idx] {
			return nil, nil, ProblemForState(StateUnreachable, c.origin)
		}
		seen[idx] = true
		digest := sha256.Sum256([]byte(server + "\x00" + idx))
		a := Account{
			ID:         fmt.Sprintf("acc_%x", digest[:8]),
			Family:     id,
			authIndex:  idx,
			name:       c.clean(f.Name, 255),
			upstreamID: c.clean(f.IDToken.AccountID, 128),
			Label:      c.clean(f.Email, 254),
			Plan:       c.clean(f.Plan, 48),
			State:      "available",
		}
		if a.Plan == "" {
			a.Plan = c.clean(f.IDToken.Plan, 48)
		}
		if !safePlan.MatchString(a.Plan) || a.Plan == a.upstreamID || a.Plan == idx {
			a.Plan = ""
		}
		if a.Label == a.upstreamID || a.Label == idx {
			a.Label = ""
		}
		switch {
		case f.Disabled || f.Status == "disabled" || f.Status == "off":
			a.State = "off"
		case f.NeedsLogin || f.Status == "needs_sign_in" || f.RecoveryStage == "reauth_required":
			a.State = "needs_sign_in"
		default:
			for _, b := range f.Blocks {
				model := c.clean(b.Model, 200)
				// Never widen a malformed model cooldown to the whole credential.
				if model != b.Model || (b.Scope != "model" && b.Scope != "credential") ||
					(b.Scope == "model") != (model != "") {
					return nil, nil, ProblemForState(StateUnreachable, c.origin)
				}
				a.Blocks = append(
					a.Blocks,
					Block{
						Model:   model,
						Quota:   b.Reason == "quota" || b.Reason == "credential_quota",
						RetryAt: b.RetryAt,
					},
				)
			}
			if len(a.Blocks) == 0 && (f.QuotaBlocked || f.Unavailable || f.Status == "error") {
				a.Blocks = append(a.Blocks, Block{"", f.QuotaBlocked, f.NextRetry})
			}
			p := ComputePool([]Account{a}, id, "", time.Now())
			if p.Available == 0 {
				a.State = "waiting"
				a.AvailableAt = p.ReopensAt
			}
		}
		accounts = append(accounts, a)
	}
	return accounts, h, nil
}
