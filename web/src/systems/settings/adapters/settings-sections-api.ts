import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import {
  apiClient,
  apiClientFor,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";

import type {
  SettingsAttentionSection,
  SettingsAttentionFilter,
  SettingsAutomationSection,
  SettingsGeneralSection,
  SettingsHooksExtensionsSection,
  SettingsMutationResult,
  SettingsObservabilitySection,
  SettingsShellSection,
  SettingsSkillsFilter,
  SettingsSkillsSection,
  SettingsUpdateAttentionRequest,
  SettingsUpdateAttentionFilter,
  SettingsUpdateAutomationRequest,
  SettingsUpdateGeneralRequest,
  SettingsUpdateHooksExtensionsRequest,
  SettingsUpdateObservabilityRequest,
  SettingsUpdateApplyRequest,
  SettingsUpdateApplyResult,
  SettingsUpdateCancelResult,
  SettingsUpdateTargetSet,
  SettingsUpdateShellRequest,
  SettingsUpdateSkillsFilter,
  SettingsUpdateSkillsRequest,
  SettingsUpdateStatus,
} from "../types";
import {
  normalizeOptionalText,
  SettingsApiError,
  settingsApiErrorFromResponse,
  settingsErrorDetail,
  throwSettingsSaveTransportError,
} from "./settings-api-error";
import { normalizeSettingsLayerFilter } from "./settings-layer-filter";

export { getSettingsCmdPalette, updateSettingsCmdPalette } from "./settings-cmd-palette-api";
export { getSettingsPersona, updateSettingsPersona } from "./settings-persona-api";

function normalizeSettingsSkillsFilter(
  filter: SettingsSkillsFilter | SettingsUpdateSkillsFilter = {}
) {
  return {
    scope: filter.scope,
    workspace_id: normalizeOptionalText(filter.workspace_id),
    profile: normalizeOptionalText(filter.profile),
    agent_name: normalizeOptionalText(filter.agent_name),
  };
}

export async function getSettingsGeneral(signal?: AbortSignal): Promise<SettingsGeneralSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/general", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_general_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_general_settings({}, { locale: getLocale() })
  );
}

export async function updateSettingsGeneral(
  body: SettingsUpdateGeneralRequest,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/general", {
      body,
      signal,
    })
    .catch(throwSettingsSaveTransportError);
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_general_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_general_settings({}, { locale: getLocale() })
  );
}

