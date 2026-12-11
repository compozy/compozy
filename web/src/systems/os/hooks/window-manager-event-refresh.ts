import type { LayoutRevision, WindowManagerEvent } from "../lib/window-manager-types";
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

export function createWindowManagerEventRefresh(
  binding: WindowManagerBinding,
  revision: () => LayoutRevision,
  refresh: (minimum: LayoutRevision) => void
) {
  let minimum = -1;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const cancel = () => {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
  };
  return {
    cancel,
    receive(event: WindowManagerEvent) {
      const current = revision();
      if (event.revision <= current) return;
      if (!matchesPendingCommand(binding, event, current)) {
        cancel();
        refresh(event.revision);
        return;
      }
      // Repeated frames cannot postpone recovery. If the previous command
      // settled and another started, its earlier timer still bounds the wait.
      minimum = event.revision;
      if (timer !== undefined) return;
      timer = setTimeout(() => {
        timer = undefined;
        if (revision() < minimum) refresh(minimum);
      }, COMMAND_SNAPSHOT_GRACE_MS);
    },
  };
}
