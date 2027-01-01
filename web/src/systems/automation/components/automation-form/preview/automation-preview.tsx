import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Clock, Text } from "@compozy/ui/icons";

import { FieldDescription } from "@compozy/ui";

import {
  automationFormTriggerDraft,
  projectAutomationFormRequest,
  type AutomationFormDraft,
} from "../../../lib/automation-form-draft";
import { ruleText } from "../../../lib/automation-filter-rules";
import { conditionFieldName } from "../../../lib/automation-form-events";
import { scheduleNextRuns } from "../../../lib/automation-form-schedule";
import { zoneLabel } from "../../../lib/automation-schedule-time";
import type { AutomationSentence } from "../../../lib/automation-sentence";
import { buildTriggerPreview } from "../../../lib/trigger-preview";
import { AutomationSentenceText } from "../../automation-row-parts";
import { AutomationNextRuns } from "../../automation-detail/automation-next-runs";
import { AutomationRequestPayload } from "./automation-request-payload";
import { PreviewCard } from "./preview-card";
import { RenderedPrompt } from "./rendered-prompt";
import { SampleEventCard } from "./sample-event-card";
import { WebhookEndpointCard } from "./webhook-endpoint-card";

const NEXT_RUNS_SHOWN = 4;

interface AutomationPreviewProps {
  suggestionID?: string;
  draft: AutomationFormDraft;
  mode: "create" | "edit";
  now: number;
  sentence: AutomationSentence;
  /** Zone in which the daemon runs the schedule: the zone of the job, else the automation zone. */
  timeZone: string | undefined;
}

/**
 * What will happen before it does: the sentence, then the next runs for a
 * schedule or a sample event for events and links, then the exact request.
 */
export function AutomationPreview({
  draft,
  mode,
  now,
  sentence,
  suggestionID,
  timeZone,
}: AutomationPreviewProps) {
  const locale = useLocale();

  const request = projectAutomationFormRequest(draft, mode, suggestionID);
  return (
    <div className="flex flex-col gap-3" data-testid="automation-preview">
      <PreviewCard icon={Text} label={m.automation_summary({}, { locale })}>
        <p className="text-small-body leading-relaxed text-muted-foreground">
          <AutomationSentenceText sentence={sentence} />
        </p>
      </PreviewCard>
      {draft.start === "schedule" ? (
        <SchedulePreview draft={draft} now={now} timeZone={timeZone} />
      ) : (
        <EventPreview draft={draft} mode={mode} />
      )}
      <AutomationRequestPayload request={request} />
    </div>
  );
}

const NEXT_RUNS_EMPTY_CLASS =
  "rounded-md border border-dashed border-line-soft bg-sunken px-3 py-2.5 text-form-hint leading-snug text-subtle";

function SchedulePreview({
  draft,
  now,
  timeZone,
}: Pick<AutomationPreviewProps, "draft" | "now" | "timeZone">) {
  const locale = useLocale();

  const { runs, emptyReason } = scheduleNextRuns(
    draft.schedule,
    now,
    NEXT_RUNS_SHOWN,
    timeZone,
    locale
  );
  return (
    <PreviewCard
      icon={Clock}
      label={m.automation_next_runs({}, { locale })}
      right={
        <span className="font-mono text-form-hint text-subtle">{zoneLabel({ timeZone })}</span>
      }
    >
      {runs === null ? (
        <div className={NEXT_RUNS_EMPTY_CLASS}>
          {m.automation_choose_back_to_form_to_fix_the_schedule({}, { locale })}
        </div>
      ) : runs.length === 0 ? (
        <div className={NEXT_RUNS_EMPTY_CLASS}>{emptyReason}</div>
      ) : (
        <AutomationNextRuns runs={runs} />
      )}
    </PreviewCard>
  );
}

function EventPreview({ draft, mode }: Pick<AutomationPreviewProps, "draft" | "mode">) {
  const locale = useLocale();

  const preview = buildTriggerPreview(automationFormTriggerDraft(draft), { mode }, locale);
  const failing = preview.failingCondition;
  return (
    <>
      <SampleEventCard
        json={preview.json}
        matchLabel={preview.matchLabel}
        matchState={preview.matchState}
      >
        {failing ? (
          <FieldDescription className="mt-2">
            {conditionFieldName(failing.key, locale)} {m.automation_must_be({}, { locale })}{" "}
            <span className="font-mono text-fg">{failing.value}</span>.
          </FieldDescription>
        ) : null}
        {preview.failingRule ? (
          <FieldDescription className="mt-2">
            {m.automation_did_not_match(
              { rule: ruleText(preview.failingRule, locale) },
              { locale }
            )}
          </FieldDescription>
        ) : null}
      </SampleEventCard>
      {preview.target.kind === "agent" ? (
        <RenderedPrompt rendered={preview.rendered} templateTokens={preview.templateTokens} />
      ) : null}
      {preview.webhook ? (
        <WebhookEndpointCard curl={preview.webhook.curl} url={preview.webhook.url} />
      ) : null}
    </>
  );
}
