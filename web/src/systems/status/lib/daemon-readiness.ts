import type { RuntimeIdentityPayload } from "../types";

/**
 * The runtime's lifecycle phase and current step. Mirrors `DaemonReadinessPayload`
 * (`internal/api/contract/status.go`); runtimes that predate lifecycle phases omit it.
 */
export interface DaemonReadiness {
  phase: string;
  step?: string;
}

/** A recovery step the runtime runs in its serving phase, in plain words. */
export interface DaemonRecoveryStep {
  id: string;
  label: string;
}

/** What the shell says while the runtime serves reads and still resumes sessions. */
export interface DaemonRecovery {
  /** The step in plain words, or the phase's own line for a step with no name here. */
  label: string;
  /** Index of the current step in `DAEMON_RECOVERY_STEPS`; null for a step with no name here. */
  stepIndex: number | null;
}

const DEFAULT_RECOVERY_LABEL = "Resuming your sessions";

/**
 * The serving-phase steps a user can wait on, in the order the runtime runs them
 * (`internal/daemon/boot_components.go`). Other steps use the default line.
 */
export const DAEMON_RECOVERY_STEPS: readonly DaemonRecoveryStep[] = [
  { id: "reconcileBootInstances", label: "Restoring your agents" },
  { id: "recoverBootDelegatedSessions", label: "Reconnecting subagents" },
  { id: "resumeBootInterruptedSessions", label: "Resuming interrupted sessions" },
  { id: "recoverBootMonitors", label: "Restoring monitors" },
  { id: "bootFinalize", label: "Checking the session list" },
];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Reads `daemon.readiness` at the adapter boundary; null when the runtime does not report it. */
export function daemonReadiness(
  daemon: Pick<RuntimeIdentityPayload["daemon"], "readiness"> | undefined
): DaemonReadiness | null {
  const source: unknown = daemon;
  const readiness = isRecord(source) ? source.readiness : undefined;
  if (!isRecord(readiness) || typeof readiness.phase !== "string" || readiness.phase === "") {
    return null;
  }
  const step = typeof readiness.step === "string" ? readiness.step : "";
  return step === "" ? { phase: readiness.phase } : { phase: readiness.phase, step };
}

/**
 * The recovery the shell shows, or null once the runtime is fully ready. Only the serving phase
 * counts: before it nothing answers, and after it `status` is `running` again.
 */
export function daemonRecovery(
  daemon: Pick<RuntimeIdentityPayload["daemon"], "readiness"> | undefined
): DaemonRecovery | null {
  const readiness = daemonReadiness(daemon);
  if (readiness?.phase !== "serving") return null;
  const index = DAEMON_RECOVERY_STEPS.findIndex(step => step.id === readiness.step);
  if (index < 0) return { label: DEFAULT_RECOVERY_LABEL, stepIndex: null };
  return { label: DAEMON_RECOVERY_STEPS[index]!.label, stepIndex: index };
}

/**
 * Whether the runtime just finished its boot recovery: the previous answer was still starting or
 * serving and this one is ready. Reads taken before this point can predate the boot reconcile.
 */
export function daemonRecoveryFinished(
  previousPhase: string | null,
  phase: string | null
): boolean {
  if (phase !== "ready") return false;
  return previousPhase === "starting" || previousPhase === "serving";
}
