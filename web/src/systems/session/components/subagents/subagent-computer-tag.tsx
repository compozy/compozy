import { ComputerTag } from "@/systems/computers/components/computer-mark";

import type { SubagentView } from "./types";

/** The other computer that runs the subagent. A subagent on the computer of its parent has none. */
export function SubagentComputerTag({
  subagent,
  className,
}: {
  subagent: SubagentView;
  className?: string;
}) {
  const { computer } = subagent;
  if (!computer) return null;
  return (
    <ComputerTag
      className={className}
      iconKind={computer.mark?.iconKind}
      name={computer.name}
      platform={computer.mark?.platform}
    />
  );
}
