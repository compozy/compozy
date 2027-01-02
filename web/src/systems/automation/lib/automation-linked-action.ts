import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";

import type { AutomationJob, CreateAutomationJobRequest } from "../types";
import { AGENT_INSTANCE_TARGET_KIND, scheduleDeliveryMode } from "./automation-drafts";
import type { AutomationStart } from "./automation-sentence";
import type { AgentHeartbeatPayload } from "@/systems/agent";

/**
 * Why a linked action does not run. `approval`: the actions of the agent wait for a person.
 * `consent`: nobody allowed this link. `missing`: the action is not in HEARTBEAT.md anymore.
 */
export type LinkedActionBlock = "approval" | "consent" | "missing";

export interface LinkedActionOption {
  id: string;
  title: string;
  instructions: string;
  block: Exclude<LinkedActionBlock, "missing"> | null;
}

/** The action of a job that an agent, a package or a file linked. A link by a person is consent. */
export function unconfirmedActionOf(
  job: Pick<AutomationJob, "action_id" | "action_linked_by">
): string | undefined {
  const linkedBy = job.action_linked_by;
  return job.action_id && linkedBy && linkedBy !== "operator" ? job.action_id : undefined;
}

type LinkedActionDraft = { start: AutomationStart } & Pick<
  CreateAutomationJobRequest,
  "action_id" | "delivery_mode" | "target_kind"
>;

/** Only a quiet check of an always-on agent can run a linked action. */
export function canLinkAction(draft: LinkedActionDraft): boolean {
  return (
    draft.start === "schedule" &&
    draft.target_kind === AGENT_INSTANCE_TARGET_KIND &&
    scheduleDeliveryMode(draft.delivery_mode) === "check"
  );
}

/** An empty ID removes the saved link. A mode that cannot run an action removes it too. */
export function linkedActionRequest(
  draft: LinkedActionDraft
): Pick<CreateAutomationJobRequest, "action_id"> {
  if (draft.action_id === undefined) return {};
  return { action_id: canLinkAction(draft) ? draft.action_id : "" };
}

/** The actions of HEARTBEAT.md, each with the reason that stops it. */
export function linkedActionOptions(
  heartbeat: Pick<AgentHeartbeatPayload, "actions" | "authority">,
  unconfirmedAction?: string
): LinkedActionOption[] {
  const approved = heartbeat.authority.status === "approved";
  // A computer with an older CompozyOS sends null for an agent without actions.
  return (heartbeat.actions ?? []).map(({ id, title, instructions, auto_accept }) => ({
    id,
    title,
    instructions,
    block: !approved
      ? ("approval" as const)
      : id === unconfirmedAction && !auto_accept
        ? ("consent" as const)
        : null,
  }));
}

/** The sentence of each reason. An unknown reason still says that the action did not run. */
function refusedText(reason: unknown) {
  switch (reason) {
    case "unapproved":
      return m.automation_run_linked_unapproved;
    case "no_main":
      return m.automation_run_linked_no_main;
    case "inactive":
      return m.automation_run_linked_inactive;
    case "limit":
      return m.automation_run_linked_limit;
    case "queue_full":
      return m.automation_run_linked_queue_full;
    case "action_missing":
      return m.automation_run_linked_missing;
    case "job_changed":
      return m.automation_run_linked_changed;
    case "not_proposed":
      return m.automation_run_linked_not_proposed;
    default:
      return m.automation_run_linked_refused;
  }
}

/** What a run did with its linked action, or `null` before a decision and without an action. */
export function linkedActionRunText(
  metadata: Readonly<Record<string, unknown>> | null | undefined,
  locale = getLocale()
): string | null {
  const action = metadata?.action_id;
  const state = metadata?.action_state;
  if (typeof action !== "string" || action === "" || typeof state !== "string" || state === "") {
    return null;
  }
  switch (state) {
    case "queued":
      return m.automation_run_linked_queued({ action }, { locale });
    case "skipped":
    case "refused":
      return refusedText(metadata?.action_reason)({ action }, { locale });
    default:
      return m.automation_run_linked_unknown({ action }, { locale });
  }
}
