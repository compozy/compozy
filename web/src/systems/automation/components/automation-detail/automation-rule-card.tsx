import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import type { LucideIcon } from "@compozy/ui/icons";
import { CircleDot, CircleStop, Clock3, Filter, Puzzle, Unplug, Webhook } from "@compozy/ui/icons";
import type { ComponentProps, ReactNode } from "react";

import { cn } from "@compozy/ui";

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
import { RuleRow } from "./automation-rule-row";
import { AutomationRuleDoes } from "./automation-rule-does";
import { AutomationValueBadge } from "./automation-value-badge";
import { AutomationWebhookEndpoint } from "./automation-webhook-endpoint";

const EVENT_ICONS: Record<EventIconKey, LucideIcon> = {
  "session-start": CircleDot,
  "session-stop": CircleStop,
  hook: Unplug,
  webhook: Webhook,
  extension: Puzzle,
};

function RuleHeadline({ icon: Icon, children }: { icon: LucideIcon; children: ReactNode }) {
  return (
    <span className="flex flex-wrap items-center gap-2">
      <Icon aria-hidden="true" className="size-3.5 text-subtle" />
      <b className="text-form-input font-medium text-fg-strong">{children}</b>
    </span>
  );
}

function RuleSubLine({ children }: { children: ReactNode }) {
  return <span className="mt-1.5 text-eyebrow leading-normal text-subtle">{children}</span>;
}

function RuleCode({ children }: { children: ReactNode }) {
  return <code className="font-mono text-mono-id text-faint">{children}</code>;
}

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
  if (condition.clauses.length === 0) return null;
  return (
    <RuleRow data-testid="automation-rule-only-if" label={m.automation_only_if({}, { locale })}>
      <span className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
        <Filter aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        {condition.clauses.map(clause => (
          <span
            className="inline-flex max-w-full flex-wrap items-center gap-1.5 text-form-input font-medium text-fg-strong"
            key={`${clause.lead}-${clause.value}`}
          >
            {clause.lead} <AutomationValueBadge value={clause.value} />
          </span>
        ))}
      </span>
      {condition.note ? (
        <RuleSubLine>
          {condition.clauses.length > 1
            ? m.automation_all_must_match({}, { locale })
            : `${condition.note.lead} `}
          {condition.note.paths.map((path, index) => (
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
}

/**
 * "How it works": Starts / Only if / Does, top to bottom, in the operator's
 * language, with the runtime's own strings kept as faint sub-lines. Only the
 * Starts row changes with the start kind; Only if appears only with conditions.
 */
export function AutomationRuleCard({
  entity,
  view,
  sentenceContext,
  loopWorkspaceName,
  loopMissing,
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
      {isAutomationTrigger(entity) ? <OnlyIfRow trigger={entity} /> : null}
      <RuleRow data-testid="automation-rule-does" label={m.automation_does({}, { locale })}>
        <AutomationRuleDoes
          entity={entity}
          loopMissing={loopMissing}
          loopWorkspaceName={loopWorkspaceName}
          view={view}
        />
      </RuleRow>
    </div>
  );
}
