import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
/**
 * Surface words for the terminal.
 *
 * The plain-language register is part of the design contract: machine truth
 * always survives as demoted mono beside the human words, never as the primary
 * label. `project` is the surface alias for a workspace, per the glossary.
 */

import { remoteRejectionCopy } from "@/lib/remote-error-copy";

import type {
  TerminalApproval,
  TerminalDetectedBy,
  TerminalExit,
  TerminalInputOutcome,
} from "../types";

/** Human sentence + the machine value that proves it. */
export interface TerminalOutcomeCopy {
  label: string;
  /** Rendered as demoted mono next to the label. */
  code: string;
  tone: "success" | "neutral";
  /** Outline plate for stopped/ended — never a filled warning. */
  hollow: boolean;
  /** Present only when the machine value alone would leave a reader guessing. */
  note?: string;
}

/**
 * How a run ended. Only zero earns colour — a failing test run is information,
 * not an emergency — and a cause the daemon could not verify stays unknown.
 */
export function terminalExitCopy(
  exit: {
    cause: TerminalExit["cause"];
    code?: number | null;
    signal?: string | null;
  },
  locale = getLocale()
): TerminalOutcomeCopy {
  if (exit.cause === "signaled") {
    return {
      label: m.terminal_stopped({}, { locale }),
      code: `signal ${exit.signal ?? "unknown"}`,
      tone: "neutral",
      hollow: true,
    };
  }
  if (exit.cause === "unknown" || exit.code === null || exit.code === undefined) {
    return {
      label: m.terminal_ended({}, { locale }),
      code: "cause unknown",
      tone: "neutral",
      hollow: true,
      note: m.terminal_compozyos_couldnt_see_how_this_ended({}, { locale }),
    };
  }
  if (exit.code === 0) {
    return {
      label: m.terminal_succeeded({}, { locale }),
      code: "exit 0",
      tone: "success",
      hollow: false,
    };
  }
  return {
    label: m.terminal_finished_with_errors({}, { locale }),
    code: `exit ${exit.code}`,
    tone: "neutral",
    hollow: false,
  };
}

/** Which permission covered a run. */
export function terminalApprovalCopy(approval: TerminalApproval, locale = getLocale()): string {
  switch (approval) {
    case "allowlisted":
    case "approved_always":
      return m.terminal_always_allowed({}, { locale });
    case "approved_on_source":
      return m.terminal_approved_on_source({}, { locale });
    case "approved_once":
      return m.terminal_approved_once({}, { locale });
    case "human":
      return m.terminal_approved_by_you({}, { locale });
    case "none":
      return m.terminal_not_needed({}, { locale });
  }
}

/** How sure the record is. Only the guess is marked. */
export function terminalConfidenceCopy(
  detectedBy: TerminalDetectedBy,
  locale = getLocale()
): {
  label: string;
  estimated: boolean;
} {
  switch (detectedBy) {
    case "exact":
      return { label: m.terminal_exact({}, { locale }), estimated: false };
    case "marker":
      return { label: m.terminal_verified({}, { locale }), estimated: false };
    case "idle":
      return { label: m.terminal_estimated({}, { locale }), estimated: true };
  }
}

/** What became of a question the agent asked. */
export function terminalInputOutcomeCopy(
  outcome: TerminalInputOutcome,
  resolvedBy?: { kind: string },
  locale = getLocale()
): string {
  const byYou = resolvedBy?.kind === "human" ? m.terminal_by_you({}, { locale }) : "";
  switch (outcome) {
    case "answered":
      return m.terminal_answered_byyou({ byYou }, { locale });
    case "rejected":
      return m.terminal_declined_byyou({ byYou }, { locale });
    case "superseded":
      return m.terminal_superseded({}, { locale });
    case "expired":
      return m.terminal_expired_2({}, { locale });
  }
}

/**
 * Error copy, keyed by the daemon's machine code.
 *
 * The sentence is the primary carrier and the code rides beneath it as mono
 * truth. A code with no entry here renders its own message — never a fabricated
 * explanation.
 */
