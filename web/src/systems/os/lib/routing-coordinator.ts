import { requestSessionComposerFocus } from "@/systems/session";

import { resolveAppDescriptorForPath, SESSION_EMPTY_PATH } from "./app-catalog";
import {
  type CreatedSessionOpen,
  createdSessionHostWindow,
  landCreatedSession,
} from "./created-session-window";
import type { OsOpenTarget, OsWindowRoute, WindowManagerOpenOutcome } from "./os-types";
import { mruWindowInstance } from "./window-instance-lookup";
import type { OsRouterPort, RoutingManager } from "./routing-coordinator-contract";
import {
  isDesktopDefaultViewIntent,
  withoutDesktopDefaultViewIntent,
} from "./routing-default-view-intent";
import { KeyboardFocusHandoff } from "./keyboard-focus-handoff";
import { CanonicalCandidate, focusedRouteOrDesktop } from "./routing-route-decision";
import { DrawerNavigation } from "./routing-drawer";
import { RoutingEntryLedger } from "./routing-entry-ledger";
import { matchesRetarget, OptimisticRetargets, type WindowRetarget } from "./routing-retarget";
import { RouteReconciler } from "./routing-route-reconciler";
import { WindowActivations } from "./routing-window-activation";
import { sameOsWindowRoute } from "./window-manager-route";
import { defaultOsWindowRoute } from "./window-manager-view";

export type { OsRouterPort } from "./routing-coordinator-contract";

/** Explicit session activation hands the caret to its composer (#1868). */
function requestActivatedComposer(app: string, instanceKey: string | null | undefined): void {
  if (app === "session" && instanceKey) requestSessionComposerFocus(instanceKey);
}

/**
 * The routing coordinator is the ONLY URL↔WM bridge (Safety Invariant 13).
 * Route matches reconcile without writing history. User actions push, hydration replaces,
 * and workspace switches push unless a deep link already owns the destination.
 */
export class RoutingCoordinator {
  private readonly manager: RoutingManager;
  private readonly router: OsRouterPort;
  private phase: "hydrating" | "ready" = "hydrating";
  private cycle: "boot" | "workspace-switch" = "boot";
  private initialIntent: OsWindowRoute | null = null;
  private currentRoute: OsWindowRoute | null = null;
  private heldRoute: OsWindowRoute | null = null;
  private desktopDefaultViewIntentPending = false;
  private nextUserRetargetToken = 0;
  // External navigation and explicit focus choices supersede older commands (rule 3).
  private nextUserIntentToken = 0;
  private deferredReport: { entry: string | null; intent: number } | null = null;
  private readonly activations = new WindowActivations();
  private readonly drawers = new DrawerNavigation();
  private readonly retargets = new OptimisticRetargets();
  /**
   * Keyboard handoffs for the focus changes this client asks for itself (#1655); the pane hosts
   * take them. Foreign focus (client views, snapshots) never requests one.
   */
  readonly keyboardFocus = new KeyboardFocusHandoff();
  private readonly entries: RoutingEntryLedger;
  private readonly canonical: CanonicalCandidate;
  private readonly reconciler: RouteReconciler;

  /** `entries` is fed by the router bridge with every history change (`RouterEntryBridge`). */
  constructor(manager: RoutingManager, router: OsRouterPort, entries = new RoutingEntryLedger()) {
    this.manager = manager;
    this.router = router;
    this.entries = entries;
    this.canonical = new CanonicalCandidate(entries);
    this.reconciler = new RouteReconciler({
      manager,
      canReconcile: () => this.phase === "ready" && this.heldRoute === null,
      desktopDefaultViewIntentPending: () => this.desktopDefaultViewIntentPending,
      userIntentToken: () => this.nextUserIntentToken,
      settleDesktopDefaultViewIntent: () => {
        this.desktopDefaultViewIntentPending = false;
      },
      reportAuthoritativeState: () => this.reportAuthoritativeState(),
      handOffKeyboard: (windowId, since) => this.handOffKeyboard(windowId, since),
    });
  }

