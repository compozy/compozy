import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
/**
 * Human-readable copy for every remote-scope and remote-boundary rejection
 * returned by the controller bridge or a remote host (`_dx.md`, `_uiux.md`).
 *
 * Every rejection renders localized text rather than raw JSON or machine codes.
 */

export interface RemoteRejectionCopy {
  title: string;
  detail: string;
}

const REMOTE_SCOPE_LABELS = (locale: Locale): Readonly<Record<string, string>> => ({
  get "sessions:operate"() {
    return m.web_core_operating_sessions({}, { locale });
  },
  get "terminal:operate"() {
    return m.web_core_terminals({}, { locale });
  },
  get "browsers:read"() {
    return m.web_core_reading_browser_pages({}, { locale });
  },
  get "browsers:operate"() {
    return m.web_core_operating_browser_pages({}, { locale });
  },
  get "files:read"() {
    return m.web_core_reading_files({}, { locale });
  },
  get "files:write"() {
    return m.web_core_writing_files({}, { locale });
  },
  get "tasks:operate"() {
    return m.web_core_operating_tasks({}, { locale });
  },
  get "settings:write"() {
    return m.web_core_changing_settings({}, { locale });
  },
  get "remote:admin"() {
    return m.web_core_remote_administration({}, { locale });
  },
});

const STATIC_REMOTE_REJECTIONS = (
  locale: Locale
): Readonly<Record<string, RemoteRejectionCopy>> => ({
  remote_entitlement_unavailable: {
    get title() {
      return m.web_core_remote_access_paused({}, { locale });
    },
    get detail() {
      return m.web_core_your_pro_plan_ended_running_agents_keep_running({}, { locale });
    },
  },
  plan_required: {
    get title() {
      return m.web_core_pro_plan_required({}, { locale });
    },
    get detail() {
      return m.web_core_upgrade_to_pro_in_settings_account_to_use({}, { locale });
    },
  },
  device_revoked: {
    get title() {
      return m.web_core_this_device_was_revoked({}, { locale });
    },
    get detail() {
      return m.web_core_sign_in_again_in_settings_account_to_reconnect({}, { locale });
    },
  },
  device_pending_approval: {
    get title() {
      return m.web_core_waiting_for_device_approval({}, { locale });
    },
    get detail() {
      return m.web_core_approve_this_device_from_an_admin_device_in({}, { locale });
    },
  },
  device_not_approved: {
    get title() {
      return m.web_core_this_device_isnt_approved({}, { locale });
    },
    get detail() {
      return m.web_core_approve_this_device_from_an_admin_device_in({}, { locale });
    },
  },
  route_not_remote: {
    get title() {
      return m.web_core_not_available_remotely({}, { locale });
    },
    get detail() {
      return m.web_core_this_action_can_only_run_directly_on_that({}, { locale });
    },
  },
  remote_bridge_not_transitive: {
    get title() {
      return m.web_core_nested_remote_access_isnt_allowed({}, { locale });
    },
    get detail() {
      return m.web_core_connect_directly_to_that_computer_from_your_controller({}, { locale });
    },
  },
  remote_bridge_browser_denied: {
    get title() {
      return m.web_core_not_available_from_a_browser({}, { locale });
    },
    get detail() {
      return m.web_core_open_compozyos_on_a_desktop_or_cli_controller({}, { locale });
    },
  },
  claim_token_not_remote: {
    get title() {
      return m.web_core_sign_in_link_must_run_locally({}, { locale });
    },
    get detail() {
      return m.web_core_complete_this_sign_in_directly_on_that_computer({}, { locale });
    },
  },
  tool_not_forwardable: {
    get title() {
      return m.web_core_tool_cant_run_remotely({}, { locale });
    },
    get detail() {
      return m.web_core_this_tool_only_runs_on_the_computer_hosting({}, { locale });
    },
  },
  tool_forward_denied: {
    get title() {
      return m.web_core_remote_tool_blocked({}, { locale });
    },
    get detail() {
      return m.web_core_this_device_doesnt_have_permission_to_run_that({}, { locale });
    },
  },
  remote_caller_override_forbidden: {
    get title() {
      return m.web_core_caller_identity_override_rejected({}, { locale });
    },
    get detail() {
      return m.web_core_remote_requests_always_run_under_your_signed_in({}, { locale });
    },
  },
  computer_not_owned: {
    get title() {
      return m.web_core_computer_doesnt_belong_to_this_account({}, { locale });
    },
    get detail() {
      return m.web_core_check_that_both_computers_are_signed_in_to({}, { locale });
    },
  },
});

export function isRemoteRejectionCode(
  code: string | null | undefined,
  locale: Locale = getLocale()
): boolean {
  if (!code) return false;
  return code === "remote_scope_denied" || Object.hasOwn(STATIC_REMOTE_REJECTIONS(locale), code);
}

/** Extracts string `details` fields from a daemon/bridge error body, if present. */
export function apiErrorDetails(error: unknown): Readonly<Record<string, string>> | undefined {
  if (error == null || typeof error !== "object") return undefined;
  const candidate = Reflect.get(error, "details");
  if (candidate == null || typeof candidate !== "object") return undefined;
  const result: Record<string, string> = {};
  let hasEntry = false;
  for (const [key, value] of Object.entries(candidate as Record<string, unknown>)) {
    if (typeof value === "string" && value.trim() !== "") {
      result[key] = value;
      hasEntry = true;
    }
  }
  return hasEntry ? Object.freeze(result) : undefined;
}

export function remoteRejectionCopy(
  code: string | null | undefined,
  details?: Readonly<Record<string, unknown>> | null,
  locale: Locale = getLocale()
): RemoteRejectionCopy | null {
  if (!code) return null;
  if (code === "remote_scope_denied") {
    const rawScope = details && typeof details.scope === "string" ? details.scope.trim() : "";
    const label = rawScope ? REMOTE_SCOPE_LABELS(locale)[rawScope] : undefined;
    if (label) {
      return {
        title:
          rawScope === "terminal:operate"
            ? m.web_core_terminals_denied({}, { locale })
            : m.web_core_scope_denied({ label }, { locale }),
        detail: m.web_core_ask_an_admin_device_to_enable_raw_scope(
          { raw_scope: rawScope },
          { locale }
        ),
      };
    }
    return {
      title: m.web_core_permission_denied_on_this_computer({}, { locale }),
      detail: rawScope
        ? m.web_core_ask_an_admin_device_to_enable_raw_scope({ raw_scope: rawScope }, { locale })
        : m.web_core_ask_an_admin_device_to_enable_this_permission({}, { locale }),
    };
  }
  return Object.hasOwn(STATIC_REMOTE_REJECTIONS(locale), code)
    ? (STATIC_REMOTE_REJECTIONS(locale)[code] ?? null)
    : null;
}

export function remoteRejectionMessage(
  code: string | null | undefined,
  fallback: string,
  details?: Readonly<Record<string, unknown>> | null,
  locale: Locale = getLocale()
): string {
  const copy = remoteRejectionCopy(code, details, locale);
  if (!copy) return fallback;
  return copy.detail ? `${copy.title}. ${copy.detail}` : copy.title;
}
