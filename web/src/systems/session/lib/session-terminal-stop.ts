import type { ComputerId } from "@/lib/computer-scope";
import {
  closeTerminal,
  fetchTerminalActivity,
  signalTerminal,
  TerminalApiError,
  TerminalProtocolError,
  waitTerminal,
  type TerminalActivity,
  type TerminalInfo,
} from "@/systems/terminal/parts";

export interface SessionTerminalScope {
  workspaceId: string;
  /** The profile that owns the session. */
  profile: string;
  computerId: ComputerId;
}

/** How long a program has to end after the interrupt, before its terminal closes. */
export const TERMINAL_INTERRUPT_GRACE_MS = 2_000;
const ACTIVITY_INTERVAL_MS = 250;
const REQUEST_TIMEOUT_MS = 15_000;

const GONE = Symbol("terminal gone");
const GONE_CODES: ReadonlySet<string | undefined> = new Set([
  "terminal_not_found",
  "terminal_exited",
  "terminal_expired",
]);

/** A terminal that ended by itself needs no stop, so it is a result and not an error. */
async function orGone<Result>(request: Promise<Result>): Promise<Result | typeof GONE> {
  try {
    return await request;
  } catch (error) {
    if (error instanceof TerminalApiError && GONE_CODES.has(error.domainCode)) return GONE;
    throw error;
  }
}

/** One terminal as its row shows it. The run stops a request that is meant for an earlier one. */
type StopTarget = Pick<TerminalInfo, "id" | "mode" | "run">;

function readActivity({ workspaceId, profile, computerId }: SessionTerminalScope, id: string) {
  const signal = AbortSignal.timeout(REQUEST_TIMEOUT_MS);
  return orGone(fetchTerminalActivity(workspaceId, id, { profile }, signal, computerId));
}

/** The activity, or null from a computer on an older release, which has no such route. */
async function readKnownActivity(scope: SessionTerminalScope, id: string) {
  try {
    return await readActivity(scope, id);
  } catch (error) {
    const answered = error instanceof TerminalApiError || error instanceof TerminalProtocolError;
    if (answered && [404, 405, 501].includes(error.status)) return null;
    throw error;
  }
}

function namesProgram({ reasons }: TerminalActivity): boolean {
  return reasons.includes("foreground_process") || reasons.includes("shell_command");
}

/** False only when the daemon verified that no program runs. An unknown state can hide one. */
function mayRunProgram(activity: TerminalActivity): boolean {
  return activity.state === "unknown" || namesProgram(activity);
}

async function close(
  { workspaceId, profile, computerId }: SessionTerminalScope,
  { id, run }: Pick<TerminalInfo, "id" | "run">,
  termination: "HUP" | { ifIdleRevision: string }
): Promise<void> {
  const signal = AbortSignal.timeout(REQUEST_TIMEOUT_MS);
  await orGone(closeTerminal(workspaceId, id, { profile, run }, termination, signal, computerId));
}

/**
 * Closes a terminal only while the daemon verifies that it is idle. The revision makes the daemon
 * refuse the close when a program starts after the check. Returns whether the terminal closed.
 */
export async function closeIdleTerminal(
  scope: SessionTerminalScope,
  terminal: Pick<TerminalInfo, "id" | "run">
): Promise<boolean> {
  const activity = await readActivity(scope, terminal.id);
  if (activity === GONE) return true;
  if (activity.state !== "idle") return false;
  try {
    await close(scope, terminal, { ifIdleRevision: activity.revision });
    return true;
  } catch (error) {
    if (error instanceof TerminalApiError && error.status === 409) return false;
    throw error;
  }
}

/**
 * Whether the program ends in time. A shell without shell integration stays unknown at its prompt,
 * so after a program was seen, two reads in a row that see none are enough.
 */
async function programEnds(
  scope: SessionTerminalScope,
  { id, mode, run }: StopTarget,
  sawProgram: boolean
): Promise<boolean> {
  if (mode === "pipe") {
    const result = await orGone(
      waitTerminal(
        scope.workspaceId,
        id,
        { until: "exit", timeout_ms: TERMINAL_INTERRUPT_GRACE_MS },
        { profile: scope.profile, run },
        AbortSignal.timeout(REQUEST_TIMEOUT_MS),
        scope.computerId
      )
    );
    return result === GONE || result.reason === "exit";
  }
  const deadline = Date.now() + TERMINAL_INTERRUPT_GRACE_MS;
  let quietReads = 0;
  while (Date.now() < deadline) {
    await new Promise(resolve => setTimeout(resolve, ACTIVITY_INTERVAL_MS));
    const activity = await readKnownActivity(scope, id);
    if (activity === GONE || (activity && !mayRunProgram(activity))) return true;
    quietReads = activity && !namesProgram(activity) ? quietReads + 1 : 0;
    if (sawProgram && quietReads === 2) return true;
  }
  return false;
}

/**
 * Stops what a terminal does. A program gets an interrupt first, and its shell stays open when the
 * program ends in time. A program that ignores the interrupt loses its terminal, and a shell with
 * no program closes at once.
 */
export async function stopTerminal(
  scope: SessionTerminalScope,
  terminal: StopTarget
): Promise<void> {
  const { id, run } = terminal;
  const activity = await readKnownActivity(scope, id);
  if (activity === GONE) return;
  if (activity?.state === "idle") {
    await close(scope, terminal, { ifIdleRevision: activity.revision });
    return;
  }
  if (!activity || mayRunProgram(activity)) {
    const { workspaceId, profile, computerId } = scope;
    const signal = AbortSignal.timeout(REQUEST_TIMEOUT_MS);
    const sent = await orGone(
      signalTerminal(workspaceId, id, "INT", { profile, run }, signal, computerId)
    );
    const sawProgram = activity !== null && namesProgram(activity);
    if (sent === GONE || (await programEnds(scope, terminal, sawProgram))) return;
  }
  await close(scope, terminal, "HUP");
}
