/** A quiet check that runs one action of HEARTBEAT.md. Shared by the Vitest suites and the stories. */

import { makeDetailJob } from "./detail-fixtures";
import type { AgentHeartbeatPayload } from "@/systems/agent";

const ACTIONS: AgentHeartbeatPayload["actions"] = [
  {
    id: "label-new-bugs",
    title: "Label new bugs",
    instructions: "Add the bug label to each new issue that describes a fault.",
    auto_accept: true,
  },
  {
    id: "draft-replies",
    title: "Draft replies",
    instructions: "Write a draft reply to each customer who waits.",
    auto_accept: false,
  },
];

/** The part of HEARTBEAT.md that the editor and the detail page read. */
export function heartbeatActionsFixture(
  status: "approved" | "unapproved" = "approved",
  actions = ACTIONS
): Pick<AgentHeartbeatPayload, "actions" | "authority"> {
  return {
    actions,
    authority: { digest: "sha256:3f9c", status, check_ins: {}, actions },
  };
}

/** A schedule that a person made, with an action that they chose. */
export const linkedActionJob = makeDetailJob({
  id: "customer-replies",
  name: "customer-replies",
  agent_name: "triage",
  prompt: "Look for customers who wait for a reply.",
  target_kind: "agent_instance",
  delivery_mode: "check",
  action_id: "draft-replies",
  action_linked_by: "operator",
});
