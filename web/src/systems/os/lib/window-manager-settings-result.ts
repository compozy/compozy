import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { z } from "zod";

const applySchema = z.object({
  applied: z.boolean(),
  lifecycle: z.enum([
    "live",
    "live-add",
    "live-remove-if-unused",
    "restart-required",
    "session-rebind",
  ]),
  apply_record_id: z.string(),
  active_generation: z.number().int(),
  active_config_hash: z.string(),
  next_action: z.enum(["none", "restart-daemon", "new-session", "retry"]),
  restart_required: z.boolean().optional(),
  warnings: z.array(z.string()).optional(),
  partial_failures: z
    .array(
      z.object({
        subsystem: z.string(),
        diagnostic: z.object({ title: z.string(), message: z.string() }),
      })
    )
    .optional(),
  skipped: z.boolean().optional(),
  skipped_reason: z.string().optional(),
});

export type WindowManagerSettingsApply = z.infer<typeof applySchema>;

/** Validate the daemon receipt before any caller interprets HTTP success as live application. */
export function parseWindowManagerSettingsApply(value: unknown): WindowManagerSettingsApply {
  return applySchema.parse(value);
}

/** Describe persisted state separately from application failure or a pending operator action. */
export function windowManagerApplyMessage(
  result: WindowManagerSettingsApply,
  locale: Locale = getLocale()
): string {
  if (result.partial_failures?.length || result.next_action === "retry") {
    const details = [
      ...(result.partial_failures?.map(failure => failure.diagnostic.message) ?? []),
      ...(result.warnings ?? []),
    ].join(" · ");
    const action =
      result.next_action === "restart-daemon" || result.restart_required
        ? m.shell_commands_restart_compozy_os_to_apply({}, { locale })
        : result.next_action === "new-session"
          ? m.shell_commands_start_a_new_session_to_apply({}, { locale })
          : m.shell_commands_resolve_the_problem_and_retry({}, { locale });
    return m.shell_commands_settings_saved_but_apply_failed(
      {
        value: details ? `${details} ` : "",
        action,
      },
      { locale }
    );
  }
  if (result.restart_required || result.next_action === "restart-daemon") {
    return m.shell_commands_settings_saved_restart_compozy_os_to_apply({}, { locale });
  }
  if (result.next_action === "new-session")
    return m.shell_commands_settings_saved_new_sessions_use_this_config({}, { locale });
  if (result.skipped) return m.shell_commands_no_config_changes_detected({}, { locale });
  if (!result.applied) {
    const details = result.warnings?.join(" · ");
    return m.shell_commands_settings_saved_but_not_applied_retry_to_apply(
      {
        value: details ? `${details} ` : "",
      },
      { locale }
    );
  }
  return m.shell_commands_settings_saved_and_applied({}, { locale });
}

/** Identify failed or unverified live application while allowing explicit deferred actions. */
export function windowManagerApplyFailed(result: WindowManagerSettingsApply): boolean {
  return (
    Boolean(result.partial_failures?.length) ||
    result.next_action === "retry" ||
    (!result.applied &&
      !result.skipped &&
      !result.restart_required &&
      result.next_action === "none")
  );
}
