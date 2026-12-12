import { WindowManagerApiError } from "../adapters/window-manager-api";
import type { OsWindowRoute, WindowManagerCommandOutcome } from "../lib/os-types";
import { sameJsonValue, sameOsWindowRoute } from "../lib/window-manager-route";
import type {
  WindowManagerCommandId,
  WindowManagerCommandInput,
  WindowManagerCommandResult,
  WindowManagerEvent,
  WindowManagerSnapshot,
} from "../lib/window-manager-types";
import {
  selectPendingWindowManagerCommand,
  windowManagerStore,
} from "../stores/window-manager-store";
import type { WindowManagerRuntimeBinding } from "./window-manager-runtime-core";
import {
  commandClockNow,
  randomWindowManagerId,
  sameRuntimeBinding,
} from "./window-manager-runtime-helpers";

// The daemon may finish an admitted mutation after the browser loses its response
// (window_manager_handlers.go, windowManagerCommandTimeout).
const MUTATION_TIMEOUT_MS = 30_000;
const MAX_LOST_NAVIGATIONS = 64;

interface Destination {
  windowId: string;
  instanceKey: string | null | undefined;
  route: unknown;
}

interface LostNavigation extends Destination {
  binding: WindowManagerRuntimeBinding;
  revision: number;
  expires: number;
}

// Under exceptional pressure retain the constraints shared by all evicted
// records. Dropping a destination must never be evidence for a local push.
interface Overflow {
  binding?: WindowManagerRuntimeBinding;
  windowId?: string;
  revision: number;
  expires: number;
}

function sameDestination(a: Destination, b: Destination): boolean {
  return (
    a.windowId === b.windowId && a.instanceKey === b.instanceKey && sameJsonValue(a.route, b.route)
  );
}

interface Observation extends Destination {
  notify: () => void;
  flushed: boolean;
  event?: WindowManagerEvent;
}

/** A snapshot has no author. Pair it with the commit of the command actually on the wire. */
export class WindowNavigationEvents {
  // Keep queue identity off the transport input, even when two gestures have identical payloads.
  private readonly requests = new WeakMap<WindowManagerCommandInput, string>();
  private readonly watching = new Map<string, Observation>();
  private lost: LostNavigation[] = [];
  private overflow?: Overflow;

  requestId(command: WindowManagerCommandInput): string | undefined {
    const id = this.requests.get(command);
    // The queue runs one command at a time, across rebinds too. Keep ambiguity
    // fixed while a confirmed command is in flight, even if its event is late.
    if (id && (this.lost.length || this.overflow)) this.expire(commandClockNow());
    return id;
  }

  unbind(): void {
    this.watching.clear();
  }

  reset(): void {
    this.unbind();
    this.lost = [];
    this.overflow = undefined;
  }

  private expire(now: number): void {
    this.lost = this.lost.filter(item => now < item.expires);
    if (this.overflow && now >= this.overflow.expires) this.overflow = undefined;
  }

  // A focus or desktop switch can return the current layout without committing
  // it. Any applied durable command proves its revision was not a pending tab flush.
  completed(
    binding: WindowManagerRuntimeBinding,
    kind: WindowManagerCommandId,
    result: WindowManagerCommandResult
  ): void {
    if (
      (!this.lost.length && !this.overflow) ||
      !result.applied ||
      result.snapshot.workspaceId !== binding.workspaceId ||
      kind === "window.focus" ||
      kind === "desktop.switch"
    )
      return;
    const superseded = (item: LostNavigation | Overflow) =>
      item.binding &&
      sameRuntimeBinding(item.binding, binding) &&
      item.revision < result.snapshot.revision;
    this.lost = this.lost.filter(item => !superseded(item));
    if (this.overflow && superseded(this.overflow)) this.overflow = undefined;
  }

  failed(
    binding: WindowManagerRuntimeBinding,
    command: WindowManagerCommandInput,
    snapshot: WindowManagerSnapshot,
    error: unknown
  ): void {
    if (error instanceof WindowManagerApiError && error.status >= 400 && error.status < 500) return;
    const { window_id: windowId, instance_key: key, mode, route } = command.payload;
    if (typeof windowId !== "string") return;
    const win = snapshot.windows[windowId];
    const destination = mode === "pop" ? win?.navStack.at(-1) : route;
    if (!win || !destination) return;
    const now = commandClockNow();
    this.expire(now);
    const prior: LostNavigation = {
      binding,
      windowId,
      revision: command.expectedRevision ?? snapshot.revision,
      instanceKey: typeof key !== "string" ? win.instanceKey : key.trim() === "" ? null : key,
      route: destination,
      expires: now + MUTATION_TIMEOUT_MS,
    };
    this.lost = this.lost.filter(
      item =>
        !(
          item.revision === prior.revision &&
          sameRuntimeBinding(item.binding, binding) &&
          sameDestination(item, prior)
        )
    );
    if (this.lost.length === MAX_LOST_NAVIGATIONS) {
      const evicted = this.lost.shift();
      if (evicted) this.compact(evicted);
    }
    this.lost.push(prior);
  }

  private compact({ binding, windowId, revision, expires }: LostNavigation): void {
    const group = this.overflow;
    if (!group) {
      this.overflow = { binding, windowId, revision, expires };
      return;
    }
    if (group.binding && !sameRuntimeBinding(group.binding, binding)) delete group.binding;
    if (group.windowId !== windowId) delete group.windowId;
    group.revision = Math.max(group.revision, revision);
    group.expires = expires;
  }

  private ambiguous(
    binding: WindowManagerRuntimeBinding,
    target: Observation,
    revision: number
  ): boolean {
    // Web navigate has no rebase guard. R can produce R+1 or, with an
    // active_coalescer flush under the same workspace lock, R+2.
    const group = this.overflow;
    if (
      group &&
      revision <= group.revision + 2 &&
      (!group.binding || sameRuntimeBinding(group.binding, binding)) &&
      (!group.windowId || group.windowId === target.windowId)
    )
      return true;
    return this.lost.some(
      item =>
        revision > item.revision &&
        revision <= item.revision + 2 &&
        sameRuntimeBinding(item.binding, binding) &&
        sameDestination(item, target)
    );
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
      const observation: Observation = { windowId, instanceKey, route, notify, flushed: false };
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
      !event.changes.windowIds.includes(observation.windowId) ||
      this.ambiguous(binding, observation, event.revision)
    )
      return;
    observation.event = event;
    // Query may already show this exact revision, for example after a heartbeat read.
    observation.notify();
  };
}
