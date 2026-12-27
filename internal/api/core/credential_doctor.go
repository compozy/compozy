package core

import (
	"context"
	"slices"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

const credentialProbeID = "runtime.credentials" // #nosec G101 -- public probe ID.

func (h *BaseHandlers) registerCredentialDoctorProbe(registry *doctor.Registry) error {
	if h.Credentials == nil || h.CredentialSources == nil {
		return nil
	}
	return registry.Register(&doctor.ProbeFunc{
		ProbeID: credentialProbeID, ProbeCategory: contract.CategoryDaemon, RunFunc: h.credentialDiagnostics,
	})
}

func (h *BaseHandlers) credentialDiagnostics(
	ctx context.Context,
	_ *doctor.ProbeEnv,
) ([]contract.DiagnosticItem, error) {
	state, err := h.Credentials.Context(ctx)
	if err != nil {
		return nil, credential.ErrSourceUnavailable
	}
	profiles := []string{store.DefaultProfileID}
	if h.Profiles != nil {
		rows, err := h.Profiles.List(ctx)
		if err != nil {
			return nil, credential.ErrSourceUnavailable
		}
		for _, row := range rows {
			if row.ID != store.DefaultProfileID {
				profiles = append(profiles, row.ID)
			}
		}
	}
	count := 0
	failures := map[string]string{}
	for _, profile := range profiles {
		source, err := h.CredentialSources.Status(ctx, profile)
		if err != nil {
			return nil, credential.ErrSourceUnavailable
		}
		if source.Revision != "" {
			count++
		}
		if source.LastErrorCode != "" {
			failures[profile] = source.LastErrorCode
		}
	}
	items := []contract.DiagnosticItem{
		credentialDiagnostic(
			"connection",
			count > 0 || state.State == credential.AdmissionNever,
			"1Password is connected.",
			"No profile has a 1Password connection.",
			map[string]any{"connections": count},
		),
	}
	if state.State == credential.AdmissionNever {
		items[0].Message = "1Password is not configured."
		return items, nil
	}
	items = append(
		items,
		credentialDiagnostic(
			"check",
			len(failures) == 0,
			"No 1Password check errors.",
			"The last 1Password check failed.",
			map[string]any{"last_errors": failures},
		),
		credentialDiagnostic(
			"approvers",
			state.Active > 0,
			"An approval device is active.",
			"No device can approve requests.",
			map[string]any{"active_approvers": state.Active},
		),
	)
	if slices.ContainsFunc(state.Keys, func(k credential.Approver) bool {
		return k.State == credential.ApproverActive && k.Kind == remoteproto.DeviceKindMobile
	}) {
		items = append(items, credentialDiagnostic("hosted", h.Credentials.HasHostedRoute(),
			"The hosted route is configured.", "Enable the hosted route for phone approvals.", nil))
	}
	return items, nil
}

func credentialDiagnostic(
	id string,
	ok bool,
	success, warning string,
	evidence map[string]any,
) contract.DiagnosticItem {
	spec := diagnostics.ItemSpec{
		ID:            credentialProbeID + "." + id,
		Category:      contract.CategoryDaemon,
		Title:         "1Password",
		Code:          contract.CodeDaemonStatusOK,
		Severity:      contract.SeverityOK,
		Message:       success,
		DataFreshness: contract.FreshnessLive,
	}
	if !ok {
		spec.Code = contract.CodeDaemonHealthUnavailable
		spec.Severity = contract.SeverityWarn
		spec.Message = warning
	}
	return diagnostics.NewItem(spec, diagnostics.WithEvidence(evidence))
}