  /** During hydration the matched deep link wins over restored focus (US-016.EC-2). */
  reportRouteMatch(route: OsWindowRoute, entryKey: string | null = null): void {
    this.entries.settleTraversal(entryKey);
    // The router echoing the coordinator's own navigation is never intent: authoritative focus
    // may have moved on since, and the URL follows it instead; its canonical form waits for
    // settled focus (`CanonicalCandidate`). During hydration every location stays the held intent.
    if (this.phase === "ready" && this.entries.isEcho(entryKey)) {
      this.canonical.note(route, entryKey);
      this.reportAuthoritativeState();
      return;
    }
    this.deferredReport = null;
    if (isDesktopDefaultViewIntent(route)) this.desktopDefaultViewIntentPending = true;
    // The coordinator sets `currentRoute` before its own pushes and replaces, so
    // a report that differs is external intent: a link, back/forward, a deep link.
    if (!sameOsWindowRoute(route, this.currentRoute)) {
      this.nextUserIntentToken += 1;
      // A link or deep link to another session opens it; a search-only change (an inspector or
      // drawer toggle) does not.
      const resolved =
        route.pathname === this.currentRoute?.pathname
          ? null
          : resolveAppDescriptorForPath(route.pathname);
      if (resolved) requestActivatedComposer(resolved.app.id, resolved.instanceKey);
    }
    this.currentRoute = route;
    if (this.phase === "hydrating") {
      this.initialIntent = route;
      return;
    }
    // Back/Forward and links are this client's own navigation: the keyboard follows its focus.
    this.reconciler.queue(route, { keyboardSince: this.keyboardFocus.begin() });
  }

  /**
   * Boot: applies the daemon snapshot's focus truth, then the initial URL as
   * the final focus intent (Routing Model rule 4) — no history write; the URL
   * is trued up by `replace` when a restored focus exists at a neutral URL.
   * Workspace switch: one push to the new workspace's focused route (rule 8) —
   * unless a deep link arrived during the switch, which reconciles instead
   * (its own navigation already wrote the history entry).
   */
  completeHydration(): void {
    if (this.phase !== "hydrating") return;
    this.phase = "ready";
    const intent = this.initialIntent;
    this.initialIntent = null;
    if (this.heldRoute) {
      this.cycle = "boot";
      return;
    }
    if ((intent && isDesktopDefaultViewIntent(intent)) || this.desktopDefaultViewIntentPending) {
      this.cycle = "boot";
      const defaultIntent =
        intent && isDesktopDefaultViewIntent(intent) ? intent : { pathname: "/", search: {} };
      this.replaceRoute(withoutDesktopDefaultViewIntent(defaultIntent));
      this.reconciler.queue(defaultIntent);
      return;
    }
    if (this.cycle === "workspace-switch") {
      this.cycle = "boot";
      if (intent && intent.pathname !== "/") {
        this.reconciler.queue(intent);
        return;
      }
      this.pushRoute(focusedRouteOrDesktop(this.manager.getState()));
      return;
    }
    if (intent && intent.pathname !== "/") {
      this.reconciler.queue(intent);
      return;
    }
    const state = this.manager.getState();
    const focused = state.focusedId !== null ? state.windows[state.focusedId] : null;
    if (focused) this.replaceRoute(focused.route);
  }

  /** Remote focus replaces the current entry. Only user actions push history. */
  reportAuthoritativeState(): void {
    if (this.phase !== "ready" || this.heldRoute || this.entries.awaitingTraversalMatch) return;
    if (this.desktopDefaultViewIntentPending) {
      const pending = this.reconciler.pending;
      if (pending === null) {
        this.reconciler.queue({ pathname: "/", search: {} });
      } else if (!pending.inFlight) {
        this.reconciler.reconcilePending();
      }
      return;
    }
    const pending = this.reconciler.pending;
    if (pending !== null) {
      if (!pending.inFlight) this.reconciler.reconcilePending();
      return;
    }
    if (this.activations.settling) {
      this.deferredReport = { entry: this.entries.currentKey, intent: this.nextUserIntentToken };
      return;
    }
    this.deferredReport = null;
    this.currentRoute = this.canonical.settle(this.manager, this.currentRoute);
    const state = this.manager.getState();
    if (state.client === null) return;
    const focused = state.focusedId !== null ? state.windows[state.focusedId] : null;
    if (state.focusedId !== null && !focused) return;
    if (focused && this.drawers.holdsEntry(focused)) return;
    const route = focused?.route ?? { pathname: "/", search: {} };
    if (sameOsWindowRoute(this.currentRoute, route)) return;
    this.replaceRoute(route);
  }

  /**
   * A routed decision surface owns a URL that deliberately opens no window — today the
   * cross-workspace deep-link confirmation (ADR-004). Hydration and authoritative focus frames
   * would otherwise true the URL up to the focused window and dismiss the decision before the
   * operator answers it, so the hold suspends both until the surface resolves.
   */
  holdRoute(route: OsWindowRoute): void {
    this.reconciler.invalidate();
    this.heldRoute = route;
    this.currentRoute = route;
    this.initialIntent = null;
  }

