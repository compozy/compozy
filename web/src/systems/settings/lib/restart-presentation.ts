import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { DaemonStatusPayload } from "@/systems/status";

import type { SettingsRestartStatusName } from "../types";
import { isFailedRestart, isSuccessfulRestart, isTerminalRestartStatus } from "./restart-status";

export interface SettingsRestartViewState {
  isVisible: boolean;
  isRestartRequired: boolean;
  operationId: string | null;
  status: SettingsRestartStatusName | null;
  failureReason?: string;
  triggerError?: Error | null;
  activeSessionCount: number;
  isTriggerPending: boolean;
  /** The restarting daemon has been unreachable for longer than a normal restart takes. */
  isOutageProlonged?: boolean;
  trigger: () => void;
  dismiss: () => void;
}

export type RuntimeRestartNoticeContext = NonNullable<DaemonStatusPayload["runtime_restart"]> & {
  runningVersion?: string;
};

export type SettingsRestartPhase = "required" | "polling" | "successful" | "failed";
export type SettingsRestartTone = "warning" | "info" | "success" | "destructive";

export interface SettingsRestartPresentation {
  phase: SettingsRestartPhase;
  tone: SettingsRestartTone;
  title: string;
  body: string;
  role: "status" | "alert";
  sessionLabel: string | null;
  dismissLabel: string | null;
  triggerLabel: string | null;
  triggerPending: boolean;
}

function sessionLabelFor(state: SettingsRestartViewState, locale: Locale): string | null {
  if (!state.isRestartRequired || state.activeSessionCount <= 0) {
    return null;
  }
  return (
    state.activeSessionCount === 1
      ? m.settings_forms_active_session_one
      : m.settings_forms_active_session_many
  )({ count: state.activeSessionCount.toLocaleString(locale) }, { locale });
}

export function settingsRestartPresentation(
  state: SettingsRestartViewState,
  runtime?: RuntimeRestartNoticeContext,
  locale = getLocale()
): SettingsRestartPresentation | null {
  if (!state.isVisible) return null;

  if (state.operationId !== null && !isTerminalRestartStatus(state.status)) {
    return {
      phase: "polling",
      tone: "info",
      title: m.settings_forms_restarting({}, { locale }),
      body: state.isOutageProlonged
        ? m.settings_forms_compozyos_is_taking_longer_than_usual_if_it({}, { locale })
        : m.settings_forms_compozyos_comes_back_in_a_few_seconds_sessions({}, { locale }),
      role: "status",
      sessionLabel: null,
      dismissLabel: null,
      triggerLabel: null,
      triggerPending: false,
    };
  }
  const sessionLabel = sessionLabelFor(state, locale);
  if (isFailedRestart(state.status) || (runtime && state.triggerError && !state.isTriggerPending)) {
    const retryLabel = state.isTriggerPending
      ? m.settings_forms_retrying({}, { locale })
      : m.settings_forms_try_again({}, { locale });
    return {
      phase: "failed",
      tone: "destructive",
      title: m.settings_forms_restart_failed({}, { locale }),
      body:
        state.failureReason?.trim() ||
        (runtime ? state.triggerError?.message : null) ||
        m.settings_forms_compozyos_did_not_come_back_check_its_logs({}, { locale }),
      role: "alert",
      sessionLabel,
      dismissLabel: runtime ? null : m.settings_forms_dismiss({}, { locale }),
      triggerLabel: runtime?.replacement_available === false ? null : retryLabel,
      triggerPending: state.isTriggerPending,
    };
  }
  if (isSuccessfulRestart(state.status) && !state.isRestartRequired) {
    return {
      phase: "successful",
      tone: "success",
      title: m.settings_forms_restarted({}, { locale }),
      body: m.settings_forms_all_saved_changes_are_now_active({}, { locale }),
      role: "status",
      sessionLabel: null,
      dismissLabel: m.settings_forms_dismiss({}, { locale }),
      triggerLabel: null,
      triggerPending: false,
    };
  }
  if (runtime) {
    const count = state.activeSessionCount;
    const action = state.isTriggerPending
      ? m.settings_forms_starting({}, { locale })
      : m.settings_forms_restart_daemon({}, { locale });
    return {
      phase: "required",
      tone: "warning",
      title: m.settings_forms_daemon_restart_needed({}, { locale }),
      body: runtimeRestartDescription(runtime, locale),
      role: "status",
      sessionLabel:
        count > 0
          ? (count === 1 ? m.settings_forms_interrupt_one : m.settings_forms_interrupt_many)(
              { count: count.toLocaleString(locale) },
              { locale }
            )
          : null,
      dismissLabel: null,
      triggerLabel: runtime.replacement_available ? action : null,
      triggerPending: state.isTriggerPending,
    };
  }
  return {
    phase: "required",
    tone: "warning",
    title: m.settings_forms_restart_needed({}, { locale }),
    body: m.settings_forms_some_saved_changes_apply_after_compozyos_restarts_running(
      {},
      { locale }
    ),
    role: "status",
    sessionLabel,
    dismissLabel: state.isTriggerPending ? null : m.settings_forms_not_now({}, { locale }),
    triggerLabel: state.isTriggerPending
      ? m.settings_forms_starting({}, { locale })
      : m.settings_forms_restart_compozyos_9({}, { locale }),
    triggerPending: state.isTriggerPending,
  };
}

function runtimeRestartDescription(runtime: RuntimeRestartNoticeContext, locale: Locale): string {
  if (!runtime.replacement_available)
    return m.settings_forms_reinstall_compozyos_then_restart_the_daemon({}, { locale });
  const { installed_version: installedVersion, runningVersion } = runtime;
  if (installedVersion && runningVersion && installedVersion !== runningVersion) {
    return m.settings_forms_compozyos_installed_version_is_installed_the_daemon_is(
      { installed_version: installedVersion, running_version: runningVersion },
      { locale }
    );
  }
  return m.settings_forms_restart_the_daemon_to_use_the_installed_compozyos({}, { locale });
}
