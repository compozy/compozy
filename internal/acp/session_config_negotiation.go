package acp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	sessionConfigValueOff         = "off"
	sessionConfigModelKey         = "model"
	sessionConfigModeKey          = "mode"
	sessionModeAgent              = "agent"
	sessionModeReadOnly           = "read-only"
	sessionModeReadOnlyUnderscore = "read_only"
	sessionModeAsk                = "ask"
	sessionModeBypassPermissions  = "bypassPermissions"
)

func (d *Driver) applySessionMode(
	ctx context.Context,
	process *AgentProcess,
	permissions compozyconfig.PermissionMode,
) (bool, error) {
	if ctx == nil || process == nil || process.conn == nil {
		return false, nil
	}

	caps := process.CapsSnapshot()
	option, configurable := findConfigOptionByID(caps.ConfigOptions, sessionConfigModeKey)
	configurable = configurable && option.Kind == SessionConfigOptionKindSelect
	modes := caps.SupportedModes
	if configurable {
		modes = configOptionChoices(option)
	}
	homeEdits := process.permissions.guardsHomeEdits(permissions)
	if (process.permissions.requireToolGateway || homeEdits) && process.executionPolicy != ExecutionPolicyTriage {
		// A callback must run before permission policy, even for approve-all sessions.
		if approval, ok := findConfigOptionByID(caps.ConfigOptions, compozyconfig.CopilotAllowAllOptionID); ok {
			if approval.CurrentValueID == sessionConfigValueOff {
				return false, nil
			}
			err := d.applySessionConfigOption(
				ctx,
				process,
				SessionConfigOptionSelection{ID: approval.ID, ValueID: sessionConfigValueOff},
			)
			return true, classifySessionModeRejection(sessionConfigValueOff, err)
		}
	}
	modeID, err := selectSessionMode(process, modes, permissions)
	if err != nil {
		return false, err
	}
	if modeID == "" {
		return false, nil
	}
	if configurable && strings.TrimSpace(option.CurrentValueID) == modeID {
		return false, nil
	}
	// Providers that advertise session modes receive session/set_mode; the mode
	// config option is the transport only for triage or when the mode is not one
	// of the advertised session modes.
	if configurable && (process.executionPolicy == ExecutionPolicyTriage ||
		!advertisesSessionMode(caps.SupportedModes, modeID)) {
		err := d.applySessionConfigOption(ctx, process, SessionConfigOptionSelection{ID: option.ID, ValueID: modeID})
		return true, classifySessionModeRejection(modeID, err)
	}

	_, err = process.sendControlRequest[acpsdk.SetSessionModeResponse](ctx,
		acpsdk.AgentMethodSessionSetMode,
		acpsdk.SetSessionModeRequest{
			SessionId: acpsdk.SessionId(process.SessionID),
			ModeId:    acpsdk.SessionModeId(modeID),
		},
	)
	if err != nil {
		return true, classifySessionModeRejection(modeID, err)
	}
	process.setConfigOptionCurrent(sessionConfigModeKey, modeID)
	return true, nil
}

func selectSessionMode(
	process *AgentProcess,
	modes []string,
	permissions compozyconfig.PermissionMode,
) (string, error) {
	provider := process.permissionModeProvider()
	if process.executionPolicy == ExecutionPolicyTriage {
		mode := triageReadOnlyMode(provider, modes)
		if mode == "" {
			return "", fmt.Errorf(
				"%w: provider %q offers no verified read-only mode; "+
					"configure agents.heartbeat.triage_provider with a read-only-capable provider",
				ErrTriageUnsupported, provider,
			)
		}
		return mode, nil
	}
	if !process.permissions.requireToolGateway {
		return process.permissions.providerMode(
			modes,
			permissions,
			process.toolGateway != nil,
			provider,
			process.reviewerMode,
		), nil
	}
	var mode string
	if process.permissions.guardsHomeEdits(permissions) {
		mode = homeCallbackMode(modes, provider)
	} else {
		mode = preferredSessionMode(modes, compozyconfig.PermissionModeApproveReads, true, provider, "")
	}
	if mode == "" {
		return "", fmt.Errorf(
			"%w: provider %q has no approval mode for a required tool hook",
			ErrPermissionDenied,
			provider,
		)
	}
	return mode, nil
}

