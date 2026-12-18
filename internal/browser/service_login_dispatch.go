package browser

import (
	"context"
	"time"
)

type LoginResult struct {
	RequestID          string    `json:"request_id"`
	TabID              string    `json:"tab_id"`
	Status             string    `json:"status"`
	Outcome            string    `json:"outcome,omitempty"`
	URL                string    `json:"url"`
	Title              string    `json:"title"`
	Reason             string    `json:"reason"`
	ExpectedURLPattern string    `json:"expected_url_pattern,omitempty"`
	DeliveryState      string    `json:"delivery_state"`
	DeadlineAt         time.Time `json:"deadline_at"`
}

func (m *Manager) executeLogin(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	if err := m.authorize(ctx, a); err != nil {
		return nil, err
	}
	if op == "vault-policies" || op == "vault-put" || op == "vault-delete" {
		return m.executeVault(ctx, a, op, id, raw)
	}
	if a.Kind == ActorApp && op != "login-resolve" {
		return nil, denied()
	}
	var r LoginRequestRecord
	var err error
	h := &m.cfg.Login.state.handoff
	switch op {
	case "request-login":
		var in struct {
			Reason             string `json:"reason"`
			ExpectedURLPattern string `json:"expected_url_pattern"`
			TimeoutSeconds     int    `json:"timeout_seconds"`
		}
		if err = decodeInput(raw, &in); err != nil {
			return nil, err
		}
		r, err = m.RequestLogin(ctx, a, id, LoginRequest{Reason: in.Reason, ExpectedURLPattern: in.ExpectedURLPattern, TimeoutSeconds: in.TimeoutSeconds})
		if err == nil && a.Kind == ActorAgent {
			r, err = m.waitLogin(ctx, a, r)
		}
	case "login-get", "login-ack":
		var in struct {
			RequestID string `json:"request_id"`
		}
		if err = decodeInput(raw, &in); err != nil {
			return nil, err
		}
		if op == "login-ack" {
			if err = h.Ack(ctx, a, id, in.RequestID); err != nil {
				return nil, err
			}
		}
		r, err = h.Get(ctx, a, id, in.RequestID)
	case "login-resolve":
		var in struct {
			RequestID string `json:"request_id"`
			Outcome   string `json:"outcome"`
		}
		if err = decodeInput(raw, &in); err != nil {
			return nil, err
		}
		r, err = m.ResolveLogin(ctx, a, id, in.RequestID, LoginResolution{Outcome: in.Outcome})
	default:
		return nil, invalidAction()
	}
	if err != nil {
		return nil, err
	}
	out := LoginResult{RequestID: r.ID, TabID: r.TabID, Status: r.Status, Reason: r.Reason, ExpectedURLPattern: r.ExpectedURLPattern, DeliveryState: r.DeliveryState, DeadlineAt: r.DeadlineAt}
	if r.Status != "pending" {
		out.Outcome = r.Status
	}
	if t := m.loginTab(a, id); t != nil {
		info := t.snapshot()
		out.URL, out.Title = t.values.Scrub(info.URL), t.values.Scrub(info.Title)
		out.Reason = t.values.Scrub(out.Reason)
		out.ExpectedURLPattern = t.values.Scrub(out.ExpectedURLPattern)
	}
	if op == "request-login" && a.Kind == ActorAgent {
		return map[string]string{"request_id": r.ID, "outcome": r.Status, "url": out.URL, "title": out.Title}, nil
	}
	return out, nil
}

type vaultPolicyWire struct {
	ProfileID      string   `json:"profile_id"`
	WorkspaceID    string   `json:"workspace_id"`
	Ref            string   `json:"ref"`
	AllowedOrigins []string `json:"allowed_origins"`
}

func policyWire(p VaultBrowserPolicy) vaultPolicyWire {
	return vaultPolicyWire{p.ProfileID, p.WorkspaceID, p.Ref, p.AllowedOrigins}
}

func (m *Manager) ListVaultPolicies(ctx context.Context, a Actor) ([]VaultBrowserPolicy, error) {
	if err := profileOperator(a); err != nil {
		return nil, err
	}
	if err := m.authorize(ctx, a); err != nil {
		return nil, err
	}
	if m.cfg.Login.ListPolicies == nil {
		return nil, denied()
	}
	rows, err := m.cfg.Login.ListPolicies(ctx, a)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ProfileID != a.ProfileID || row.WorkspaceID != a.WorkspaceID {
			return nil, denied()
		}
	}
	return rows, nil
}

func (m *Manager) SetVaultPolicy(ctx context.Context, a Actor, r SetVaultPolicyRequest) (VaultBrowserPolicy, error) {
	if err := m.authorize(ctx, a); err != nil {
		return VaultBrowserPolicy{}, err
	}
	if m.cfg.Login.Policy.Store == nil {
		return VaultBrowserPolicy{}, denied()
	}
	return m.cfg.Login.Policy.SetVaultPolicy(ctx, a, r)
}

func (m *Manager) DeleteVaultPolicy(ctx context.Context, a Actor, ref string) error {
	if err := m.authorize(ctx, a); err != nil {
		return err
	}
	if m.cfg.Login.Policy.Store == nil {
		return denied()
	}
	return m.cfg.Login.Policy.DeleteVaultPolicy(ctx, a, ref)
}

func (m *Manager) executeVault(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	if err := profileOperator(a); err != nil {
		return nil, err
	}
	if op == "vault-policies" {
		if err := decodeInput(raw, &struct{}{}); err != nil {
			return nil, err
		}
		rows, err := m.ListVaultPolicies(ctx, a)
		if err != nil {
			return nil, err
		}
		items := make([]vaultPolicyWire, 0, len(rows))
		for _, p := range rows {
			items = append(items, policyWire(p))
		}
		return map[string]any{"policies": items}, nil
	}
	var in struct {
		ID             string   `json:"id"`
		Ref            string   `json:"ref"`
		AllowedOrigins []string `json:"allowed_origins"`
	}
	if err := decodeInput(raw, &in); err != nil {
		return nil, err
	}
	for _, key := range []string{in.ID, in.Ref} {
		if key != "" {
			if id != "" && id != key {
				return nil, invalidAction()
			}
			id = key
		}
	}
	if op == "vault-delete" {
		if in.AllowedOrigins != nil {
			return nil, invalidAction()
		}
		if err := m.DeleteVaultPolicy(ctx, a, id); err != nil {
			return nil, err
		}
		return map[string]any{"ref": id, "deleted": true}, nil
	}
	p, err := m.SetVaultPolicy(ctx, a, SetVaultPolicyRequest{Ref: id, AllowedOrigins: in.AllowedOrigins})
	if err != nil {
		return nil, err
	}
	return policyWire(p), nil
}
