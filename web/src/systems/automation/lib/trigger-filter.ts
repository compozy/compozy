import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import type { AutomationTrigger } from "../types";

export type TriggerFilterEntry = readonly [path: string, value: string];

/** Normalized exact-match entries shared by trigger prose and Inspect projections. */
export function triggerFilterEntries(
  trigger: Pick<AutomationTrigger, "filter">
): TriggerFilterEntry[] {
  return Object.entries(trigger.filter ?? {}).flatMap(([rawPath, rawValue]) => {
    const path = rawPath.trim();
    const value = rawValue.trim();
    return path === "" || value === "" ? [] : [[path, value] as const];
  });
}

/** `data.stop_reason` → `stop reason`: the plain words for a filter path. */
export function humanizeFilterKey(key: string, locale = getLocale()): string {
  switch (key.replace(/^data\./, "")) {
    case "kind":
      return m.automation_filter_kind({}, { locale });
    case "scope":
      return m.automation_filter_scope({}, { locale });
    case "source":
      return m.automation_filter_source({}, { locale });
    case "workspace_id":
      return m.automation_filter_workspace_id({}, { locale });
    case "session_id":
      return m.automation_filter_session_id({}, { locale });
    case "session_name":
      return m.automation_filter_session_name({}, { locale });
    case "session_type":
      return m.automation_filter_session_type({}, { locale });
    case "agent_name":
      return m.automation_filter_agent_name({}, { locale });
    case "state":
      return m.automation_filter_state({}, { locale });
    case "workspace":
      return m.automation_filter_workspace({}, { locale });
    case "acp_session_id":
      return m.automation_filter_acp_session_id({}, { locale });
    case "created_at":
      return m.automation_filter_created_at({}, { locale });
    case "updated_at":
      return m.automation_filter_updated_at({}, { locale });
    case "stop_reason":
      return m.automation_filter_stop_reason({}, { locale });
    case "stop_detail":
      return m.automation_filter_stop_detail({}, { locale });
    case "hook_name":
      return m.automation_filter_hook_name({}, { locale });
    case "hook_event":
      return m.automation_filter_hook_event({}, { locale });
    case "hook_source":
      return m.automation_filter_hook_source({}, { locale });
    case "hook_mode":
      return m.automation_filter_hook_mode({}, { locale });
    case "hook_outcome":
      return m.automation_filter_hook_outcome({}, { locale });
    case "dispatch_depth":
      return m.automation_filter_dispatch_depth({}, { locale });
    case "required":
      return m.automation_filter_required({}, { locale });
    case "recorded_at":
      return m.automation_filter_recorded_at({}, { locale });
    case "error":
      return m.automation_filter_error({}, { locale });
    case "payload":
      return m.automation_filter_payload({}, { locale });
    case "endpoint":
      return m.automation_filter_endpoint({}, { locale });
    case "endpoint_slug":
      return m.automation_filter_endpoint_slug({}, { locale });
    case "webhook_id":
      return m.automation_filter_webhook_id({}, { locale });
    case "timestamp":
      return m.automation_filter_timestamp({}, { locale });
    case "action":
      return m.automation_filter_action({}, { locale });
  }
  return key.replace(/^data\./, "").replaceAll(/[._]/g, " ");
}