// classifySessionModeRejection marks a provider refusal of the policy-derived mode, on either
// transport, as a structured config rejection that callers can map to actionable guidance.
// ErrSessionModeRejected keeps it distinguishable from a refused authored ACP option.
func classifySessionModeRejection(modeID string, err error) error {
	if err == nil || !isConfigRejectionCause(err) {
		return err
	}
	return fmt.Errorf("%w: %w: apply session mode %q: %w",
		ErrSessionConfigOptionRejected, ErrSessionModeRejected, modeID, err)
}

func advertisesSessionMode(modes []string, modeID string) bool {
	for _, mode := range modes {
		if strings.TrimSpace(mode) == modeID {
			return true
		}
	}
	return false
}

func (d *Driver) applySessionModel(
	ctx context.Context,
	process *AgentProcess,
	preferredModel string,
	waitForCatalog bool,
) (bool, error) {
	if ctx == nil || process == nil || process.conn == nil {
		return false, nil
	}
	modelID := strings.TrimSpace(preferredModel)
	if modelID == "" {
		return false, nil
	}

	option, err := d.awaitSessionModelOption(ctx, process, modelID, waitForCatalog)
	if err != nil {
		return false, err
	}
	if option.ReadOnly {
		return false, newNegotiationError(
			NegotiationCodeModelUnavailable,
			sessionConfigModelKey,
			modelID,
			option.ID,
			configOptionChoices(option),
			errModelConfigOptionReadOnly,
		)
	}
	if err := d.applySessionConfigOption(ctx, process, SessionConfigOptionSelection{
		ID:      option.ID,
		ValueID: modelID,
	}); err != nil {
		return true, newNegotiationError(
			NegotiationCodeModelUnavailable,
			sessionConfigModelKey,
			modelID,
			option.ID,
			configOptionChoices(option),
			err,
		)
	}
	return true, nil
}

// awaitSessionModelOption reads the model option from the current snapshot. During the
// fresh startup bind the provider may still be publishing its catalog in a later
// config_option_update, so that caller waits for a newer revision; runtime switches and
// inspection pass waitForCatalog false and reject against the snapshot they have.
func (d *Driver) awaitSessionModelOption(
	ctx context.Context,
	process *AgentProcess,
	modelID string,
	waitForCatalog bool,
) (SessionConfigOption, error) {
	options := process.CapsSnapshot().ConfigOptions
	option, ok := ModelConfigOption(options)
	if !ok {
		return SessionConfigOption{}, ValidateModelConfigValue(options, modelID)
	}
	if configOptionAllowsValue(option, modelID) {
		return option, nil
	}
	if !waitForCatalog || option.ReadOnly {
		// Discovery-only options never gain writable values after session/new.
		return SessionConfigOption{}, ValidateModelConfigValue(options, modelID)
	}

	budget := defaultModelCatalogBudget
	if d != nil && d.modelCatalogBudget > 0 {
		budget = d.modelCatalogBudget
	}
	deadline := time.Now().Add(budget)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		// Capture the revision before reading the snapshot: an update that lands
		// between the two is then already newer than the revision we wait on, so the
		// wait returns instead of blocking for the whole budget.
		since, _ := process.configRevisionAndChange()
		options = process.CapsSnapshot().ConfigOptions
		if announced, found := ModelConfigOption(options); found &&
			configOptionAllowsValue(announced, modelID) {
			return announced, nil
		}
		if err := waitForConfigRevision(ctx, process, since, remaining); err != nil {
			if errors.Is(err, errConfigSettleTimeout) {
				break
			}
			return SessionConfigOption{}, err
		}
	}

	// The budget elapsed without an announcement: the rejection is permanent, so
	// report it against the freshest catalog the provider did publish.
	options = process.CapsSnapshot().ConfigOptions
	option, ok = ModelConfigOption(options)
	if ok && configOptionAllowsValue(option, modelID) {
		return option, nil
	}
	return SessionConfigOption{}, ValidateModelConfigValue(options, modelID)
}

// ValidateModelConfigValue verifies that modelID is an exact advertised ACP model value.
func ValidateModelConfigValue(options []SessionConfigOption, modelID string) error {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return nil
	}
	option, ok := ModelConfigOption(options)
	if !ok {
		return newNegotiationError(
			NegotiationCodeModelUnavailable,
			sessionConfigModelKey,
			modelID,
			"",
			nil,
			errModelConfigOptionRequired,
		)
	}
	if configOptionAllowsValue(option, modelID) {
		return nil
	}
	return newNegotiationError(
		NegotiationCodeModelUnavailable,
		sessionConfigModelKey,
		modelID,
		option.ID,
		configOptionChoices(option),
		nil,
	)
}

