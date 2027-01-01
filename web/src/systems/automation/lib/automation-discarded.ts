import { getLocale } from "@compozy/i18n";

import type { AutomationDiscardedEvent, AutomationFilterRule, AutomationRun } from "../types";
import { isAutomationTrigger, type AutomationEntity } from "./automation-entity";
import { discardedRuleText } from "./automation-filter-rules";
import { automationRunLink, type AutomationRunLink } from "./automation-run-model";
import { projectAutomationTarget } from "./automation-target";

/** The typed rules that can stop an event of this automation. */
function automationRules(entity: AutomationEntity): readonly AutomationFilterRule[] {
  return (isAutomationTrigger(entity) ? entity.filter_rules : entity.precheck?.filter) ?? [];
}

/** True when the automation has a filter, so it can discard an event. */
export function automationHasFilter(entity: AutomationEntity): boolean {
  if (automationRules(entity).length > 0) return true;
  return isAutomationTrigger(entity) && Object.keys(entity.filter ?? {}).length > 0;
}

/** One discarded event as the page shows it. */
export interface AutomationDiscardedRow {
  id: string;
  title: string;
  summary: string | null;
  /** The rule that stopped it, in words. */
  rule: string;
  at: string;
  /** The person already started the run of this event. */
  started: boolean;
  link: AutomationRunLink | null;
}

export function automationDiscardedRows(
  events: readonly AutomationDiscardedEvent[],
  entity: AutomationEntity,
  runs: readonly AutomationRun[],
  locale = getLocale()
): AutomationDiscardedRow[] {
  const rules = automationRules(entity);
  const target = projectAutomationTarget(entity);
  const workspaceId = target.kind === "loop" ? target.workspaceId : undefined;
  return events.map(event => {
    const run = event.replay_run_id
      ? runs.find(candidate => candidate.id === event.replay_run_id)
      : undefined;
    return {
      id: event.id,
      title: event.title,
      summary: event.summary?.trim() || null,
      rule: discardedRuleText(event, rules, locale),
      at: event.at,
      started: Boolean(event.replay_run_id),
      link: run ? automationRunLink(run, workspaceId, locale) : null,
    };
  });
}
