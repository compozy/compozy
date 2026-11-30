/** The serving-phase steps in the order the runtime runs them (`internal/daemon/boot_components.go`). */
export const RECOVERY_STEPS = [
  { id: "reconcileBootInstances", label: "Restoring your agents" },
  { id: "recoverBootDelegatedSessions", label: "Reconnecting subagents" },
  { id: "resumeBootInterruptedSessions", label: "Resuming interrupted sessions" },
  { id: "recoverBootMonitors", label: "Restoring monitors" },
  { id: "bootFinalize", label: "Checking the session list" },
] as const;

export type RecoveryStepId = (typeof RECOVERY_STEPS)[number]["id"];