export async function checkSettingsUpdate(signal?: AbortSignal): Promise<SettingsUpdateStatus> {
  const { data, error, response } = await apiClient.POST("/api/settings/update/check", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_check_for_updates({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_check_for_updates({}, { locale: getLocale() })
  );
}

export async function getSettingsUpdate(signal?: AbortSignal): Promise<SettingsUpdateStatus> {
  const { data, error, response } = await apiClient.GET("/api/settings/update", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_update_status({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_update_status({}, { locale: getLocale() })
  );
}

/**
 * Requests an apply for all eligible tracks. The daemon answers `accepted` + operation id
 * after durable acquisition, or a deterministic `blocked` naming the holder — it
 * never returns a terminal verdict it cannot yet know. Terminal truth arrives
 * through `getSettingsUpdate`, so callers must not treat a 200 as success.
 */
export async function applySettingsUpdate(
  body: SettingsUpdateApplyRequest,
  signal?: AbortSignal
): Promise<SettingsUpdateApplyResult> {
  const { data, error, response } = await apiClient.POST("/api/settings/update/apply", {
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_start_the_update({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  const result = requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_start_the_update({}, { locale: getLocale() })
  );
  if (!isSettingsUpdateTargetSet(result.targets)) {
    throw new SettingsApiError(
      m.settings_forms_failed_to_start_the_update_invalid_target_set({}, { locale: getLocale() }),
      response.status
    );
  }
  return { ...result, targets: result.targets };
}

function isSettingsUpdateTargetSet(value: unknown): value is SettingsUpdateTargetSet {
  if (!Array.isArray(value)) return false;
  if (value.length === 1) return value[0] === "runtime" || value[0] === "app";
  return value.length === 2 && value[0] === "runtime" && value[1] === "app";
}

/** Cancels a dormant operation only; a live executor lease declines with its holder. */
export async function cancelSettingsUpdate(
  signal?: AbortSignal
): Promise<SettingsUpdateCancelResult> {
  const { data, error, response } = await apiClient.POST("/api/settings/update/cancel", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_cancel_the_update({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_cancel_the_update({}, { locale: getLocale() })
  );
}

export async function getSettingsSkills(
  filter: SettingsSkillsFilter = {},
  signal?: AbortSignal
): Promise<SettingsSkillsSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/skills", {
    params: { query: normalizeSettingsSkillsFilter(filter) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_skills_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_skills_settings({}, { locale: getLocale() })
  );
}

export async function updateSettingsSkills(
  body: SettingsUpdateSkillsRequest,
  filter: SettingsUpdateSkillsFilter = {},
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/skills", {
      body,
      params: { query: normalizeSettingsSkillsFilter(filter) },
      signal,
    })
    .catch(throwSettingsSaveTransportError);
  if (apiRequestFailed(response, error)) {
    // Source validation answers with a coded body; keep it so the section can
    // render the daemon's own sentence and code instead of a status number.
    const detail = settingsErrorDetail(error);
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_skills_settings({}, { locale: getLocale() }),
      response,
      error,
      detail
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_skills_settings({}, { locale: getLocale() })
  );
}

export async function getSettingsAutomation(
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SettingsAutomationSection> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/settings/automation", {
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_automation_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_automation_settings({}, { locale: getLocale() })
  );
}

export async function updateSettingsAutomation(
  body: SettingsUpdateAutomationRequest,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/automation", {
      body,
      signal,
    })
    .catch(throwSettingsSaveTransportError);
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_automation_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_automation_settings({}, { locale: getLocale() })
  );
}

export async function getSettingsAttention(
  filter: SettingsAttentionFilter,
  signal?: AbortSignal
): Promise<SettingsAttentionSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/attention", {
    params: { query: normalizeSettingsLayerFilter(filter) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_attention_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_attention_settings({}, { locale: getLocale() })
  );
}

/** Typed PATCH: global delivery fields are required; profile-owned mutes are replaced when present. */
export async function updateSettingsAttention(
  body: SettingsUpdateAttentionRequest,
  filter: SettingsUpdateAttentionFilter,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/attention", {
      body,
      keepalive: true,
      params: { query: normalizeSettingsLayerFilter(filter) },
      signal,
    })
    .catch(throwSettingsSaveTransportError);
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_attention_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_attention_settings({}, { locale: getLocale() })
  );
}

export async function getSettingsShell(signal?: AbortSignal): Promise<SettingsShellSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/shell", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_shell_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_shell_settings({}, { locale: getLocale() })
  );
}

export async function updateSettingsShell(
  body: SettingsUpdateShellRequest,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient.PATCH("/api/settings/shell", {
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_shell_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_shell_settings({}, { locale: getLocale() })
  );
}

export async function getSettingsObservability(
  signal?: AbortSignal
): Promise<SettingsObservabilitySection> {
  const { data, error, response } = await apiClient.GET("/api/settings/observability", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_observability_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_observability_settings({}, { locale: getLocale() })
  );
}

export async function updateSettingsObservability(
  body: SettingsUpdateObservabilityRequest,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/observability", {
      body,
      signal,
    })
    .catch(throwSettingsSaveTransportError);
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_observability_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_observability_settings({}, { locale: getLocale() })
  );
}

export async function getSettingsHooksExtensions(
  signal?: AbortSignal
): Promise<SettingsHooksExtensionsSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/hooks-extensions", {
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_hooks_and_extensions_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_hooks_and_extensions_settings({}, { locale: getLocale() })
  );
}

export async function updateSettingsHooksExtensions(
  body: SettingsUpdateHooksExtensionsRequest,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/hooks-extensions", {
      body,
      signal,
    })
    .catch(throwSettingsSaveTransportError);
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_hooks_and_extensions_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_hooks_and_extensions_settings({}, { locale: getLocale() })
  );
}
