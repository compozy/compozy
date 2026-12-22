import type {
  OsDesktopRuntimeStore,
  OsNavigateMode,
  OsOpenTarget,
  OsWindowRoute,
  WindowManagerCommandOutcome,
  WindowManagerOpenOutcome,
} from "../lib/os-types";
import { mruWindowInstance } from "../lib/window-instance-lookup";
import { sameOsWindowRoute } from "../lib/window-manager-route";

interface SemanticOpenDelegate {
  bindingKey(): string;
  getState(): OsDesktopRuntimeStore;
  navigate(
    windowId: string,
    route: OsWindowRoute,
    mode?: OsNavigateMode
  ): WindowManagerCommandOutcome;
  open(target: OsOpenTarget): WindowManagerOpenOutcome;
}

interface PendingSemanticOpen {
  bindingKey: string;
  outcome: WindowManagerOpenOutcome;
  target: OsOpenTarget;
}

/** Serializes the semantic decision around the runtime's serialized command transport. */
export class WindowManagerSemanticOpenCoordinator {
  private readonly pending = new Map<string, PendingSemanticOpen>();

  constructor(private readonly delegate: SemanticOpenDelegate) {}

  reset(): void {
    this.pending.clear();
  }

  openOrFocus(target: OsOpenTarget): WindowManagerOpenOutcome {
    if (target.forceNewInstance || target.afterWindowId) return this.delegate.open(target);
    const bindingKey = this.delegate.bindingKey();
    const key = this.key(bindingKey, target);
    const pending = this.pending.get(key);
    if (pending) return this.follow(pending, target);
    const outcome = this.delegate.open(target);
    if (!outcome.accepted) return outcome;
    let tracked: PendingSemanticOpen;
    const completion = outcome.completion.finally(() => {
      if (this.pending.get(key) === tracked) this.pending.delete(key);
    });
    // Read through to the open's window: a conflict recovery updates it (`WindowManagerOpenOutcome`).
    const tracking: WindowManagerOpenOutcome = {
      get windowId() {
        return outcome.windowId;
      },
      accepted: outcome.accepted,
      completion,
    };
    tracked = { bindingKey, target, outcome: tracking };
    this.pending.set(key, tracked);
    return tracked.outcome;
  }

  private key(bindingKey: string, target: OsOpenTarget): string {
    return JSON.stringify([bindingKey, target.app, target.instanceKey ?? null]);
  }

  private follow(pending: PendingSemanticOpen, target: OsOpenTarget): WindowManagerOpenOutcome {
    if (
      target.route === undefined ||
      (pending.target.route !== undefined && sameOsWindowRoute(pending.target.route, target.route))
    ) {
      return pending.outcome;
    }
    // Names the window the continuation lands on, as the open it follows does.
    const followed: WindowManagerOpenOutcome = {
      windowId: pending.outcome.windowId,
      accepted: true,
      completion: pending.outcome.completion.then(applied => {
        followed.windowId = pending.outcome.windowId;
        return this.continueAfterPending(applied, pending.bindingKey, target, landed => {
          followed.windowId = landed;
        });
      }),
    };
    return followed;
  }

  private async continueAfterPending(
    applied: boolean,
    bindingKey: string,
    target: OsOpenTarget,
    land: (windowId: string) => void
  ): Promise<boolean> {
    if (this.delegate.bindingKey() !== bindingKey) return false;
    if (!applied) return await this.retry(bindingKey, target, land);
    const state = this.delegate.getState();
    const existing = mruWindowInstance(state.windows, state.client?.focusOrder ?? [], {
      app: target.app,
      instanceKey: target.instanceKey ?? null,
      windowId: target.windowId,
    });
    if (existing === null) return await this.retry(bindingKey, target, land);
    land(existing.id);
    if (target.route === undefined || sameOsWindowRoute(existing.route, target.route)) {
      // The open before this one can have put another window of the same instance in front.
      if (target.windowId === undefined || state.focusedId === existing.id) return true;
      return await this.retry(bindingKey, target, land);
    }
    const navigation = this.delegate.navigate(existing.id, target.route, target.navigateMode);
    return navigation.accepted && (await navigation.completion);
  }

  private async retry(
    bindingKey: string,
    target: OsOpenTarget,
    land: (windowId: string) => void
  ): Promise<boolean> {
    if (this.delegate.bindingKey() !== bindingKey) return false;
    const retry = this.openOrFocus(target);
    const applied = retry.accepted && (await retry.completion);
    land(retry.windowId);
    return applied;
  }
}
