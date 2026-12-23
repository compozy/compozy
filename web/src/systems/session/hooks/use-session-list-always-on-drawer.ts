import { useId } from "react";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { useAgentInstancesState } from "@/systems/agent";

import { alwaysOnTargetUnread, type AlwaysOnDrawerTarget } from "../lib/always-on-drawer-target";
import { alwaysOnSignal, type AlwaysOnScopeSignal } from "../lib/always-on-scope";
import type { SessionListViewModel } from "./session-list-view-types";
import { useAlwaysOnCurrentId } from "./use-always-on-current";

/** What a drawer's header toggle shows and does. */
export interface AlwaysOnDrawerState {
  agents: AlwaysOnScopeSignal;
  /** The block's rows show: the drawer is open and its group is not collapsed. */
  open: boolean;
  /** The open session is one of these agents' main, side chat, child or subagent (US-004 AC-4). */
  current: boolean;
  onToggle: () => void;
  /** The id the open block takes, for the toggle's `aria-controls`. */
  controlsId: string;
  /** The instance read failed: the agents are unknown, so the list offers a retry instead. */
  failure?: { retry: () => void };
  /** A profile here went unread: the known agents show beside the read notice and its retry. */
  unread?: { retry: () => void };
}

/**
 * A settled drawer's read outcome: a failed read, or an unread profile with no known agent here,
 * is a failure; an unread profile beside known agents keeps them and reports the gap; no agent
 * at all shows no drawer.
 */
function withReadOutcome(
  state: AlwaysOnDrawerState,
  read: { failed: boolean; retry: () => void },
  unread: boolean
): AlwaysOnDrawerState | null {
  const status = { retry: read.retry };
  if (read.failed || (unread && state.agents.count === 0)) return { ...state, failure: status };
  if (state.agents.count === 0) return null;
  return unread ? { ...state, unread: status } : state;
}

/**
 * One always-on drawer (US-003, US-004): `null` unless the list renders Drawer and the instance read
 * has answered with at least one non-archived agent here, so no toggle and no `0` show early (EC-1,
 * EC-2). A failed read is not "no agents": it returns a `failure` with a retry, and a profile the
 * read could not reach returns `unread` with one. Its open flag
 * follows the group fold key; only its own toggle moves it (BR-6, BR-7). While the group is
 * collapsed the rows are hidden, so the toggle reads closed and keeps its signals (AC-6); opening
 * it then expands the group too.
 */
export function useSessionListAlwaysOnDrawer(
  view: Pick<
    SessionListViewModel,
    "alwaysOnPlacement" | "alwaysOnDrawers" | "collapsedGroupKeys" | "toggleGroup"
  >,
  target: AlwaysOnDrawerTarget,
  currentSessionId?: string | null
): AlwaysOnDrawerState | null {
  const controlsId = useId();
  const remote = isRemoteComputerId(target.computerId);
  const enabled = view.alwaysOnPlacement === "drawer";
  const read = useAgentInstancesState(remote ? target.computerId : undefined, enabled);
  const instances = target.select(read.instances);
  const agents = alwaysOnSignal(instances);
  const flagged = view.alwaysOnDrawers?.isOpen(target.key) === true;
  const collapsed = view.collapsedGroupKeys.has(target.key);
  const open = flagged && !collapsed;
  const currentId = useAlwaysOnCurrentId(
    instances,
    enabled && !open && agents.count > 0 ? currentSessionId : null,
    target.computerId
  );
  if (!enabled || !read.settled) return null;
  const toggle = () => view.alwaysOnDrawers?.toggle(target.key);
  const state = {
    agents,
    open,
    current: currentId !== undefined,
    onToggle: collapsed
      ? () => {
          if (!flagged) toggle();
          view.toggleGroup(target.key);
        }
      : toggle,
    controlsId,
  };
  return withReadOutcome(state, read, alwaysOnTargetUnread(target, read.unreadProfiles));
}