  releaseRouteHold(): void {
    this.heldRoute = null;
  }

  /**
   * Navigation intent classified where it is known (ADR-011): a drill-in link
   * inside a window body marks `push`, the breadcrumb back marks `pop`. The
   * flag is one-shot — the next route reconciliation consumes it; everything
   * unmarked keeps today's `replace` semantics.
   */
  noteNavigateMode(mode: "push" | "pop"): void {
    this.reconciler.noteNavigateMode(mode);
  }

  /**
   * The New session dialog names its session before navigating, so the reconciliation that
   * lands it prefers an existing Session window (#825). Only that route or a newer
   * reconciliation consumes the hint; it survives a workspace switch (held deep link).
   */
  noteCreatedSession(sessionId: string): void {
    this.reconciler.noteCreatedSession(sessionId);
  }

  /**
   * User controls whose destination is safe without a live window-manager
   * client can write URL intent immediately. Route reconciliation keeps that
   * intent pending until the command fence becomes available.
   *
   * The reconciliation is queued here as well as by the sync-controller: the
   * router treats a navigation to the current location as a no-op, so a window
   * whose projection has drifted from the URL (an optimistic navigate still
   * waiting on the daemon) would otherwise never hear about this gesture.
   */
  userNavigate(route: OsWindowRoute): void {
    this.nextUserIntentToken += 1;
    this.pushRoute(route, "operator");
    if (this.phase === "ready") this.reconciler.queue(route);
  }

  /**
   * Dock, palette, rail, menubar: open-or-focus then one history entry. Reports meanwhile defer to
   * it as to a window activation (`activate`): a frame that shows the new focus before the command
   * settles would otherwise replace the entry being left, and Back would stay on this window
   * (#1655). A newer navigation that arrives meanwhile owns the URL; this open then writes nothing.
   */
  async userOpen(target: OsOpenTarget): Promise<string | null> {
    requestActivatedComposer(target.app, target.instanceKey);
    return this.openWindow(target);
  }

  /** The open itself; recoveries reuse it without renewing the activation's composer request. */
  private async openWindow(target: OsOpenTarget): Promise<string | null> {
    const intentToken = ++this.nextUserIntentToken;
    const keyboardSince = this.keyboardFocus.begin();
    const before = this.manager.getState();
    const outcome = this.manager.openOrFocus(target);
    const id = outcome.windowId;
    const start = this.activations.begin(before, id, intentToken);
    // A rejected completion still ends the open: the count must never leak.
    const applied = await outcome.completion.catch(() => false);
    const state = this.manager.getState();
    const newest = this.nextUserIntentToken;
    // The window that landed: a conflict recovery can retarget the open to an existing instance.
    const landed = outcome.windowId;
    // A window can consume its route intent before the opening command completes (`endOpen`).
    const entry = this.activations.endOpen(start, state, this.currentRoute, newest, {
      applied,
      requested: target.route ?? defaultOsWindowRoute(target.app),
      landed,
    });
    if (entry !== null) this.pushRoute(entry);
    else if (!this.activations.settling) this.reportAuthoritativeState();
    if (!applied) return null;
    if (intentToken === newest && state.focusedId === landed) {
      this.handOffKeyboard(landed, keyboardSince);
    }
    return landed;
  }

  /** Just-created sessions and notification jumps (#1927): prefer an existing Session window. */
  async userOpenCreatedSession(target: CreatedSessionOpen): Promise<string | null> {
    requestActivatedComposer(target.app, target.instanceKey);
    return this.landCreatedSessionOpen(target);
  }

  private async landCreatedSessionOpen(target: CreatedSessionOpen): Promise<string | null> {
    const host = createdSessionHostWindow(this.manager.getState(), target);
    if (host === null) return this.openWindow(target);
    const intentToken = ++this.nextUserIntentToken;
    const keyboardSince = this.keyboardFocus.begin();
    const isCurrent = () => intentToken === this.nextUserIntentToken;
    // Reports defer to the landing as to an open (#1655), and replay when it settles unwritten.
    const start = this.activations.begin(this.manager.getState(), host.id, intentToken);
    const outcome = landCreatedSession(this.manager, host, target, isCurrent);
    const landed = await outcome.completion.finally(() => this.activations.finish(start));
    if (landed && isCurrent() && this.activations.isLive(start)) {
      this.pushRoute(target.route);
      this.handOffKeyboard(host.id, keyboardSince);
      return host.id;
    }
    if (!this.activations.settling) this.reportAuthoritativeState();
    if (landed) return host.id;
    // Unless a newer gesture owns focus: a host another client closed means choose again (a new
    // window when none is left); a surviving host that refused the landing opens it the usual way.
    if (!isCurrent()) return null;
    if (!this.manager.getState().windows[host.id]) return this.landCreatedSessionOpen(target);
    return this.openWindow(target);
  }

