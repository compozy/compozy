import { isRemoteComputerId } from "@/lib/computer-scope";
import { useAgentInstancesState } from "@/systems/agent";

import type { SessionListViewModel } from "../../hooks/session-list-view-types";
import { alwaysOnTargetUnread, type AlwaysOnDrawerTarget } from "../../lib/always-on-drawer-target";
import { alwaysOnCounted } from "../../lib/always-on-scope";
import { AlwaysOnReadStatus } from "../session-list/session-list-group-note";
import { AlwaysOnRow, type AlwaysOnRowProps } from "./always-on-row";

/**
 * One scope's avatar strip under Avatar strip placement (#2471 US-005, US-006): a project group
 * (User-scope agents in the User group), a profile group, or a headerless list's agents in view.
 * Nothing renders under another placement, while placement is suspended or on a computer that
 * predates `instance_threads` (both leave `alwaysOnPlacement` inline), before the instance read
 * answers, or with no non-archived agent here. A failed read shows the read-error notice, and so
 * does a profile here the read could not reach, beside the agents it did.
 */
export function AlwaysOnScopeRow({ view, ...props }: AlwaysOnScopeRowProps) {
  // Mount the instance read only under Strip, so another placement does no work (US-002).
  return view.alwaysOnPlacement === "strip" ? <AlwaysOnScopeStrip {...props} /> : null;
}

type AlwaysOnScopeRowProps = Omit<AlwaysOnRowProps, "instances" | "computerId"> & {
  view: Pick<SessionListViewModel, "alwaysOnPlacement">;
  target: AlwaysOnDrawerTarget;
};

function AlwaysOnScopeStrip({ target, ...props }: Omit<AlwaysOnScopeRowProps, "view">) {
  const remote = isRemoteComputerId(target.computerId);
  const read = useAgentInstancesState(remote ? target.computerId : undefined);
  // A failed read is not "no agents": the rows exclude them, so the mounted status reports it, as
  // it reports a profile here the read could not reach beside the agents it did.
  const failed = read.settled && read.failed;
  const unread = read.settled && alwaysOnTargetUnread(target, read.unreadProfiles);
  return (
    <>
      <AlwaysOnReadStatus
        failure={failed || unread ? { retry: read.retry } : null}
        testId={`always-on-strip-${target.key}-read`}
      />
      {read.settled && !failed ? (
        <AlwaysOnRow
          {...props}
          computerId={remote ? target.computerId : undefined}
          instances={alwaysOnCounted(target.select(read.instances))}
        />
      ) : null}
    </>
  );
}
