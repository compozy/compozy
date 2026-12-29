package config

import speedpkg "github.com/compozy/compozy/internal/speed"

type rolesOverlay struct {
	AutoTitle    roleOverlay `toml:"auto_title"`
	ActionReview roleOverlay `toml:"action_review"`
	Background   roleOverlay `toml:"background"`
}

type roleOverlay struct {
	Enabled         *bool                 `toml:"enabled"`
	Agent           *string               `toml:"agent"`
	Provider        *string               `toml:"provider"`
	Model           *string               `toml:"model"`
	ReasoningEffort *string               `toml:"reasoning_effort"`
	Speed           *string               `toml:"speed"`
	ACPOptions      *[]ACPOptionSelection `toml:"acp_options"`
	FallbackChain   *[]RoleFallback       `toml:"fallback_chain"`
}

func (o rolesOverlay) Apply(dst *RolesConfig) {
	o.AutoTitle.Apply(&dst.AutoTitle)
	o.ActionReview.Apply(&dst.ActionReview)
	o.Background.Apply(&dst.Background)
}

func (o roleOverlay) Apply(dst *RoleConfig) {
	if o.Enabled != nil {
		dst.Enabled = *o.Enabled
	}
	if o.Agent != nil {
		dst.Agent = *o.Agent
	}
	if o.Provider != nil {
		dst.Provider = *o.Provider
	}
	if o.Model != nil {
		dst.Model = *o.Model
	}
	if o.ReasoningEffort != nil {
		dst.ReasoningEffort = *o.ReasoningEffort
	}
	if o.Speed != nil {
		dst.Speed = speedpkg.Speed(*o.Speed)
	}
	if o.ACPOptions != nil {
		dst.ACPOptions = CloneACPOptionSelections(*o.ACPOptions)
	}
	if o.FallbackChain != nil {
		dst.FallbackChain = cloneRoleFallbacks(*o.FallbackChain)
	}
}
