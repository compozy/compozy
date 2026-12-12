import type { OsOpenTarget, OsWindow, WindowManagerOpenOutcome } from "./os-types";
import type { RoutingManager } from "./routing-coordinator-contract";
import { sameOsWindowRoute } from "./window-manager-route";

export type WindowRetarget = Required<Pick<OsOpenTarget, "app" | "instanceKey" | "route">>;

interface PendingRetarget {
  target: WindowRetarget;
  completion: Promise<boolean>;
}

// A refused admission or a throw provides no command result to reconcile.
type FinishRetarget = (applied: boolean | undefined, landed: string) => void;

async function settle(outcome: WindowManagerOpenOutcome, finish: FinishRetarget): Promise<boolean> {
  let applied: boolean | undefined;
  try {
    applied = await outcome.completion;
    return applied;
  } finally {
    // Conflict recovery can change an open's destination before it settles.
    finish(outcome.accepted ? applied : undefined, outcome.windowId);
  }
}

/** An optimistic route can already look like a no-op while its command can still fail. */
export class OptimisticRetargets {
  private readonly pending = new Map<string, PendingRetarget>();

  repeat(projected: OsWindow): Promise<boolean> | undefined {
    const request = this.pending.get(projected.id);
    if (!request) return;
    const { target } = request;
    if (
      target.app === projected.app &&
      target.instanceKey === projected.instanceKey &&
      sameOsWindowRoute(target.route, projected.route)
    ) {
      return request.completion;
    }
  }

  async navigate(
    manager: RoutingManager,
    windowId: string,
    existing: OsWindow | null,
    target: WindowRetarget,
    finish: FinishRetarget
  ): Promise<boolean> {
    let outcome: WindowManagerOpenOutcome;
    try {
      if (existing && existing.id !== windowId) {
        outcome = manager.openOrFocus(target);
      } else {
        const command = existing
          ? manager.navigateWindow(windowId, target.route)
          : manager.retargetWindow(windowId, target.instanceKey, target.route);
        outcome = { windowId, ...command };
      }
    } catch (error) {
      // The activation already protects synchronous projection during dispatch.
      finish(undefined, existing?.id ?? windowId);
      throw error;
    }
    const completion = settle(outcome, finish);
    if (!outcome.accepted) return completion;
    const owner = outcome.windowId;
    const request = { target, completion };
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