// applySessionConfigOption applies one selection and confirms it through the shared
// wait, without replacing a concurrent provider observation.
func (d *Driver) applySessionConfigOption(
	ctx context.Context,
	process *AgentProcess,
	selection SessionConfigOptionSelection,
) error {
	// The confirmation wait lives here, in the path every selection uses, so model,
	// generic options and reasoning effort all survive a late config_option_update.
	apply := func(ctx context.Context) error {
		request, err := selection.request(acpsdk.SessionId(process.SessionID))
		if err != nil {
			return err
		}
		response, err := process.sendControlRequest[acpsdk.SetSessionConfigOptionResponse](ctx,
			acpsdk.AgentMethodSessionSetConfigOption,
			request,
		)
		if err != nil {
			return err
		}
		revision := process.configRevisionAfterResponse()
		process.setConfigOptionsResponse(sessionConfigOptionsFromSDK(response.ConfigOptions), revision)
		return nil
	}
	confirmed := func() bool {
		option, ok := findConfigOptionByID(process.CapsSnapshot().ConfigOptions, selection.ID)
		return ok && selection.matches(option)
	}
	if err := d.applyConfigOption(ctx, process, apply, confirmed); err != nil {
		if errors.Is(err, errConfigOptionUnconfirmed) {
			return fmt.Errorf(
				"acp: provider did not confirm config option %q: %w",
				selection.ID,
				err,
			)
		}
		return err
	}
	return nil
}

func preferredSessionMode(
	supported []string,
	permissions compozyconfig.PermissionMode,
	toolGatewayEnabled bool,
	provider, reviewerMode string,
) string {
	if len(supported) == 0 {
		return ""
	}

	lookup := make(map[string]string, len(supported))
	for _, mode := range supported {
		trimmed := strings.TrimSpace(mode)
		if trimmed == "" {
			continue
		}
		lookup[strings.ToLower(trimmed)] = trimmed
	}

	if permissions == compozyconfig.PermissionModeAuto {
		if reviewerMode != "" {
			if matched, ok := lookup[strings.ToLower(strings.TrimSpace(reviewerMode))]; ok &&
				!compozyconfig.IsUnrestrictedACPOption(provider, sessionConfigModeKey, matched) {
				return matched
			}
		}
		permissions = compozyconfig.PermissionModeApproveEdits
	}
	if permissions == compozyconfig.PermissionModeApproveAll ||
		permissions == compozyconfig.PermissionModeApproveEdits {
		for _, candidate := range sessionModeCandidates(permissions) {
			if matched, ok := lookup[strings.ToLower(candidate)]; ok {
				return matched
			}
		}
	}

	if toolGatewayEnabled {
		for _, candidate := range permissionGatewayModeCandidates() {
			if matched, ok := lookup[strings.ToLower(candidate)]; ok {
				return matched
			}
		}
	}

	for _, candidate := range sessionModeCandidates(permissions) {
		if matched, ok := lookup[strings.ToLower(candidate)]; ok {
			return matched
		}
	}
	return ""
}

func permissionGatewayModeCandidates() []string {
	return []string{
		clientDefaultKey,
		sessionModeAsk,
	}
}

func sessionModeCandidates(permissions compozyconfig.PermissionMode) []string {
	switch permissions {
	case compozyconfig.PermissionModeApproveAll:
		return []string{
			sessionModeAgent,
			"full-access",
			"full_access",
			sessionModeBypassPermissions,
			"bypass_permissions",
			"auto",
			"acceptEdits",
		}
	case compozyconfig.PermissionModeApproveEdits, compozyconfig.PermissionModeAuto:
		return []string{"acceptEdits", "accept-edits", "workspace-write", "accept_edits", "auto_edit"}
	case compozyconfig.PermissionModeApproveReads, compozyconfig.PermissionModeDenyAll:
		return []string{
			sessionModeReadOnly,
			sessionModeReadOnlyUnderscore,
			"readOnly",
			EventTypePlan,
			sessionModeAsk,
		}
	default:
		return nil
	}
}
