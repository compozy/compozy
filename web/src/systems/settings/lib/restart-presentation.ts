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

function sessionLabelFor(state: SettingsRestartViewState): string | null {
  const isPolling = state.operationId !== null && !isTerminalRestartStatus(state.status);
  if (!state.isRestartRequired || isPolling || state.activeSessionCount <= 0) {
    return null;
  }
  const noun = state.activeSessionCount === 1 ? "session" : "sessions";
  return `${state.activeSessionCount} active ${noun} right now.`;
}

export function settingsRestartPresentation(
  state: SettingsRestartViewState,
  runtime?: RuntimeRestartNoticeContext
): SettingsRestartPresentation | null {
  if (!state.isVisible) return null;

  const sessionLabel = sessionLabelFor(state);
  if (isFailedRestart(state.status) || (runtime && state.triggerError && !state.isTriggerPending)) {
    return {
      phase: "failed",
      tone: "destructive",
      title: "Restart failed",
      body:
        state.failureReason?.trim() ||
        (runtime ? state.triggerError?.message : null) ||
        "CompozyOS did not come back. Check its logs, then try again.",
      role: "alert",
      sessionLabel,
      dismissLabel: runtime ? null : "Dismiss",
      triggerLabel: state.isTriggerPending ? "Retrying…" : "Try again",
      triggerPending: state.isTriggerPending,
    };
  }
  if (isSuccessfulRestart(state.status) && !state.isRestartRequired) {
    return {
      phase: "successful",
      tone: "success",
      title: "Restarted",
      body: "All saved changes are now active.",
      role: "status",
      sessionLabel: null,
      dismissLabel: "Dismiss",
      triggerLabel: null,
      triggerPending: false,
    };
  }
  if (state.operationId !== null && !isTerminalRestartStatus(state.status)) {
    return {
      phase: "polling",
      tone: "info",
      title: "Restarting…",
      body: state.isOutageProlonged
        ? "CompozyOS is taking longer than usual. If it doesn't come back, run compozy daemon start and check its logs."
        : "CompozyOS comes back in a few seconds. Sessions reconnect on their own.",
      role: "status",
      sessionLabel: null,
      dismissLabel: null,
      triggerLabel: null,
      triggerPending: false,
    };
  }
  if (runtime) {
    const count = state.activeSessionCount;
    const session = count === 1 ? "session" : "sessions";
    const action = state.isTriggerPending ? "Starting…" : "Restart daemon";
    return {
      phase: "required",
      tone: "warning",
      title: "Daemon restart needed",
      body: runtimeRestartDescription(runtime),
      role: "status",
      sessionLabel: count > 0 ? `Restart may interrupt ${count} active ${session}.` : null,
      dismissLabel: null,
      triggerLabel: runtime.replacement_available ? action : null,
      triggerPending: state.isTriggerPending,
    };
  }
  return {
    phase: "required",
    tone: "warning",
    title: "Restart needed",
    body: "Some saved changes apply after CompozyOS restarts. Running sessions keep their current rules until then.",
    role: "status",
    sessionLabel,
    dismissLabel: state.isTriggerPending ? null : "Not now",
    triggerLabel: state.isTriggerPending ? "Starting…" : "Restart CompozyOS",
    triggerPending: state.isTriggerPending,
  };
}

function runtimeRestartDescription(runtime: RuntimeRestartNoticeContext): string {
  if (!runtime.replacement_available) return "Reinstall CompozyOS, then restart the daemon.";
  const { installed_version: installedVersion, runningVersion } = runtime;
  if (installedVersion && runningVersion && installedVersion !== runningVersion) {
    return `CompozyOS ${installedVersion} is installed. The daemon is running ${runningVersion}.`;
  }
  return "Restart the daemon to use the installed CompozyOS executable.";
}
