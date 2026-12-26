import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";

type DaemonCatalog = typeof import("@compozy/i18n/messages/daemon_errors");
let daemon: DaemonCatalog | undefined;
let pendingCatalog: Promise<DaemonCatalog> | undefined;

/** A text that is only a code, such as `profile_archived`. */
const CODE_TEXT = /^[a-z][a-z0-9]*(?:_[a-z0-9]+)+$/;

/** A body that stops in the middle must not hold the response. */
const BODY_TIMEOUT_MS = 1_000;

interface DaemonFailure {
  code?: string;
  detail?: string;
  /** The provider wrote the text. */
  provider: boolean;
}

/** The trimmed text of one field, or undefined when the field has no text. */
export function errorText(value: unknown, key: string): string | undefined {
  if (value == null || typeof value !== "object") return undefined;
  const candidate: unknown = Reflect.get(value, key);
  if (typeof candidate !== "string") return undefined;
  const normalized = candidate.trim();
  return normalized === "" ? undefined : normalized;
}

/** The provider wrote the text of this failure, so the web app does not replace it. */
export function hasProviderError(value: object): boolean {
  const provider: unknown = Reflect.get(value, "provider_error");
  return provider != null && provider !== "";
}

/**
 * Reads each body that the daemon sends for a failure: `{error, code}`, `{error: {code, message}}`,
 * `{code, message}` and `{error: "<code>", message}`.
 */
function daemonFailure(body: object): DaemonFailure {
  const envelope: unknown = Reflect.get(body, "error");
  const source = envelope !== null && typeof envelope === "object" ? envelope : body;
  const error = errorText(source, "error");
  const message = errorText(source, "message");
  const sentinel = error && CODE_TEXT.test(error) ? error : undefined;
  // Older computers wrap a missing worktree in the resume error without a separate code.
  const detail = sentinel ? (message ?? error) : (error ?? message);
  const missing = detail?.endsWith(": worktree_missing") || detail === "worktree_missing";
  return {
    code: missing
      ? "worktree_missing"
      : (errorText(source, "code") ?? errorText(body, "code") ?? sentinel),
    detail,
    provider: hasProviderError(body) || hasProviderError(source),
  };
}

/**
 * The text after the code when the daemon sends machine text, such as `profile_archived` or
 * `source_unreachable: timeout`. Returns undefined for a sentence.
 */
function machineCause(detail: string | undefined, code: string): string | undefined {
  if (detail === undefined || CODE_TEXT.test(detail)) return "";
  const parts = detail.split(": ");
  const index = parts.indexOf(code);
  return index === -1 ? undefined : parts.slice(index + 1).join(": ");
}

async function needsCatalog(response: Response): Promise<boolean> {
  if (getLocale() !== "en") return true;
  // The reader of a 504 has its own time limit, because that body can stop in the middle.
  if (response.status === 504) return false;
  // The daemon writes English sentences. English needs the catalog only for machine text.
  try {
    const copy = response.clone().body?.pipeThrough(new TransformStream<Uint8Array, Uint8Array>(), {
      signal: AbortSignal.timeout(BODY_TIMEOUT_MS),
    });
    const body: unknown = await new Response(copy).json();
    if (body === null || typeof body !== "object") return false;
    const { code, detail, provider } = daemonFailure(body);
    return !provider && code !== undefined && machineCause(detail, code) !== undefined;
  } catch {
    return false;
  }
}

/** Loads the error sentences before an adapter reads the failed response. */
export async function loadDaemonErrors(response: Response): Promise<void> {
  if (daemon || !(await needsCatalog(response))) return;
  // The adapters read error messages synchronously as soon as fetch resolves.
  try {
    pendingCatalog ??= import("@compozy/i18n/messages/daemon_errors");
    daemon = await pendingCatalog;
  } catch {
    // Preserve the original response if the chunk is unavailable. Retry on the next error.
    pendingCatalog = undefined;
  }
}

function isDaemonMessage(catalog: DaemonCatalog, key: string): key is keyof DaemonCatalog {
  return Object.hasOwn(catalog, key);
}

/** The code that the daemon puts after `source_unreachable`, with the sentence for each one. */
const sourceCauses: Readonly<Record<string, keyof DaemonCatalog>> = {
  repository_not_found: "daemon_errors_source_unreachable_detail_repository",
  authentication_required: "daemon_errors_source_unreachable_detail_authentication",
  ref_not_found: "daemon_errors_source_unreachable_detail_ref",
  host_unreachable: "daemon_errors_source_unreachable_detail_host",
};