  /**
   * Links write their own entry (rule 3). Reselecting a tab preserves its pending switch or drawer.
   * Chords and palette actions move keyboard focus. Pointer and pane activations leave it in place.
   */
  async userFocus(
    windowId: string,
    opts: { viaLink?: boolean; viaTab?: boolean; keyboard?: boolean } = {}
  ): Promise<boolean> {
    const state = this.manager.getState();
    const win = state.windows[windowId];
    const alreadyActive = state.focusedId === windowId && win?.shown === true;
    if (!win || opts.viaLink) return false;
    const repeatedTab = alreadyActive && opts.viaTab;
    if (repeatedTab && this.drawers.holdsEntry(win)) return false;
    if (repeatedTab && this.retargets.requestFor(win)?.ownsEntry()) return false;
    this.nextUserIntentToken += 1;
    if (alreadyActive) return false;
    return this.activate(windowId, opts.keyboard === true);
  }

  /**
   * Dock cycling, palette "Go to tab", session rows: land on a specific window
   * in one action (US-017/US-021). `window.focus` carries the tab activation
   * and the desktop switch for the acting client.
   */
  async userActivateWindow(windowId: string): Promise<boolean> {
    const state = this.manager.getState();
    const win = state.windows[windowId];
    if (!win) return false;
    requestActivatedComposer(win.app, win.instanceKey);
    this.nextUserIntentToken += 1;
    return this.activate(windowId, true);
  }

  /**
   * Focuses the window, then writes the activation's one entry (`windowActivationEntry`). Reports
   * meanwhile defer to it, so the entry before a burst stays a Back target.
   */
  private async activate(windowId: string, keyboard = false): Promise<boolean> {
    const keyboardSince = this.keyboardFocus.begin();
    const start = this.activations.begin(
      this.manager.getState(),
      windowId,
      this.nextUserIntentToken
    );
    // A rejected completion still ends the activation: the count must never leak.
    await this.manager.focusWindow(windowId, { replaceable: true }).completion.catch(() => false);
    const state = this.manager.getState();
    const newest = this.nextUserIntentToken;
    const entry = this.activations.end(start, state, this.currentRoute, newest);
    if (entry !== null) this.pushRoute(entry);
    // Reports deferred to activations catch up once none is left in flight.
    else if (!this.activations.settling) this.reportAuthoritativeState();
    const landed = start.intent === newest && state.focusedId === windowId;
    if (landed && keyboard) this.handOffKeyboard(windowId, keyboardSince);
    return landed;
  }

  /** Activate the target's existing window or re-key this one. Each switch owns one entry. */
  async userRetarget(windowId: string, target: WindowRetarget): Promise<boolean> {
    const state = this.manager.getState();
    const win = state.windows[windowId];
    if (!win) return false;
    const { app, instanceKey, route } = target;
    const searchOnly = win.instanceKey === instanceKey && win.route.pathname === route.pathname;
    if (!searchOnly) requestActivatedComposer(app, instanceKey);
    const existing = mruWindowInstance(state.windows, state.client?.focusOrder ?? [], target);
    const sameWindow = existing?.id === windowId;
    const localSearch = sameWindow && searchOnly;
    const pending = localSearch ? this.drawers.requestFor(win) : undefined;
    if (pending && sameOsWindowRoute(pending.route, route)) return pending.completion;
    const matched =
      !pending && existing && sameOsWindowRoute(existing.route, route) ? existing : null;
    if (matched && sameWindow) return this.retargets.requestFor(win)?.completion ?? true;
    const retargetToken = ++this.nextUserRetargetToken;
    if (matched) return this.userActivateWindow(matched.id);
    const intent = this.nextUserIntentToken;
    const entry = this.entries.currentKey;
    const ownsEntry = () =>
      retargetToken === this.nextUserRetargetToken &&
      intent === this.nextUserIntentToken &&
      entry === this.entries.currentKey &&
      !this.entries.awaitingTraversalMatch &&
      !this.heldRoute &&
      this.phase === "ready";
    const commit = (switchedWindow = false) => {
      if (!switchedWindow && sameOsWindowRoute(this.currentRoute, route)) return false;
      this.pushRoute(route);
      return true;
    };
    if (localSearch && state.focusedId === windowId && this.drawers.changes(win, route)) {
      const result = await this.drawers.navigate(this.manager, win, route, ownsEntry, commit);
      if (!result.pushed && ownsEntry() && !this.activations.settling)
        this.reportAuthoritativeState();
      return result.applied;
    }

    // Both a search and an instance switch publish synchronously. Protect the entry first.
    const priorReport = this.deferredReport;
    const start = this.activations.begin(state, existing?.id ?? windowId, intent);
    const finish = (applied: boolean | undefined, landed: string, projected: boolean) => {
      if (!this.activations.finish(start)) return;
      const report = this.deferredReport;
      const relevant =
        report?.intent === this.nextUserIntentToken && report.entry === this.entries.currentKey;
      const current = ownsEntry() && applied !== undefined;
      const view = current && applied ? this.manager.getState() : null;
      const focused = view?.focusedId === landed;
      // A snapshot can arrive under the route overlay. Read the binding after it clears.
      const reported = relevant && report !== priorReport;
      const displaced = projected && reported && !matchesRetarget(view?.windows[landed], target);
      if (focused && !displaced && commit(start.startedOn !== landed)) return;
      // Do not manufacture a report from another command's optimistic projection.
      if (this.activations.settling) return;
      if ((current && !focused) || relevant) this.reportAuthoritativeState();
    };
    return this.retargets.navigate(this.manager, windowId, existing, target, ownsEntry, finish);
  }

