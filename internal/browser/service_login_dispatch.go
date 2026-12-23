package browser

import "context"

type LoginResult struct {
	LoginRequestRecord
	Outcome string `json:"outcome,omitempty"`
	URL     string `json:"url"`
	Title   string `json:"title"`
}

func (m *Manager) executeLogin(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	if err := m.authorize(ctx, a); err != nil {
		return nil, err
	}
	if op == opVaultPolicies || op == opVaultPut || op == opVaultDelete {
		return m.executeVault(ctx, a, op, id, raw)
	}
	if a.Kind == ActorApp && op != opLoginResolve {
		return nil, denied()
	}
	var r LoginRequestRecord
	var err error
	h := &m.cfg.Login.state.handoff
	switch op {
	case opRequestLogin:
		var in LoginRequest
		if err := decodeInput(raw, &in); err != nil {
			return nil, err
		}
		r, err = m.RequestLogin(ctx, a, id, in)
		if err == nil && a.Kind == ActorAgent {
			r, err = m.waitLogin(ctx, a, r)
		}
	case "login-get", opLoginAck:
		var in struct {
			RequestID string `json:"request_id"`
		}
		if err := decodeInput(raw, &in); err != nil {
			return nil, err
		}
		if op == opLoginAck {
			if err := h.Ack(ctx, a, id, in.RequestID); err != nil {
				return nil, err
			}
		}
		r, err = h.Get(ctx, a, id, in.RequestID)
	case opLoginResolve:
		var in struct {
			RequestID string `json:"request_id"`
			Outcome   string `json:"outcome"`
		}
		if err := decodeInput(raw, &in); err != nil {
			return nil, err
		}
		r, err = m.ResolveLogin(ctx, a, id, in.RequestID, LoginResolution{Outcome: in.Outcome})
	default:
		return nil, invalidAction()
	}
	if err != nil {
		return nil, err
	}
	return m.loginResult(ctx, a, op, id, r)
}

func (m *Manager) loginResult(ctx context.Context, a Actor, op, id string, r LoginRequestRecord) (any, error) {
	out := LoginResult{LoginRequestRecord: r}
	if r.Status != loginPending {
		out.Outcome = r.Status
	}
	if t := m.loginTab(a, id); t != nil {
		info := t.snapshot()
		out.URL, out.Title = t.values.Scrub(info.URL), t.values.Scrub(info.Title)
		out.Reason = t.values.Scrub(out.Reason)
		out.ExpectedURLPattern = t.values.Scrub(out.ExpectedURLPattern)
	}
	if op == opRequestLogin && a.Kind == ActorAgent {
		result := map[string]string{"request_id": r.ID, "outcome": r.Status, fieldURL: out.URL, "title": out.Title}
		if r.CloseReason != "" {
			result["close_reason"] = string(r.CloseReason)
		}
		return result, nil
	}
	if err := m.setLoginImports(ctx, a, &out.LoginRequestRecord); err != nil {
		return nil, err
	}
	return out, nil
}

func (m *Manager) ListVaultPolicies(ctx context.Context, a Actor) ([]VaultBrowserPolicy, error) {
	if err := profileOperator(a); err != nil {
		return nil, err
	}
	if err := m.authorizeProfile(ctx, a); err != nil {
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
		if row.ProfileID != a.ProfileID {
			return nil, denied()
		}
	}
	return rows, nil
}

func (m *Manager) SetVaultPolicy(ctx context.Context, a Actor, r SetVaultPolicyRequest) (VaultBrowserPolicy, error) {
	if err := m.authorizeProfile(ctx, a); err != nil {
		return VaultBrowserPolicy{}, err
	}
	if m.cfg.Login.Policy.Store == nil {
		return VaultBrowserPolicy{}, denied()
	}
	return m.cfg.Login.Policy.SetVaultPolicy(ctx, a, r)
}

func (m *Manager) DeleteVaultPolicy(ctx context.Context, a Actor, ref string) error {
	if err := m.authorizeProfile(ctx, a); err != nil {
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
	if op == opVaultPolicies {
		if err := decodeInput(raw, &struct{}{}); err != nil {
			return nil, err
		}
		rows, err := m.ListVaultPolicies(ctx, a)
		if err != nil {
			return nil, err
		}
		return map[string]any{"policies": rows}, nil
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
	if op == opVaultDelete {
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
	return p, nil
}
