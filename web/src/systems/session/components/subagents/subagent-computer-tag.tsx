import { useComputers, ComputerTag } from "@/systems/computers";

import { resolveSessionPeerComputer } from "../../lib/session-peer-computer";
import type { SubagentComputerView, SubagentView } from "./types";

/** The other computer that runs the subagent. A subagent on the computer of its parent has none. */
export function SubagentComputerTag({
  subagent,
  className,
}: {
  subagent: SubagentView;
  className?: string;
}) {
  const { computer } = subagent;
  return computer ? <RemoteComputerTag className={className} computer={computer} /> : null;
}

function RemoteComputerTag({
  computer,
  className,
}: {
  computer: SubagentComputerView;
  className?: string;
}) {
  const { computers, local } = useComputers({ passive: true });
  // The name is the recorded one, as in the state words. The registry only adds the platform.
  const known = resolveSessionPeerComputer({ computerId: computer.id }, { computers, local }, "");
  return (
    <ComputerTag
      className={className}
      iconKind={known?.iconKind}
      name={computer.name}
      platform={known?.platform}
    />
  );
}
