/** The page of one automation: how it works, its runs and, for a trigger, what the filter stopped. */
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Clock3, FilePenLine, Globe, ListChecks, Puzzle, Workflow } from "@compozy/ui/icons";
import { GithubLogo } from "@compozy/ui/logos";
import { useState, type ComponentType, type ReactNode } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  PAGE_CONTENT_GUTTER,
  cn,
  type TopbarSlotValue,
} from "@compozy/ui";

import { AutomationDetailActions } from "@/systems/automation/components/automation-detail/automation-detail-actions";
import { AutomationDetailHead } from "@/systems/automation/components/automation-detail/automation-detail-head";
import { AutomationDetailSection } from "@/systems/automation/components/automation-detail/automation-detail-section";
import { AutomationNextRuns } from "@/systems/automation/components/automation-detail/automation-next-runs";
import { AutomationRail } from "@/systems/automation/components/automation-detail/automation-rail";
import { AutomationRuleDoes } from "@/systems/automation/components/automation-detail/automation-rule-does";
import { RuleRow } from "@/systems/automation/components/automation-detail/automation-rule-row";
import { describeScheduleStarts } from "@/systems/automation/lib/automation-detail";
import { toAutomationView } from "@/systems/automation/lib/automation-view";

import { useDraftCopy } from "../always-on-parity-shared/locale";
import { AUTOMATION_COPY } from "./copy";
import { triggerSentence } from "./editor";
import { rowPhrase, TEMPLATES, type TemplateId } from "./filter-rules";
import { JOB_RUNS, TRIGGER_RUNS } from "./history";
import { DiscardedEvents, RunHistory } from "./history-lists";
import { isoAgo } from "./use-draft-form";
import { CONTEXT, lateOrdersJob, templateTrigger } from "./world";

export type DetailSubject = "job" | TemplateId;

/** The automation of the page, as the production view model gives it. */
function useSubject(subject: DetailSubject, enabled: boolean) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const locale = useLocale();
  const entity =
    subject === "job" ? { ...lateOrdersJob(t), enabled } : templateTrigger(t, subject, enabled);
  const view = toAutomationView(entity, CONTEXT, locale);
  if (subject === "job") return { entity, view };
  const agent = CONTEXT.agentLabel?.(entity.agent_name ?? "") ?? "";
  return { entity, view: { ...view, sentence: triggerSentence(t, subject, agent) } };
}

export function useDetailTopbar(subject: DetailSubject, onEdit: () => void): TopbarSlotValue {
  const locale = useLocale();
  const { view } = useSubject(subject, true);
  return {
    onBack: () => undefined,
    crumbs: [
      {
        id: "catalog",
        label: m.automation_automations({}, { locale }),
        onSelect: () => undefined,
      },
    ],
    crumb: view.name,
    actions: (
      <AutomationDetailActions
        onEdit={onEdit}
        onRunNow={() => undefined}
        runNow={{ disabled: false, pending: false }}
        view={view}
      />
    ),
  };
}

