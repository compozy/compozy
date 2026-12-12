import { WindowManagerApiError } from "../adapters/window-manager-api";
import type { OsWindowRoute, WindowManagerCommandOutcome } from "../lib/os-types";
import { sameOsWindowRoute } from "../lib/window-manager-route";
import type {
  WindowManagerCommandInput,
  WindowManagerEvent,
  WindowManagerSnapshot,
} from "../lib/window-manager-types";
import {
  selectPendingWindowManagerCommand,
  windowManagerStore,
} from "../stores/window-manager-store";
import type { WindowManagerRuntimeBinding } from "./window-manager-runtime-core";
import { randomWindowManagerId, sameRuntimeBinding } from "./window-manager-runtime-helpers";

interface Observation {
  windowId: string;
  notify: () => void;
  flushed: boolean;
  event?: WindowManagerEvent;
}

/** A snapshot has no author. Pair it with the commit of the command actually on the wire. */
export class WindowNavigationEvents {
  // Keep queue identity off the transport input, even when two gestures have identical payloads.
  private readonly requests = new WeakMap<WindowManagerCommandInput, string>();
  private readonly watching = new Map<string, Observation>();
  private readonly uncertainThrough = new Map<string, number>();

  requestId(command: WindowManagerCommandInput): string | undefined {
    return this.requests.get(command);
  }

  reset(): void {
    this.watching.clear();
    this.uncertainThrough.clear();
  }

  // A lost reply can leave a mutation running on the daemon. Its event has a client ID,
  // but no request nonce. The command can advance once, plus one pending tab flush.
  failed(command: WindowManagerCommandInput, revision: number, error: unknown): void {
    if (error instanceof WindowManagerApiError && error.status >= 400 && error.status < 500) return;
    const id = command.payload.window_id;
    if (typeof id !== "string") return;
    for (const [key, limit] of this.uncertainThrough) {
      if (limit <= revision) this.uncertainThrough.delete(key);
    }
    this.uncertainThrough.set(id, revision + 2);
  }

  observe(
    command: WindowManagerCommandInput,
    windowId: string,
    instanceKey: string | null | undefined,
    route: OsWindowRoute,
    current: () => WindowManagerSnapshot | null
  ): NonNullable<WindowManagerCommandOutcome["observeNavigation"]> {
    const requestId = randomWindowManagerId("wm-command");
    this.requests.set(command, requestId);
    return notify => {
      const observation: Observation = { windowId, notify, flushed: false };
      this.watching.set(requestId, observation);
      return {
        visible: applied => {
          if (this.watching.get(requestId) !== observation) return false;
          const snapshot = current();
          const win = snapshot?.windows[windowId];
          if (
            !snapshot ||
            win?.id !== windowId ||
            win.instanceKey !== instanceKey ||
            !sameOsWindowRoute(win.route, route)
          ) {
            return false;
          }
          const event = observation.event;
          return (
            applied ||
            (event?.workspaceId === snapshot.workspaceId &&
              event.revision === snapshot.revision &&
              event.occurredAt === snapshot.updatedAt)
          );
        },
        unsubscribe: () => this.watching.delete(requestId),
      };
    };
  }

  receive = (binding: WindowManagerRuntimeBinding, event: WindowManagerEvent | null): void => {
    if (!this.watching.size) return;
    const state = windowManagerStore.getSnapshot().context;
    if (!state.binding || !sameRuntimeBinding(state.binding, binding)) return;
    const command = selectPendingWindowManagerCommand(state);
    if (command?.kind !== "window.navigate") return;
    const observation = this.watching.get(command.id);
    if (!observation) return;
    if (!event) {
      // A reconnect or reset can replace the entire topology at the same revision.
      observation.flushed = false;
      delete observation.event;
      return;
    }
    if (event.workspaceId !== binding.workspaceId) return;
    const next = command.expectedRevision + 1;
    if (
      event.revision === next &&
      event.commandId === "window.tab.activate" &&
      event.actor.kind === "system" &&
      event.actor.id === "active_coalescer" &&
      event.origin === "active_coalescer"
    ) {
      observation.flushed = true;
      return;
    }
    if (
      event.commandId !== command.kind ||
      event.origin !== "web" ||
      event.actor.kind !== "web" ||
      event.actor.id !== binding.clientId ||
      event.revision !== next + Number(observation.flushed) ||
      event.revision <= (this.uncertainThrough.get(observation.windowId) ?? -1) ||
      !event.changes.windowIds.includes(observation.windowId)
    )
      return;
    observation.event = event;
    // Query may already show this exact revision, for example after a heartbeat read.
    observation.notify();
  };
}
