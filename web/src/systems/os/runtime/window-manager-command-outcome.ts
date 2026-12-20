import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { WindowManagerApiError } from "../adapters/window-manager-api";
import type {
  WindowManagerCommandInput,
  WindowManagerCommandResult,
  WindowManagerDiagnosticPayload,
} from "../lib/window-manager-types";
import { windowManagerStore, type WindowManagerBinding } from "../stores/window-manager-store";

/**
 * How a dispatched command's result or failure reaches the interaction store.
 *
 * Kept apart from the runtime that dispatches: this half owns only the vocabulary
 * the surface reads — completed, failed, conflicted, unavailable — and says nothing
 * about queueing, snapshots, or the cache. Every entry takes what it needs as an
 * argument. Command inputs stay explicit; event emission remains centralized
 * through the window-manager store.
 */

/**
 * Plain-language notices for daemon refusals that arrive as a bare error code.
 * The daemon speaks in codes; the shell's status pill speaks to a person.
 */
const REFUSAL_NOTICES = (locale: Locale): Readonly<Record<string, string>> => ({
  get window_manager_revision_conflict() {
    return m.shell_commands_layout_changed_elsewhere_refreshed({}, { locale });
  },
  get window_manager_invalid_command() {
    return m.shell_commands_that_arrangement_isnt_possible_here({}, { locale });
  },
  get window_manager_invalid_topology() {
    return m.shell_commands_that_arrangement_isnt_possible_here({}, { locale });
  },
  get window_manager_window_pinned() {
    return m.shell_commands_unpin_the_window_first({}, { locale });
  },
  get window_manager_final_desktop() {
    return m.shell_commands_the_last_desktop_stays({}, { locale });
  },
  get window_manager_history_boundary() {
    return m.shell_commands_nothing_left_to_undo_or_redo({}, { locale });
  },
  get window_manager_unavailable() {
    return m.shell_commands_the_saved_window_layout_is_unavailable({}, { locale });
  },
  get window_manager_slow_consumer() {
    return m.shell_commands_the_live_layout_fell_behind_reconnecting({}, { locale });
  },
});

function commandDiagnostic(
  error: unknown,
  locale: Locale = getLocale()
): WindowManagerDiagnosticPayload {
  if (error instanceof WindowManagerApiError && error.payload?.diagnostics[0]) {
    return error.payload.diagnostics[0];
  }
  if (error instanceof WindowManagerApiError) {
    const code = error.payload?.code ?? "command_failed";
    return {
      code,
      path: null,
      message:
        REFUSAL_NOTICES(locale)[code] ??
        m.shell_commands_couldnt_change_the_window_layout({}, { locale }),
    };
  }
  // Transport errors carry engineer text; the status pill only speaks plain language.
  return {
    code: "command_failed",
    path: null,
    message: m.shell_commands_couldnt_change_the_window_layout({}, { locale }),
  };
}

/** Reports a command the daemon applied, carrying its first advisory if any. */
export function reportCommandCompleted(
  requestId: string,
  result: WindowManagerCommandResult,
  binding: WindowManagerBinding
): void {
  const firstDiagnostic = result.diagnostics[0];
  windowManagerStore.trigger.commandCompleted({
    commandId: requestId,
    ...(firstDiagnostic
      ? {
          diagnostic: {
            code: firstDiagnostic.code,
            message: firstDiagnostic.message,
            severity: "warning" as const,
            field: firstDiagnostic.path,
          },
        }
      : {}),
    binding,
  });
}

/**
 * Reports a refused command.
 *
 * A revision conflict is a distinct state, not a generic failure: the surface stays
 * read-only until the operator resolves it, so it is recorded with the revisions
 * that disagreed rather than collapsed into an error message.
 */
export function reportCommandRefused(
  requestId: string,
  error: unknown,
  expectedRevision: number,
  binding: WindowManagerBinding,
  locale: Locale = getLocale()
): void {
  const diagnostic = commandDiagnostic(error, locale);
  const storeDiagnostic = {
    code: diagnostic.code,
    message: diagnostic.message,
    severity: "error" as const,
    field: diagnostic.path,
  };
  if (
    error instanceof WindowManagerApiError &&
    error.status === 409 &&
    error.payload?.currentRevision !== null
  ) {
    windowManagerStore.trigger.conflictRecorded({
      conflict: {
        commandId: requestId,
        expectedRevision,
        currentRevision: error.payload?.currentRevision ?? expectedRevision,
      },
      diagnostic: storeDiagnostic,
      binding,
    });
    return;
  }
  windowManagerStore.trigger.commandFailed({
    commandId: requestId,
    diagnostic: storeDiagnostic,
    binding,
  });
}

/** States that this browser cannot command windows until it reconnects. */
export function reportClientUnavailable(locale: Locale = getLocale()): void {
  windowManagerStore.trigger.diagnosticReported({
    diagnostic: {
      code: "client_unavailable",
      message: m.shell_commands_window_commands_are_unavailable_until_this_browser_reconnects(
        {},
        { locale }
      ),
      severity: "warning",
      field: null,
    },
  });
}

/**
 * Drops the optimistic transition of a failed `desktop.switch`, but only when the
 * live intent still targets this command's desktop — a newer queued switch may have
 * replaced it.
 */
export function clearSwitchTransition(
  command: WindowManagerCommandInput,
  binding: WindowManagerBinding
): void {
  if (command.commandId !== "desktop.switch") return;
  const target = command.payload.desktop_id;
  if (typeof target !== "string") return;
  windowManagerStore.trigger.transitionIntentRejected({ binding, toDesktopId: target });
}
