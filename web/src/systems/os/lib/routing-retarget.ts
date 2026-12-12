import type { OsOpenTarget, OsWindow, WindowManagerOpenOutcome } from "./os-types";
import type { RoutingManager } from "./routing-coordinator-contract";
import { sameOsWindowRoute } from "./window-manager-route";

export type WindowRetarget = Required<Pick<OsOpenTarget, "app" | "instanceKey" | "route">>;

interface PendingRetarget {
  target: WindowRetarget;
  completion: Promise<boolean>;
  ownsEntry: () => boolean;
}

export function matchesRetarget(win: OsWindow | undefined, target: WindowRetarget): boolean {
  return (
    win?.app === target.app &&
    win.instanceKey === target.instanceKey &&
    sameOsWindowRoute(win.route, target.route)
  );
}

// A refused admission or a throw provides no command result to reconcile.
type FinishRetarget = (applied: boolean | undefined, landed: string, projected: boolean) => void;

async function settle(
  outcome: WindowManagerOpenOutcome,
  projected: boolean,
  finish: FinishRetarget
): Promise<boolean> {
  let applied: boolean | undefined;
  try {
    applied = await outcome.completion;
    return applied;
  } finally {
    // Conflict recovery can change an open's destination before it settles.
    finish(outcome.accepted ? applied : undefined, outcome.windowId, projected);
  }
}

/** An optimistic route can already look like a no-op while its command can still fail. */
export class OptimisticRetargets {
  private readonly pending = new Map<string, PendingRetarget>();

  requestFor(projected: OsWindow): PendingRetarget | undefined {
    const request = this.pending.get(projected.id);
    return request && matchesRetarget(projected, request.target) ? request : undefined;
  }

  async navigate(
    manager: RoutingManager,
    windowId: string,
    existing: OsWindow | null,
    target: WindowRetarget,
    ownsEntry: () => boolean,
    finish: FinishRetarget
  ): Promise<boolean> {
    let outcome: WindowManagerOpenOutcome;
    let projected = false;
    try {
      if (existing && existing.id !== windowId) {
        outcome = manager.openOrFocus(target);
      } else {
        const command = existing
          ? manager.navigateWindow(windowId, target.route)
          : manager.retargetWindow(windowId, target.instanceKey, target.route);
        outcome = { windowId, ...command };
        // A delayed view cannot disprove a switch it has never shown.
        projected =
          command.accepted && matchesRetarget(manager.getState().windows[windowId], target);
      }
    } catch (error) {
      // The activation already protects synchronous projection during dispatch.
      finish(undefined, existing?.id ?? windowId, false);
      throw error;
    }
    const completion = settle(outcome, projected, finish);
    if (!outcome.accepted) return completion;
    const owner = outcome.windowId;
    const request = { target, completion, ownsEntry };
    this.pending.set(owner, request);
    try {
      return await completion;
    } finally {
      if (this.pending.get(owner) === request) this.pending.delete(owner);
    }
  }

  abandon(): void {
    this.pending.clear();
  }
}