  /** Drop `sessionId`'s instance, unless the window moved on; the frame stays on the empty route. */
  async userRetireSession(windowId: string, sessionId?: string): Promise<boolean> {
    const win = this.manager.getState().windows[windowId];
    if (!win || (sessionId !== undefined && win.instanceKey !== sessionId)) return false;
    const route = { pathname: SESSION_EMPTY_PATH, search: {} };
    const retargetToken = this.nextUserRetargetToken;
    if (!(await this.manager.retargetWindow(windowId, "", route).completion)) return false;
    const current = retargetToken === this.nextUserRetargetToken;
    if (current && this.manager.getState().focusedId === windowId) this.pushRoute(route);
    return true;
  }

  /** Close: successor focus follows ADR-002. `viewOnly` skips the operator guard (see closeWindow). */
  async userClose(windowId: string, viewOnly = false): Promise<boolean> {
    const state = this.manager.getState();
    if (!state.windows[windowId]) return false;
    this.nextUserIntentToken += 1;
    const wasFocused = state.focusedId === windowId;
    if (!(await this.manager.closeWindow(windowId, viewOnly))) return false;
    if (wasFocused) this.pushRoute(focusedRouteOrDesktop(this.manager.getState()));
    return true;
  }

  /**
   * Workspace switch: rehydration restarts; completeHydration navigates once.
   * Route sync can report the current URL before the first workspace bind
   * because layout effects precede the chrome's passive binding effect. Keep
   * that one-shot intent here; completeHydration consumes it, so a later
   * workspace cannot inherit it. Repeated calls during one cycle are no-ops.
   */
  beginWorkspaceSwitch(): void {
    if (this.phase === "hydrating" && this.cycle === "workspace-switch") return;
    this.reconciler.invalidate();
    this.activations.abandon();
    this.nextUserRetargetToken += 1;
    this.retargets.abandon();
    this.drawers.abandon();
    this.deferredReport = null;
    this.phase = "hydrating";
    this.cycle = "workspace-switch";
  }

  /**
   * A focus this client sent without the coordinator (directional focus, which writes no entry of
   * its own): the keyboard follows it once it lands. A newer focus that replaced it hands off itself.
   */
  async followKeyboard(focus: WindowManagerOpenOutcome | null): Promise<void> {
    const keyboardSince = this.keyboardFocus.begin();
    if (focus === null || !(await focus.completion.catch(() => false))) return;
    this.handOffKeyboard(focus.windowId, keyboardSince);
  }

  /** Only hand off focus if no pointer press has placed it since the request. */
  private handOffKeyboard(windowId: string, since: number): void {
    if (this.manager.getState().focusedId === windowId) this.keyboardFocus.request(windowId, since);
  }

  private pushRoute(route: OsWindowRoute, ...origin: [origin?: "operator"]): void {
    this.desktopDefaultViewIntentPending = false;
    this.currentRoute = route;
    this.router.navigate(route, ...origin);
  }

  private replaceRoute(route: OsWindowRoute): void {
    this.currentRoute = route;
    this.router.replace(route);
  }
}
