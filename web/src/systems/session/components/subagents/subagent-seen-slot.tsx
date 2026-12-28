import { use } from "react";

import { SubagentSeenContext } from "../../contexts/session-subagents-context-value";
import type { SubagentView } from "./types";

/** The place of Mark as seen in a subagent view. The container supplies the action. */
export function SubagentSeenSlot({ subagent }: { subagent: SubagentView }) {
  const Action = use(SubagentSeenContext);
  return Action ? <Action subagent={subagent} /> : null;
}
