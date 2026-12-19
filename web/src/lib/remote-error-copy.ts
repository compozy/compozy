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

const REMOTE_SCOPE_LABELS: Readonly<Record<string, string>> = {
  get "sessions:operate"() {
    return m.web_core_operating_sessions();
  },
  get "terminal:operate"() {
    return m.web_core_terminals();
  },
  get "files:read"() {
    return m.web_core_reading_files();
  },
  get "files:write"() {
    return m.web_core_writing_files();
  },
  get "tasks:operate"() {
    return m.web_core_operating_tasks();
  },
  get "settings:write"() {
    return m.web_core_changing_settings();
  },
  get "remote:admin"() {
    return m.web_core_remote_administration();
  },
};

const STATIC_REMOTE_REJECTIONS: Readonly<Record<string, RemoteRejectionCopy>> = {
  remote_entitlement_unavailable: {
    get title() {
      return m.web_core_remote_access_paused();
    },
    get detail() {
      return m.web_core_your_pro_plan_ended_running_agents_keep_running();
    },
  },
  plan_required: {
    get title() {
      return m.web_core_pro_plan_required();
    },
    get detail() {
      return m.web_core_upgrade_to_pro_in_settings_account_to_use();
    },
  },
  device_revoked: {
    get title() {
      return m.web_core_this_device_was_revoked();
    },
    get detail() {
      return m.web_core_sign_in_again_in_settings_account_to_reconnect();
    },
  },
  device_pending_approval: {
    get title() {
      return m.web_core_waiting_for_device_approval();
    },
    get detail() {
      return m.web_core_approve_this_device_from_an_admin_device_in();
    },
  },
  device_not_approved: {
    get title() {
      return m.web_core_this_device_isnt_approved();
    },
    get detail() {
      return m.web_core_approve_this_device_from_an_admin_device_in();
    },
  },
  route_not_remote: {
    get title() {
      return m.web_core_not_available_remotely();
    },
    get detail() {
      return m.web_core_this_action_can_only_run_directly_on_that();
    },
  },
  remote_bridge_not_transitive: {
    get title() {
      return m.web_core_nested_remote_access_isnt_allowed();
    },
    get detail() {
      return m.web_core_connect_directly_to_that_computer_from_your_controller();
    },
  },
  remote_bridge_browser_denied: {
    get title() {
      return m.web_core_not_available_from_a_browser();
    },
    get detail() {
      return m.web_core_open_compozyos_on_a_desktop_or_cli_controller();
    },
  },
  claim_token_not_remote: {
    get title() {
      return m.web_core_sign_in_link_must_run_locally();
    },
    get detail() {
      return m.web_core_complete_this_sign_in_directly_on_that_computer();
    },
  },
  tool_not_forwardable: {
    get title() {
      return m.web_core_tool_cant_run_remotely();
    },
    get detail() {
      return m.web_core_this_tool_only_runs_on_the_computer_hosting();
    },
  },
  tool_forward_denied: {
    get title() {
      return m.web_core_remote_tool_blocked();
    },
    get detail() {
      return m.web_core_this_device_doesnt_have_permission_to_run_that();
    },
  },
  remote_caller_override_forbidden: {
    get title() {
      return m.web_core_caller_identity_override_rejected();
    },
    get detail() {
      return m.web_core_remote_requests_always_run_under_your_signed_in();
    },
  },
  computer_not_owned: {
    get title() {
      return m.web_core_computer_doesnt_belong_to_this_account();
    },
    get detail() {
      return m.web_core_check_that_both_computers_are_signed_in_to();
    },
  },
};

export function isRemoteRejectionCode(code: string | null | undefined): boolean {
  if (!code) return false;
  return code === "remote_scope_denied" || Object.hasOwn(STATIC_REMOTE_REJECTIONS, code);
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
  details?: Readonly<Record<string, unknown>> | null
): RemoteRejectionCopy | null {
  if (!code) return null;
  if (code === "remote_scope_denied") {
    const rawScope = details && typeof details.scope === "string" ? details.scope.trim() : "";
    const label = rawScope ? REMOTE_SCOPE_LABELS[rawScope] : undefined;
    if (label) {
      return {
        title:
          rawScope === "terminal:operate"
            ? m.web_core_terminals_denied()
            : m.web_core_scope_denied({ label }),
        detail: m.web_core_ask_an_admin_device_to_enable_raw_scope({ raw_scope: rawScope }),
      };
    }
    return {
      title: m.web_core_permission_denied_on_this_computer(),
      detail: rawScope
        ? m.web_core_ask_an_admin_device_to_enable_raw_scope({ raw_scope: rawScope })
        : m.web_core_ask_an_admin_device_to_enable_this_permission(),
    };
  }
  return Object.hasOwn(STATIC_REMOTE_REJECTIONS, code)
    ? (STATIC_REMOTE_REJECTIONS[code] ?? null)
    : null;
}

export function remoteRejectionMessage(
  code: string | null | undefined,
  fallback: string,
  details?: Readonly<Record<string, unknown>> | null
): string {
  const copy = remoteRejectionCopy(code, details);
  if (!copy) return fallback;
  return copy.detail ? `${copy.title}. ${copy.detail}` : copy.title;
}