export function DetailPage({
  subject,
  off = false,
  ruleOpen = true,
  startedEvent,
}: {
  subject: DetailSubject;
  /** The GitHub extension is gone, so the trigger turned itself off. */
  off?: boolean;
  ruleOpen?: boolean;
  startedEvent?: string;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const locale = useLocale();
  const runs = useDraftCopy(subject === "job" ? JOB_RUNS : TRIGGER_RUNS);
  const [enabled, setEnabled] = useState(!off);
  const { entity, view } = useSubject(subject, enabled);
  const ranAt = isoAgo(35);

  return (
    <section className={cn(PAGE_CONTENT_GUTTER, "flex h-full min-h-0 flex-col overflow-hidden")}>
      <div className="@container min-h-0 flex-1 overflow-y-auto pt-5 pb-16">
        <AutomationDetailHead
          isTogglePending={false}
          lastRanAt={ranAt}
          onToggleEnabled={next => setEnabled(off ? false : next)}
          updatedAt={entity.updated_at}
          view={view}
        />
        {off ? (
          <Alert className="mb-6" variant="warning">
            <Puzzle aria-hidden="true" className="size-4" />
            <AlertTitle>{t.offTitle}</AlertTitle>
            <AlertDescription>{t.offBody}</AlertDescription>
            <AlertActions>
              <Button size="xs" type="button" variant="secondary">
                {t.getGithub}
              </Button>
            </AlertActions>
          </Alert>
        ) : null}
        <div className="grid grid-cols-1 items-start gap-8 @3xl:grid-cols-[minmax(0,1fr)_var(--width-detail-inspector-inline)]">
          <main className="flex min-w-0 flex-col gap-6">
            <AutomationDetailSection
              defaultOpen={ruleOpen}
              icon={Workflow}
              label={m.automation_how_it_works({}, { locale })}
            >
              <div className="@container/rule overflow-hidden rounded-lg bg-card shadow-card">
                {subject === "job" ? <JobRule /> : <TriggerRule template={subject} />}
                <RuleRow label={m.automation_does({}, { locale })}>
                  <AutomationRuleDoes
                    entity={entity}
                    loopMissing={false}
                    loopWorkspaceName={null}
                    view={view}
                  />
                </RuleRow>
                {subject === "job" ? (
                  <RuleRow label={t.thenRun}>
                    <RuleHeadline icon={ListChecks}>{t.actions[0]!.title}</RuleHeadline>
                    <RuleSub>{t.thenRunHint}</RuleSub>
                  </RuleRow>
                ) : null}
              </div>
            </AutomationDetailSection>
            <RunHistory runs={runs} />
            {subject === "job" ? null : <DiscardedEvents started={startedEvent} />}
          </main>
          <AutomationRail
            entity={entity}
            lastRanAt={ranAt}
            loopWorkspaceName={null}
            onInspect={() => undefined}
            sentenceContext={CONTEXT}
            view={view}
          />
        </div>
      </div>
    </section>
  );
}

type Glyph = ComponentType<{ className?: string }>;

function RuleHeadline({ icon: Icon, children }: { icon: Glyph; children: ReactNode }) {
  return (
    <span className="flex items-start gap-2">
      <Icon aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
      <b className="min-w-0 text-form-input font-medium text-fg-strong">{children}</b>
    </span>
  );
}

function RuleSub({ children }: { children: ReactNode }) {
  return <span className="mt-1.5 text-eyebrow leading-normal text-subtle">{children}</span>;
}

function JobRule() {
  const t = useDraftCopy(AUTOMATION_COPY);
  const locale = useLocale();
  const starts = describeScheduleStarts(lateOrdersJob(t), CONTEXT, undefined, locale);
  return (
    <>
      <RuleRow label={m.automation_starts({}, { locale })}>
        <RuleHeadline icon={Clock3}>{starts.headline}</RuleHeadline>
        <RuleSub>{starts.sub}</RuleSub>
        <AutomationNextRuns className="mt-2.5" runs={starts.nextRuns} />
      </RuleRow>
      <RuleRow label={t.checkTitle}>
        <RuleHeadline icon={Globe}>status.fastparcel.example</RuleHeadline>
        <RuleSub>{t.checkHint}</RuleSub>
      </RuleRow>
    </>
  );
}

function TriggerRule({ template }: { template: TemplateId }) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const locale = useLocale();
  return (
    <>
      <RuleRow label={m.automation_starts({}, { locale })}>
        <RuleHeadline icon={template === "file" ? FilePenLine : GithubLogo}>
          {template === "file" ? t.whenFile : t.whenIssue}
        </RuleHeadline>
        <RuleSub>{template === "file" ? t.everyFile : t.everyIssue}</RuleSub>
      </RuleRow>
      <RuleRow label={m.automation_only_if({}, { locale })}>
        <span className="flex flex-col gap-1 text-form-input font-medium text-fg-strong">
          {TEMPLATES[template].rows.map(row => (
            <span key={row.id}>{rowPhrase(t, row)}</span>
          ))}
        </span>
      </RuleRow>
    </>
  );
}
