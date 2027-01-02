import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import {
  CircleDot,
  CircleStop,
  Clock3,
  FilePenLine,
  Filter,
  Puzzle,
  Unplug,
  Webhook,
} from "@compozy/ui/icons";
import { GithubLogo } from "@compozy/ui/logos";
import type { ComponentProps } from "react";

import { cn } from "@compozy/ui";

import type { AutomationCheckTest } from "../../hooks/use-automation-checks";
import type { LinkedActions } from "../../hooks/use-linked-actions";

import { describeScheduleStarts } from "../../lib/automation-detail";
import { isAutomationTrigger, type AutomationEntity } from "../../lib/automation-entity";
import {
  describeTriggerIf,
  describeTriggerWhen,
  triggerWebhookPath,
} from "../../lib/automation-rule";
import type { SentenceContext } from "../../lib/automation-sentence";
import type { EventIconKey } from "../../lib/trigger-catalog";
import type { AutomationView } from "../../lib/automation-view";
import type { AutomationJob, AutomationTrigger } from "../../types";
import { AutomationNextRuns } from "./automation-next-runs";
import { AutomationRuleCheck } from "./automation-rule-check";
import { RuleRow } from "./automation-rule-row";
import { AutomationRuleDoes } from "./automation-rule-does";
import { AutomationRuleThenRun } from "./automation-rule-then-run";
import { RuleCode, RuleHeadline, RuleSubLine, type RuleIcon } from "./automation-rule-text";
import { AutomationValueBadge } from "./automation-value-badge";
import { AutomationWebhookEndpoint } from "./automation-webhook-endpoint";

const EVENT_ICONS: Record<EventIconKey, RuleIcon> = {
  "session-start": CircleDot,
  "session-stop": CircleStop,
  hook: Unplug,
  webhook: Webhook,
  extension: Puzzle,
  file: FilePenLine,
  github: GithubLogo,
};

function ScheduleStarts({ job, ctx }: { job: AutomationJob; ctx: SentenceContext }) {
  const locale = useLocale();

  const starts = describeScheduleStarts(job, ctx, undefined, locale);
  return (
    <>
      <RuleHeadline icon={Clock3}>{starts.headline}</RuleHeadline>
      <RuleSubLine>
        {starts.sub}
        {starts.expression ? (
          <>
            {" · "}
            <RuleCode>{starts.expression}</RuleCode>
          </>
        ) : null}
      </RuleSubLine>
      <AutomationNextRuns className="mt-2.5" runs={starts.nextRuns} />
    </>
  );
}

function TriggerStarts({
  trigger,
  workspaceName,
}: {
  trigger: AutomationTrigger;
  workspaceName: string | null;
}) {
  const locale = useLocale();

  const when = describeTriggerWhen(trigger, workspaceName, locale);
  const webhookPath = triggerWebhookPath(trigger);
  if (trigger.event === "webhook") {
    return (
      <>
        <RuleHeadline icon={Webhook}>{when.headline}</RuleHeadline>
        {webhookPath ? <AutomationWebhookEndpoint path={webhookPath} /> : null}
        {when.sub ? <RuleSubLine>{when.sub}</RuleSubLine> : null}
      </>
    );
  }
  return (
    <>
      <RuleHeadline icon={EVENT_ICONS[when.icon]}>{when.headline}</RuleHeadline>
      <RuleSubLine>
        {when.sub ? `${when.sub} · ` : null}
        <RuleCode>{when.eventId}</RuleCode>
      </RuleSubLine>
    </>
  );
}

function OnlyIfRow({ trigger }: { trigger: AutomationTrigger }) {
  const locale = useLocale();

  const condition = describeTriggerIf(trigger, locale);
  const { clauses, rules, note } = condition;
  if (clauses.length === 0 && rules.length === 0) return null;
  const several = clauses.length + rules.length > 1;
  return (
    <RuleRow data-testid="automation-rule-only-if" label={m.automation_only_if({}, { locale })}>
      {clauses.length > 0 ? (
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
          <Filter aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          {clauses.map(clause => (
            <span
              className="inline-flex max-w-full flex-wrap items-center gap-1.5 text-form-input font-medium text-fg-strong"
              key={`${clause.lead}-${clause.value}`}
            >
              {clause.lead} <AutomationValueBadge value={clause.value} />
            </span>
          ))}
        </span>
      ) : null}
      {rules.length > 0 ? (
        <ul className="flex flex-col gap-1 text-form-input font-medium text-fg-strong">
          {rules.map(rule => (
            <li className="flex items-start gap-2" key={rule}>
              <Filter aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
              <span className="min-w-0">{rule}</span>
            </li>
          ))}
        </ul>
      ) : null}
      {several || note ? (
        <RuleSubLine>
          {several ? m.automation_all_must_match({}, { locale }) : `${note?.lead} `}
          {note?.paths.map((path, index) => (
            <span key={path}>
              {index > 0 ? <span aria-hidden="true"> · </span> : null}
              <RuleCode>{path}</RuleCode>
            </span>
          ))}
        </RuleSubLine>
      ) : null}
    </RuleRow>
  );
}

interface AutomationRuleCardProps extends Omit<ComponentProps<"div">, "children"> {
  entity: AutomationEntity;
  view: AutomationView;
  sentenceContext: SentenceContext;
  loopWorkspaceName: string | null;
  loopMissing: boolean;
  /** Test now for the saved check. */
  check?: AutomationCheckTest;
  /** The action that the schedule runs when it finds something. */
  linkedAction?: LinkedActions | null;
}

/**
 * "How it works": Starts / Only if / Does, top to bottom, in the operator's
 * language, with the runtime's own strings kept as faint sub-lines. Only the
 * Starts row changes with the start kind; Only if appears only with conditions,
 * Check first only on a schedule with a check, and Then run only with a linked action.
 */
export function AutomationRuleCard({
  entity,
  view,
  sentenceContext,
  loopWorkspaceName,
  loopMissing,
  check,
  linkedAction,
  className,
  ...props
}: AutomationRuleCardProps) {
  const locale = useLocale();

  return (
    <div
      className={cn("@container/rule overflow-hidden rounded-lg bg-card shadow-card", className)}
      data-testid="automation-rule-card"
      {...props}
    >
      <RuleRow data-testid="automation-rule-starts" label={m.automation_starts({}, { locale })}>
        {isAutomationTrigger(entity) ? (
          <TriggerStarts trigger={entity} workspaceName={view.workspaceName ?? null} />
        ) : (
          <ScheduleStarts ctx={sentenceContext} job={entity} />
        )}
      </RuleRow>
      {isAutomationTrigger(entity) ? (
        <OnlyIfRow trigger={entity} />
      ) : entity.precheck ? (
        <AutomationRuleCheck check={entity.precheck} test={check} />
      ) : null}
      <RuleRow data-testid="automation-rule-does" label={m.automation_does({}, { locale })}>
        <AutomationRuleDoes
          entity={entity}
          loopMissing={loopMissing}
          loopWorkspaceName={loopWorkspaceName}
          view={view}
        />
      </RuleRow>
      {linkedAction && !isAutomationTrigger(entity) ? (
        <AutomationRuleThenRun action={linkedAction} job={entity} />
      ) : null}
    </div>
  );
}