const terminalErrorCopyForLocale = (
  locale = getLocale()
): Record<string, { title: string; detail: string }> => ({
  ticket_expired: {
    title: m.terminal_connection_took_too_long({}, { locale }),
    detail: m.terminal_the_connection_pass_expired_before_it_could_be({}, { locale }),
  },
  ticket_invalid: {
    title: m.terminal_this_connection_pass_was_already_used({}, { locale }),
    detail: m.terminal_each_attach_needs_its_own_reconnecting_gets_a({}, { locale }),
  },
  // Client-side: attempts kept stalling before the daemon's first frame.
  attach_timeout: {
    title: m.terminal_couldnt_connect_to_the_terminal({}, { locale }),
    detail: m.terminal_the_connection_never_finished_opening_reconnect_to_try({}, { locale }),
  },
  subscriber_limit_reached: {
    title: m.terminal_this_terminal_is_full({}, { locale }),
    detail: m.terminal_someone_has_to_leave_before_you_can_watch({}, { locale }),
  },
  slow_consumer: {
    title: m.terminal_your_view_fell_too_far_behind_and_was({}, { locale }),
    detail: m.terminal_the_terminal_kept_running_reconnect_to_see_the({}, { locale }),
  },
  journal_unavailable: {
    title: m.terminal_new_commands_are_paused({}, { locale }),
    detail: m.terminal_the_journal_cant_record_right_now_so_input({}, { locale }),
  },
  terminal_expired: {
    title: m.terminal_this_terminal_was_cleaned_up({}, { locale }),
    // No duration here: how long a terminal may sit unwatched is
    // `[terminal].detached_ttl`, and this copy has no way to read it. The state
    // that does — `TerminalExpiredState` — names it when its caller supplies it.
    detail: m.terminal_nobody_was_watching_for_a_while_so_it({}, { locale }),
  },
  terminal_not_found: {
    title: m.terminal_this_terminal_isnt_here({}, { locale }),
    detail: m.terminal_it_may_have_been_closed_or_this_address({}, { locale }),
  },
  terminal_interactive_unavailable: {
    title: m.terminal_interactive_terminals_arent_available_here_yet({}, { locale }),
    detail: m.terminal_on_this_platform_agents_can_still_run_commands({}, { locale }),
  },
  terminal_limit_reached: {
    title: m.terminal_this_project_is_at_its_terminal_limit({}, { locale }),
    detail: m.terminal_close_one_to_open_another_or_raise_the({}, { locale }),
  },
});

/** The preview never reached a screen. */
export function terminalReplayFailedCopy(locale = getLocale()): string {
  return m.terminal_couldnt_draw_this_screen({}, { locale });
}

export function terminalErrorCopy(
  code: string,
  message: string,
  locale = getLocale()
): {
  title: string;
  detail: string;
} {
  return (
    terminalErrorCopyForLocale(locale)[code] ??
    remoteRejectionCopy(code, undefined, locale) ?? { title: message, detail: "" }
  );
}

/** "content was skipped · 48 KB" — the seam, never a silent splice. */
export function terminalGapCopy(droppedBytes: number, locale = getLocale()): string {
  return m.terminal_content_was_skipped_value(
    { value: formatBytes(droppedBytes, locale) },
    { locale }
  );
}

function formatBytes(bytes: number, locale = getLocale()): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / (1024 * 1024)).toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false })} MB`;
}

/**
 * The name a terminal goes by: its own title, else the shell it runs (`zsh`),
 * else the app name. A fresh shell has no title until it sets one.
 */
export function terminalDisplayTitle(
  terminal: { title: string; shell?: string | null },
  locale = getLocale()
): string {
  const title = terminal.title.trim();
  if (title) return title;
  const shell = terminal.shell?.trim().split(/[\\/]/).pop();
  return shell || m.terminal_terminal({}, { locale });
}
