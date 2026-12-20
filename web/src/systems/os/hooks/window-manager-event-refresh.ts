import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import type {
  LayoutRevision,
  WindowManagerEvent,
  WindowManagerSnapshot,
} from "../lib/window-manager-types";
import { sameRuntimeBinding } from "../runtime/window-manager-runtime-helpers";
import {
  selectPendingWindowManagerCommand,
  windowManagerStore,
  type WindowManagerBinding,
} from "../stores/window-manager-store";

// A command response carries the full layout. Its event can arrive first.
// Give that response a short head start, without waiting for the command
// deadline when the transport stalls or the reply is lost.
const COMMAND_SNAPSHOT_GRACE_MS = 50;

function matchesPendingCommand(
  binding: WindowManagerBinding,
  event: WindowManagerEvent,
  revision: LayoutRevision
): boolean {
  const state = windowManagerStore.getSnapshot().context;
  const command = selectPendingWindowManagerCommand(state);
  return (
    command !== null &&
    state.binding !== null &&
    sameRuntimeBinding(state.binding, binding) &&
    event.origin === "web" &&
    event.actor.kind === "web" &&
    event.actor.id === binding.clientId &&
    event.commandId === command.kind &&
    command.expectedRevision === revision &&
    event.revision === revision + 1
  );
}

interface SnapshotRefresh {
  current: () => WindowManagerSnapshot | undefined;
  read: (signal: AbortSignal) => Promise<WindowManagerSnapshot>;
  apply: (snapshot: WindowManagerSnapshot) => void;
  onError: (error: Error) => void;
  recover: (error: Error) => void;
}

export function createWindowManagerEventRefresh(
  binding: WindowManagerBinding,
  snapshots: SnapshotRefresh,
  locale: Locale = getLocale()
) {
  let minimum = -1;
  let pendingCommandRevision = -1;
  let publishedRevision = -1;
  let generation = 0;
  let stopped = false;
  let inFlight: AbortController | undefined;
  let retryAttempt = 0;
  let retry: ReturnType<typeof setTimeout> | undefined;
  let grace: ReturnType<typeof setTimeout> | undefined;

  function cancelGrace() {
    if (grace !== undefined) clearTimeout(grace);
    grace = undefined;
    pendingCommandRevision = -1;
  }

  function clearRetry() {
    if (retry !== undefined) clearTimeout(retry);
    retry = undefined;
    retryAttempt = 0;
  }

  // A fresh authority can have a lower revision. Never replay a read or a
  // retry from the previous fence over that new arrangement.
  function reset() {
    generation++;
    minimum = -1;
    publishedRevision = -1;
    inFlight?.abort();
    inFlight = undefined;
    clearRetry();
    cancelGrace();
  }

  function apply(snapshot: WindowManagerSnapshot) {
    clearRetry();
    if (snapshot.revision >= pendingCommandRevision) cancelGrace();
    try {
      snapshots.apply(snapshot);
      publishedRevision = snapshot.revision;
    } catch (cause) {
      // Applying the layout failed. Only a reconnect fence can repair it (#1543).
      snapshots.recover(
        cause instanceof Error
          ? cause
          : new Error(m.shell_commands_unable_to_apply_the_window_layout({}, { locale }))
      );
    }
  }

  function acceptReply() {
    if (stopped) return false;
    const cached = snapshots.current();
    if (!cached || cached.workspaceId !== binding.workspaceId || cached.revision < minimum)
      return false;
    // A heartbeat reread and an event refresh can observe the same command reply.
    // Publish it once to recover hydration, even if the retry timer won the race.
    if (cached.revision !== publishedRevision) apply(cached);
    return true;
  }

  function scheduleRetry() {
    if (stopped || retry !== undefined) return;
    const delay = Math.min(8_000, 500 * 2 ** Math.min(retryAttempt++, 4));
    retry = setTimeout(() => {
      retry = undefined;
      refresh(minimum);
    }, delay);
  }

  async function read(active: number) {
    const before = snapshots.current()?.revision ?? -1;
    inFlight = new AbortController();
    let snapshot: WindowManagerSnapshot;
    try {
      snapshot = await snapshots.read(inFlight.signal);
    } catch (cause) {
      if (active !== generation) return;
      inFlight = undefined;
      if (acceptReply()) return;
      snapshots.onError(
        cause instanceof Error
          ? cause
          : new Error(m.shell_commands_unable_to_refresh_the_window_layout({}, { locale }))
      );
      scheduleRetry();
      return;
    }
    if (active !== generation) return;
    inFlight = undefined;
    const current = snapshots.current()?.revision ?? before;
    if (snapshot.revision <= current || snapshot.workspaceId !== binding.workspaceId) {
      if (!acceptReply()) scheduleRetry();
      return;
    }
    apply(snapshot);
    if (active !== generation) return;
    const applied = snapshots.current()?.revision ?? -1;
    if (applied < minimum) {
      if (applied > current) refresh(minimum);
      else scheduleRetry();
    }
  }

  function refresh(revision: LayoutRevision) {
    if (stopped) return;
    minimum = Math.max(minimum, revision, pendingCommandRevision);
    cancelGrace();
    if (inFlight || acceptReply() || retry !== undefined) return;
    void read(generation);
  }

  return {
    reset,
    stop() {
      stopped = true;
      reset();
    },
    refresh,
    acceptReply,
    heartbeat(revision: LayoutRevision) {
      // The socket repeats its last event. Only a new revision can preempt the reply deadline.
      if (revision !== pendingCommandRevision) refresh(revision);
    },
    receive(event: WindowManagerEvent) {
      const current = snapshots.current()?.revision ?? -1;
      if (stopped || event.revision <= current) return;
      if (!matchesPendingCommand(binding, event, current)) {
        refresh(event.revision);
        return;
      }
      // Repeated frames cannot postpone recovery. A second local command
      // raises the minimum without extending the first command's deadline.
      pendingCommandRevision = Math.max(pendingCommandRevision, event.revision);
      if (grace !== undefined) return;
      grace = setTimeout(() => {
        refresh(pendingCommandRevision);
      }, COMMAND_SNAPSHOT_GRACE_MS);
    },
  };
}
