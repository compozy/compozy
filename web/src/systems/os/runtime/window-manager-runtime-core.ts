import { getLocale } from "@compozy/i18n";
import { replaceEqualDeep, type QueryClient } from "@tanstack/react-query";
import { shallowEqual } from "@xstate/store";

import { executeWindowManagerCommand } from "../adapters/window-manager-api";
import type { OsDesktopRuntimeStore, OsWallpaper } from "../lib/os-types";
import type { WindowManagerCommandOutcome } from "../lib/os-types";
import { reconcileWindowManagerSnapshot, windowManagerKeys } from "../lib/window-manager-query";
import type { WindowManagerSettingsSection } from "../lib/window-manager-settings-section";
import {
  createWindowManagerProjectionAtom,
  type WindowManagerProjectionAtom,
} from "../lib/window-manager-projection";
import type {
  PixelRect,
  WindowManagerClientView,
  WindowManagerRegisteredClientView,
  WindowManagerCommandInput,
  WindowManagerConfig,
  WindowManagerConnectionStatus,
  WindowManagerSnapshot,
} from "../lib/window-manager-types";
import { DEFAULT_WINDOW_MANAGER_WORK_AREA } from "../lib/window-manager-view";
import { windowManagerStore, type WindowRouteIntent } from "../stores/window-manager-store";
import { beginWindowManagerCommand } from "../stores/window-manager-store-commands";
import {
  clearSwitchTransition,
  reportClientUnavailable,
  reportCommandCompleted,
  reportCommandRefused,
} from "./window-manager-command-outcome";
import { WindowManagerConflictRecovery } from "./window-manager-conflict-recovery";
import { FocusTurns, type FocusTicket } from "./window-manager-focus-turns";
import { WindowNavigationEvents } from "./window-manager-navigation-events";
import {
  clientViewInBinding,
  commandClockNow,
  commandTimeLeft,
  desktopTransitionIntent,
  queryCacheEventChangesData,
  randomWindowManagerId,
  sameRuntimeBinding,
} from "./window-manager-runtime-helpers";
import { WindowManagerSnapshotRefresher } from "./window-manager-snapshot-refresher";

export interface WindowManagerRuntimeBinding {
  workspaceId: string;
  /** The profile whose desks this runtime presents; a switch rebinds (US-026). */
  profileId: string;
  clientId: string;
}

type RouteDependency = Required<Pick<WindowRouteIntent, "windowId" | "instanceKey">>;

/** A displaced instance is resolved in its original queue slot, before constructing the wire command. */
export interface QueuedWindowCommand extends WindowManagerCommandInput {
  resolveOpen?: (snapshot: WindowManagerSnapshot) => WindowManagerCommandInput;
}

/** Query/client lifecycle and semantic command transport shared by the OS runtime. */
export abstract class WindowManagerRuntimeCore {
  private unsubscribeQuery: (() => void) | null = null;
  private unsubscribePresentation: (() => void) | null = null;
  private runtimeProjection: WindowManagerProjectionAtom | null = null;
  private initialView: OsDesktopRuntimeStore | null = null;
  private projectionDeferred = false;
  private readonly snapshotRefresher = new WindowManagerSnapshotRefresher();
  protected readonly queryClient: QueryClient;
  protected binding: WindowManagerRuntimeBinding | null = null;
  protected client: WindowManagerClientView | null = null;
  protected clientAttachmentToken: string | null = null;
  protected wallpaper: OsWallpaper = "flat";
  protected reduceMotion = false;
  protected loadError: Error | null = null;
  private readonly conflicts = new WindowManagerConflictRecovery({
    presentedRevision: () => this.view.snapshot?.revision ?? 0,
    refreshSnapshot: options => this.refreshSnapshot(options),
    publish: () => this.publish(),
  });
  protected readonly focusTurns = new FocusTurns<WindowManagerClientView>(v => this.adoptClient(v));
  readonly navigationEvents = new WindowNavigationEvents();

  constructor(queryClient: QueryClient) {
    this.queryClient = queryClient;
  }

  start(): void {
    if (this.unsubscribeQuery !== null || this.unsubscribePresentation !== null) return;
    this.unsubscribeQuery = this.queryClient.getQueryCache().subscribe(event => {
      if (!queryCacheEventChangesData(event)) return;
      const key = event.query.queryKey;
      const configKey = this.configKey();
      if (
        key.length === configKey.length &&
        key.every((part: unknown, index: number) => part === configKey[index])
      ) {
        this.publish();
        return;
      }
      if (!this.binding) return;
      const snapshotKey = windowManagerKeys.snapshot(
        this.binding.workspaceId,
        this.binding.profileId
      );
      if (
        key.length === snapshotKey.length &&
        key.every((part: unknown, index: number) => part === snapshotKey[index])
      ) {
        this.publish();
      }
    });
    const presentation = windowManagerStore.select(
      state => ({
        connectionStatus: state.connectionStatus,
        workArea: state.workArea,
        seamPreview: state.seamPreview,
      }),
      shallowEqual
    );
    const subscription = presentation.subscribe(() => this.publish());
    this.unsubscribePresentation = () => subscription.unsubscribe();
    this.publish();
  }

