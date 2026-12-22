import { useId } from "react";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { useAgentInstancesState } from "@/systems/agent";

import type { AlwaysOnDrawerTarget } from "../lib/always-on-drawer-target";
import { alwaysOnSignal, type AlwaysOnScopeSignal } from "../lib/always-on-scope";
import type { SessionListViewModel } from "./session-list-view-types";
import { useAlwaysOnCurrentId } from "./use-always-on-current";

/** What a drawer's header toggle shows and does. */
export interface AlwaysOnDrawerState {
  agents: AlwaysOnScopeSignal;
  open: boolean;
  /** The open session is one of these agents' main, side chat, child or subagent (US-004 AC-4). */
  current: boolean;
  onToggle: () => void;
  /** The id the open block takes, for the toggle's `aria-controls`. */
  controlsId: string;
}

/**
 * One always-on drawer (US-003, US-004): `null` unless the list renders Drawer and the instance read
 * has answered with at least one non-archived agent here, so no toggle and no `0` show early (EC-1,
 * EC-2). Its open flag follows the group fold key; only its own toggle moves it (BR-6, BR-7).
 */
export function useSessionListAlwaysOnDrawer(
  view: Pick<SessionListViewModel, "alwaysOnPlacement" | "alwaysOnDrawers">,
  target: AlwaysOnDrawerTarget,
  currentSessionId?: string | null
): AlwaysOnDrawerState | null {
  const controlsId = useId();
  const remote = isRemoteComputerId(target.computerId);
  const enabled = view.alwaysOnPlacement === "drawer";
  const read = useAgentInstancesState(remote ? target.computerId : undefined, enabled);
  const instances = target.select(read.instances);
  const agents = alwaysOnSignal(instances);
  const open = view.alwaysOnDrawers?.isOpen(target.key) === true;
  const currentId = useAlwaysOnCurrentId(
    instances,
    enabled && !open && agents.count > 0 ? currentSessionId : null,
    target.computerId
  );
  if (!enabled || !read.settled || agents.count === 0) return null;
  return {
    agents,
    open,
    current: currentId !== undefined,
    onToggle: () => view.alwaysOnDrawers?.toggle(target.key),
    controlsId,
  };
}
