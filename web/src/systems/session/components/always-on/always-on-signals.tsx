import { isRemoteComputerId } from "@/lib/computer-scope";
import { useAgentInstancesState } from "@/systems/agent";

import type { SessionListViewModel } from "../../hooks/session-list-view-types";
import type { AlwaysOnDrawerTarget } from "../../lib/always-on-drawer-target";
import { alwaysOnCounted } from "../../lib/always-on-scope";
import { AlwaysOnRow, type AlwaysOnRowProps } from "./always-on-row";

/**
 * One scope's avatar strip under Avatar strip placement (#2471 US-005, US-006): a project group
 * (User-scope agents in the User group), a profile group, or a headerless list's agents in view.
 * Nothing renders under another placement, while placement is suspended or on a computer that
 * predates `instance_threads` (both leave `alwaysOnPlacement` inline), before the instance read
 * answers, or with no non-archived agent here.
 */
export function AlwaysOnScopeRow({
  view,
  target,
  ...props
}: Omit<AlwaysOnRowProps, "instances" | "computerId"> & {
  view: Pick<SessionListViewModel, "alwaysOnPlacement">;
  target: AlwaysOnDrawerTarget;
}) {
  const enabled = view.alwaysOnPlacement === "strip";
  const remote = isRemoteComputerId(target.computerId);
  const read = useAgentInstancesState(remote ? target.computerId : undefined, enabled);
  if (!enabled || !read.settled) return null;
  return (
    <AlwaysOnRow
      {...props}
      computerId={remote ? target.computerId : undefined}
      instances={alwaysOnCounted(target.select(read.instances))}
    />
  );
}