  stop(): void {
    this.unsubscribeQuery?.();
    this.unsubscribePresentation?.();
    this.unsubscribeQuery = null;
    this.unsubscribePresentation = null;
    this.conflicts.cancelDiagnosticExpiry();
    this.focusTurns.reset();
    this.navigationEvents.reset();
  }

  destroy(): void {
    this.stop();
  }

  protected abstract buildView(): OsDesktopRuntimeStore;

  protected initializeView(): void {
    const initial = this.buildView();
    this.initialView = initial;
    this.runtimeProjection = createWindowManagerProjectionAtom(initial);
  }

  private projection(): WindowManagerProjectionAtom {
    if (this.runtimeProjection === null) {
      throw new Error("Window-manager runtime projection is not initialized.");
    }
    return this.runtimeProjection;
  }

  protected get view(): OsDesktopRuntimeStore {
    return this.projection().get();
  }

  get projectionAtom(): WindowManagerProjectionAtom {
    return this.projection();
  }

  getState = (): OsDesktopRuntimeStore => this.projection().get();

  getInitialState = (): OsDesktopRuntimeStore => {
    if (this.initialView === null) {
      throw new Error("Window-manager runtime projection is not initialized.");
    }
    return this.initialView;
  };

  subscribe = (
    listener: (state: OsDesktopRuntimeStore, previous: OsDesktopRuntimeStore) => void
  ) => {
    let previous = this.getState();
    const subscription = this.projection().subscribe(current => {
      listener(current, previous);
      previous = current;
    });
    return () => subscription.unsubscribe();
  };

  bind(binding: WindowManagerRuntimeBinding): void {
    if (this.binding && sameRuntimeBinding(this.binding, binding)) return;
    this.resetBinding({ ...binding });
  }

  unbind(): void {
    this.resetBinding(null);
  }

  private resetBinding(binding: WindowManagerRuntimeBinding | null): void {
    this.snapshotRefresher.reset();
    this.focusTurns.reset();
    this.navigationEvents.unbind();
    this.binding = binding;
    this.client = null;
    this.clientAttachmentToken = null;
    this.loadError = null;
    if (binding) windowManagerStore.trigger.bindingBound({ binding });
    else windowManagerStore.trigger.bindingUnbound();
    this.publish();
  }

  setClient(client: WindowManagerClientView | WindowManagerRegisteredClientView | null): void {
    // Neither held nor adopted outside the binding; a registration is never held, and one that
    // ends or starts drops what was held for the last.
    if (client !== null && !clientViewInBinding(this.binding, client)) return;
    if (this.focusTurns.offer(client, this.clientAttachmentToken)) return;
    this.adoptClient(client);
  }

  private adoptClient(
    client: WindowManagerClientView | WindowManagerRegisteredClientView | null
  ): boolean {
    if (client === null) {
      if (this.client === null && this.clientAttachmentToken === null) return false;
      this.client = null;
      this.clientAttachmentToken = null;
      this.publish();
      return true;
    }
    if (!clientViewInBinding(this.binding, client)) return false;
    const previousToken = this.clientAttachmentToken;
    if ("attachmentToken" in client) this.clientAttachmentToken = client.attachmentToken;
    if (this.client !== null && client.presentationRevision <= this.client.presentationRevision) {
      if (previousToken !== this.clientAttachmentToken) this.publish();
      return false;
    }
    const previous = this.client;
    this.client = client;
    windowManagerStore.trigger.desktopStateObserved({
      activeDesktopId: client.activeDesktopId,
      reconciledIntent:
        previous !== null && previous.activeDesktopId !== client.activeDesktopId
          ? desktopTransitionIntent(
              this.snapshot(),
              this.config(),
              this.reduceMotion,
              previous.activeDesktopId,
              client.activeDesktopId,
              getLocale()
            )
          : null,
    });
    this.publish();
    return true;
  }

  setConnectionStatus(status: WindowManagerConnectionStatus): void {
    windowManagerStore.trigger.connectionStatusChanged({ status });
  }