/** Codes for a group of failures. The person needs the cause to make the correction. */
const causeCodes: ReadonlySet<keyof DaemonCatalog> = new Set<keyof DaemonCatalog>([
  "daemon_errors_agent_draft_failed",
  "daemon_errors_browser_incognito_persistence_denied",
  "daemon_errors_browser_profile_runtime_conflict",
  "daemon_errors_browser_result_too_large",
  "daemon_errors_browser_unsupported_platform",
  "daemon_errors_client_placeholder_invalid",
  "daemon_errors_component_props_invalid",
  "daemon_errors_config_apply_unsupported",
  "daemon_errors_config_invalid",
  "daemon_errors_config_partial_failure",
  "daemon_errors_config_validate_failed",
  "daemon_errors_definition_invalid",
  "daemon_errors_derive_first_prompt_failed",
  "daemon_errors_disk_write_failed",
  "daemon_errors_extension_agent_conflict",
  "daemon_errors_extension_agent_plugin_manifest_invalid",
  "daemon_errors_extension_agent_plugin_schema_unsupported",
  "daemon_errors_extension_dependencies_required",
  "daemon_errors_extension_dependency_graph_invalid",
  "daemon_errors_extension_dependency_in_use",
  "daemon_errors_extension_enable_failed",
  "daemon_errors_extension_env_binding_dangling",
  "daemon_errors_extension_env_binding_invalid",
  "daemon_errors_extension_env_binding_undeclared",
  "daemon_errors_extension_in_use",
  "daemon_errors_extension_input_invalid",
  "daemon_errors_extension_inputs_required",
  "daemon_errors_extension_install_failed",
  "daemon_errors_extension_mcp_server_unhealthy",
  "daemon_errors_extension_restore_failed",
  "daemon_errors_extension_update_failed",
  "daemon_errors_extension_update_version_unknown",
  "daemon_errors_forge_error",
  "daemon_errors_heartbeat_allow_writes_unknown_tool",
  "daemon_errors_heartbeat_check_ins_invalid",
  "daemon_errors_heartbeat_invalid",
  "daemon_errors_heartbeat_reserved_section",
  "daemon_errors_heartbeat_source_invalid_id",
  "daemon_errors_heartbeat_source_ref_invalid",
  "daemon_errors_heartbeat_unsupported_field",
  "daemon_errors_heartbeat_wake_error",
  "daemon_errors_invalid_active_days",
  "daemon_errors_invalid_computer_request",
  "daemon_errors_invalid_cwd",
  "daemon_errors_invalid_input",
  "daemon_errors_invalid_loop_execution_query",
  "daemon_errors_invalid_plugin",
  "daemon_errors_invalid_remote_request",
  "daemon_errors_invalid_request",
  "daemon_errors_invalid_required_read_spec",
  "daemon_errors_invalid_view",
  "daemon_errors_isolation_failed",
  "daemon_errors_load_failed",
  "daemon_errors_loop_config_invalid",
  "daemon_errors_marketplace_not_a_marketplace",
  "daemon_errors_marketplace_source_error",
  "daemon_errors_marketplace_source_not_found",
  "daemon_errors_mcp_reload_failed",
  "daemon_errors_mcp_server_unavailable",
  "daemon_errors_move_clone_failed",
  "daemon_errors_move_nested_repo_dirty",
  "daemon_errors_move_policy_unsupported",
  "daemon_errors_move_writer_stop_failed",
  "daemon_errors_no_eligible_computer",
  "daemon_errors_per_run_materialization_failed",
  "daemon_errors_probe_failed",
  "daemon_errors_profile_identity_invalid",
  "daemon_errors_profile_input_invalid",
  "daemon_errors_request_validation_failed",
  "daemon_errors_role_resolution_failed",
  "daemon_errors_runtime_unpinned",
  "daemon_errors_session_config_option_rejected",
  "daemon_errors_session_input_invalid",
  "daemon_errors_shell_config_invalid",
  "daemon_errors_soul_invalid",
  "daemon_errors_source_exit_nonzero",
  "daemon_errors_source_extension_failed",
  "daemon_errors_source_output_invalid",
  "daemon_errors_source_params_invalid",
  "daemon_errors_source_unreachable",
  "daemon_errors_ssh_install_download_failed",
  "daemon_errors_start_input_invalid",
  "daemon_errors_start_input_mapping_invalid",
  "daemon_errors_terminal_interactive_unavailable",
  "daemon_errors_timeout_out_of_range",
  "daemon_errors_tool_backend_failed",
  "daemon_errors_tool_conflict",
  "daemon_errors_tool_denied",
  "daemon_errors_tool_invalid_input",
  "daemon_errors_tool_not_found",
  "daemon_errors_tool_unavailable",
  "daemon_errors_unsupported_field",
  "daemon_errors_view_error",
  "daemon_errors_workspace_config_invalid",
  "daemon_errors_worktree_config_invalid",
  "daemon_errors_worktree_denied_by_hook",
  "daemon_errors_worktree_removal_failed",
]);

/**
 * Writes a failure in the language of the user. A known code has one complete sentence. The
 * daemon's own text stays for an unknown code, a provider failure and English.
 */
export function localizedDaemonError(
  code: string | undefined,
  detail: string | undefined,
  provider = false
): string | undefined {
  if (provider || !code) return detail;
  const locale = getLocale();
  const machine = machineCause(detail, code);
  if (locale === "en" && machine === undefined) return detail;
  const key = `daemon_errors_${code}`;
  if (!daemon || !isDaemonMessage(daemon, key)) return detail;
  const summary = daemon[key]({}, { locale });
  const cause = machine ?? detail;
  if (!cause || cause === daemon[key]({}, { locale: "en" })) return summary;
  const [causeCode = ""] = cause.split(": ");
  const sourceCause =
    key === "daemon_errors_source_unreachable" && Object.hasOwn(sourceCauses, causeCode)
      ? sourceCauses[causeCode]
      : undefined;
  if (sourceCause) return daemon[sourceCause]({}, { locale });
  // A validation code can have one sentence for each of its fixed causes.
  for (const variant of Object.keys(daemon)) {
    if (
      variant.startsWith(`${key}_detail_`) &&
      isDaemonMessage(daemon, variant) &&
      cause === daemon[variant]({}, { locale: "en" })
    ) {
      return daemon[variant]({}, { locale });
    }
  }
  return causeCodes.has(key)
    ? m.web_core_error_with_details({ summary, detail: cause }, { locale })
    : summary;
}

/** Decodes a failed daemon body into the sentence that the user reads. */
export function daemonErrorMessage(body: object): string | undefined {
  const { code, detail, provider } = daemonFailure(body);
  return localizedDaemonError(code, detail, provider);
}