  setLoadError(error: Error | null): void {
    if (this.loadError === error) return;
    this.loadError = error;
    this.publish();
  }

  clearConflict(): void {
    windowManagerStore.trigger.conflictCleared();
  }

  /** Resolves once the surface has re-read the layout after a revision conflict. */
  protected awaitConflictRecovery(deadline?: AbortSignal): Promise<boolean> {
    const recovery = this.conflicts.awaitRecovery();
    if (!deadline) return recovery;
    if (deadline.aborted) return Promise.resolve(false);
    // Layout recovery continues independently when the originating gesture expires.
    return new Promise((resolve, reject) => {
      const expire = () => resolve(false);
      deadline.addEventListener("abort", expire, { once: true });
      void recovery
        .then(resolve, reject)
        .finally(() => deadline.removeEventListener("abort", expire));
    });
  }

  async refreshSnapshot(options: { authoritative?: boolean } = {}): Promise<boolean> {
    const binding = this.binding;
    if (binding === null) return false;
    const result = await this.snapshotRefresher.refresh(
      binding.workspaceId,
      binding.profileId,
      () => this.binding === binding
    );
    if (result.status === "stale") return false;
    if (result.status === "failed") {
      this.setLoadError(result.error);
      return false;
    }
    this.loadError = null;
    this.queryClient.setQueryData<WindowManagerSnapshot>(
      windowManagerKeys.snapshot(binding.workspaceId, binding.profileId),
      current =>
        options.authoritative
          ? result.snapshot
          : reconcileWindowManagerSnapshot(current, result.snapshot)
    );
    if (this.unsubscribeQuery === null) this.publish();
    return true;
  }

  protected publish(): void {
    const projection = this.runtimeProjection;
    if (this.projectionDeferred || projection === null) return;
    // Keep the publication signal while reusing unchanged selector branches.
    projection.set({ ...replaceEqualDeep(projection.get(), this.buildView()) });
  }

  protected snapshot(): WindowManagerSnapshot | null {
    if (!this.binding) return null;
    return (
      this.queryClient.getQueryData<WindowManagerSnapshot>(
        windowManagerKeys.snapshot(this.binding.workspaceId, this.binding.profileId)
      ) ?? null
    );
  }

  private configKey() {
    const binding = this.binding;
    return binding === null
      ? windowManagerKeys.config()
      : windowManagerKeys.config(binding.workspaceId, binding.clientId, binding.profileId);
  }

  protected config(): WindowManagerConfig | null {
    return (
      this.queryClient.getQueryData<WindowManagerSettingsSection>(this.configKey())?.config ?? null
    );
  }

  protected currentLoadError(): Error | null {
    const snapshotError = this.binding
      ? this.queryClient.getQueryState(
          windowManagerKeys.snapshot(this.binding.workspaceId, this.binding.profileId)
        )?.error
      : null;
    const configError = this.queryClient.getQueryState(this.configKey())?.error;
    if (snapshotError instanceof Error) return snapshotError;
    if (configError instanceof Error) return configError;
    return this.loadError;
  }

  protected workArea(): PixelRect {
    return (
      windowManagerStore.getSnapshot().context.workArea?.rect ?? DEFAULT_WINDOW_MANAGER_WORK_AREA
    );
  }

  private reportClientUnavailable(): void {
    reportClientUnavailable(getLocale());
    this.publish();
  }

  private commandChain: Promise<unknown> = Promise.resolve();

  protected routeIntent(id: string): WindowRouteIntent | undefined {
    const { binding, routeIntents } = windowManagerStore.getSnapshot().context;
    if (!binding || !this.binding || !sameRuntimeBinding(binding, this.binding)) return;
    return routeIntents[id];
  }

  // Capture the projected owner before a later navigation can replace the intent.
  private routeDependency(command: WindowManagerCommandInput): RouteDependency | undefined {
    if (command.commandId !== "window.navigate") return;
    const { window_id: id, route, instance_key: key } = command.payload;
    if (route === undefined || key !== undefined || typeof id !== "string") return;
    const instanceKey = this.routeIntent(id)?.instanceKey;
    return instanceKey === undefined ? undefined : { windowId: id, instanceKey };
  }

  private startDispatch(command: WindowManagerCommandInput): Promise<boolean> | null {
    const binding = this.binding;
    if (binding === null || this.snapshot() === null || this.client === null) {
      this.reportClientUnavailable();
      return null;
    }
    // Refused commands must not publish optimistic routes while recovery is pending.
    if (windowManagerStore.getSnapshot().context.commandState.status === "conflict") return null;
    // Rapid input queues behind the in-flight command and reads a fresh revision when it runs.
    // One deadline spans every queue a command waits in: from its input (`inputAt`) when it has
    // one, else from dispatch. Expired input is refused unqueued; a stalled backlog expires.
    const timeLeft = commandTimeLeft(command.inputAt, commandClockNow());
    if (timeLeft <= 0) return null;
    const deadline = AbortSignal.timeout(timeLeft);
    // A queued focus that a newer one replaces is not sent (window-manager-focus-turns).
    const ticket = this.focusTurns.admit(command);
    const dependency = this.routeDependency(command);
    const run = () => this.runCommand(command, binding, deadline, ticket, dependency);
    const chained = this.commandChain.then(run, run);
    // Settled on a side branch, ahead of the next command and the completion, off their timing.
    const settle = () => this.focusTurns.settle(ticket);
    void chained.then(settle, settle);
    this.commandChain = chained;
    return chained;
  }

  private runCommand(
    queued: QueuedWindowCommand,
    enqueuedBinding: WindowManagerRuntimeBinding,
    deadline: AbortSignal,
    ticket: FocusTicket | null,
    dependency: RouteDependency | undefined,
    retry = true
  ): Promise<boolean> {
    const binding = this.binding;
    const navigationId = this.navigationEvents.requestId(queued);
    if ((queued.resolveOpen || navigationId || dependency) && binding !== enqueuedBinding)
      return Promise.resolve(false);
    if (binding && !sameRuntimeBinding(binding, enqueuedBinding)) return Promise.resolve(false);
    const snapshot = this.snapshot();
    if (!binding || !snapshot || !this.client) {
      this.reportClientUnavailable();
      return Promise.resolve(false);
    }
    if (queued.resolveOpen && deadline.aborted) return Promise.resolve(false);
    // A failed re-key must not attach a new route to the old owner.
    if (
      dependency &&
      snapshot.windows[dependency.windowId]?.instanceKey !== dependency.instanceKey
    ) {
      return Promise.resolve(false);
    }

    const command = queued.resolveOpen?.(snapshot) ?? queued;
    const requestId = navigationId ?? randomWindowManagerId("wm-command");
    const revision = command.expectedRevision ?? snapshot.revision;
    if (
      !this.focusTurns.takeoff(ticket) ||
      deadline.aborted ||
      !beginWindowManagerCommand(windowManagerStore, {
        id: requestId,
        kind: command.commandId,
        expectedRevision: snapshot.revision,
      })
    ) {
      // A replaced focus, an expired click, or a recorded revision conflict that keeps the surface
      // read-only until the user resolves it, resolves unapplied instead of racing.
      clearSwitchTransition(command, binding);
      return Promise.resolve(false);
    }

    return executeWindowManagerCommand(
      binding.workspaceId,
      binding.profileId,
      binding.clientId,
      revision,
      command,
      deadline
    )
      .then(result => {
        this.navigationEvents.completed(binding, command.commandId, result);
        this.projectionDeferred = true;
        try {
          this.queryClient.setQueryData<WindowManagerSnapshot>(
            windowManagerKeys.snapshot(binding.workspaceId, binding.profileId),
            current => reconcileWindowManagerSnapshot(current, result.snapshot)
          );
          // A focus that a newer one replaced does not show: its view waits for the newer answer.
          const view = result.client;
          if (view !== null && !this.focusTurns.holdAnswer(ticket, view)) this.adoptClient(view);
        } finally {
          this.projectionDeferred = false;
          this.publish();
        }
        reportCommandCompleted(requestId, result, binding);
        this.publish();
        return result.applied && !this.focusTurns.replaced(ticket);
      })
      .catch(error => {
        clearSwitchTransition(command, binding);
        if (command.commandId === "window.navigate") {
          this.navigationEvents.failed(binding, command, snapshot, error);
        }
        reportCommandRefused(requestId, error, revision, binding, getLocale());
        if (windowManagerStore.getSnapshot().context.commandState.status === "conflict") {
          if (queued.resolveOpen && retry) {
            const recovered = this.awaitConflictRecovery(deadline);
            this.publish();
            return recovered.then(
              fresh =>
                fresh &&
                this.runCommand(queued, enqueuedBinding, deadline, ticket, dependency, false)
            );
          }
          void this.conflicts.recover();
        } else {
          this.conflicts.scheduleDiagnosticExpiry();
        }
        this.publish();
        return false;
      });
  }

  protected dispatch(command: WindowManagerCommandInput): WindowManagerCommandOutcome {
    const pending = this.startDispatch(command);
    return pending === null
      ? { accepted: false, completion: Promise.resolve(false) }
      : { accepted: true, completion: pending };
  }
}
