/** A collapsed group never hides: it states how many attempts it holds and every outcome (BR-06). */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  TreeBranch,
  TreeBranchNode,
} from "@compozy/ui";

import { clock, number } from "../case-tracking-shared/format";
import {
  agentText,
  attemptLabel,
  attemptTitle,
  relationLabel,
} from "../case-tracking-shared/labels";
import { EvidenceTag, OutcomeCounts, OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case, Step } from "../case-tracking-shared/model";
import {
  gapsFor,
  rankOf,
  startEvidence,
  type GroupRow,
  type OutcomeCount,
} from "../case-tracking-shared/selectors";
import { AttemptDetail } from "./attempt-detail";
import type { CaseViewModel } from "./use-case-view";

const CHEVRON =
  "size-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none";

/** One fact under a closed row: the sender's words are elsewhere, so this stays short. */
function RowNotes({ data, row }: { data: Case; row: GroupRow }) {
  const locale = useLocale();
  const { attempt } = row;
  const evidence = startEvidence(data, attempt);
  const shared = attempt.shared_with_case_ids?.length;
  const deleted = gapsFor(data, attempt.id).some(gap => gap.kind === "session_deleted");
  if (evidence === "recorded" && !shared && !deleted && !attempt.relation) return null;
  return (
    <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
      {attempt.relation ? relationLabel(attempt.relation.kind, locale) : null}
      {shared ? (
        <span>{m.cases_shared_by({ count: number(shared + 1, locale) }, { locale })}</span>
      ) : null}
      {deleted ? <span>{m.cases_gap_session_deleted({}, { locale })}</span> : null}
      {evidence === "recorded" ? null : <EvidenceTag evidence={evidence} />}
    </span>
  );
}

export function AttemptRow({
  model,
  row,
  groupId,
}: {
  model: CaseViewModel;
  row: GroupRow;
  groupId: string;
}) {
  const locale = useLocale();
  const { attempt, step } = row;
  const { data } = model;
  const open = model.selectedId === attempt.id;
  const denied = attempt.session?.accessible === false;
  return (
    <TreeBranchNode className="[--branch-arm:1.375rem]">
      <button
        aria-expanded={open}
        className="flex min-h-11 w-full min-w-0 items-center gap-3 rounded-md px-2 py-1.5 text-left outline-none transition-colors duration-fast hover:bg-surface-2 focus-visible:shadow-focus-ring"
        data-attempt={attempt.id}
        data-nav={attempt.id}
        data-nav-group={groupId}
        onClick={() => model.select(open ? null : attempt.id)}
        type="button"
      >
        <StepFace denied={denied} size={20} step={step} />
        <span className="flex min-w-0 flex-1 flex-col gap-x-2 @2xl/case:flex-row @2xl/case:items-baseline">
          <span className="shrink-0 text-small-body font-medium text-fg">
            {agentText(step, locale)}
          </span>
          <span className="min-w-0 wrap-anywhere text-small-body text-muted-foreground @2xl/case:truncate">
            {attemptTitle(attempt, locale)}
          </span>
          <span className="inline-flex items-center gap-1.5 text-xs text-fg-2 @md/case:hidden">
            <OutcomeMark
              className="size-3"
              status={attempt.waiting_on === "operator" ? "needs_you" : rankOf(attempt)}
            />
            {attemptLabel(attempt, locale)}
          </span>
        </span>
        <span className="hidden shrink-0 items-center gap-1.5 text-xs text-fg-2 @md/case:inline-flex">
          <OutcomeMark
            className="size-3"
            status={attempt.waiting_on === "operator" ? "needs_you" : rankOf(attempt)}
          />
          {attemptLabel(attempt, locale)}
        </span>
        <span className="hidden min-w-10 shrink-0 text-right text-xs text-subtle tabular-nums @2xl/case:block">
          {attempt.started_at ? clock(attempt.started_at, locale) : null}
        </span>
        <ChevronRight aria-hidden="true" className={cn(CHEVRON, open && "rotate-90")} />
      </button>
      {open ? null : (
        <div className="pb-1 pl-10 empty:hidden">
          <RowNotes data={data} row={row} />
        </div>
      )}
      {open ? (
        <AttemptDetail
          attempt={attempt}
          className="pt-2 pr-2 pb-5 pl-3 @md/case:pl-10"
          data={data}
          owner={attempt.id}
        />
      ) : null}
    </TreeBranchNode>
  );
}

/** Pages of one step. The group already states every total, so a page only adds rows. */
export function AttemptPager({ model, step }: { model: CaseViewModel; step: Step }) {
  const locale = useLocale();
  if (!step.next_cursor) return null;
  const loaded = step.attempts.length;
  const failed = model.failedStep === step.id;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 pl-2 text-xs text-muted-foreground">
      <Button
        data-nav={`more-${step.id}`}
        onClick={() => model.loadAttempts(step.id)}
        size="sm"
        type="button"
        variant="secondary"
      >
        {failed
          ? m.cases_try_again({}, { locale })
          : m.cases_load_more(
              { count: number(Math.min(20, step.attempts_total - loaded), locale) },
              { locale }
            )}
      </Button>
      <span role="status">
        {failed
          ? m.cases_page_failed({}, { locale })
          : m.cases_loaded_of(
              { loaded: number(loaded, locale), total: number(step.attempts_total, locale) },
              { locale }
            )}
      </span>
    </div>
  );
}

export function AttemptGroup({
  model,
  id,
  label,
  outcomes,
  rows,
  steps = [],
  preview,
}: {
  model: CaseViewModel;
  id: string;
  label: ReactNode;
  outcomes: readonly OutcomeCount[];
  rows: readonly GroupRow[];
  /** Steps whose attempts load in pages. */
  steps?: readonly Step[];
  /** Content that stays readable while the group is closed. */
  preview?: ReactNode;
}) {
  const open = model.openGroups.has(id);
  return (
    <Collapsible className="mt-1" onOpenChange={() => model.toggleGroup(id)} open={open}>
      <CollapsibleTrigger
        className="group/more flex min-h-8 w-full items-start gap-2 rounded-md py-1.5 pr-2 text-left text-small-body text-fg-2 outline-none transition-colors duration-fast hover:text-fg-strong focus-visible:shadow-focus-ring"
        data-nav={`group-${id}`}
        data-testid={`group-${id}`}
      >
        <ChevronRight
          aria-hidden="true"
          className={cn(CHEVRON, "mt-0.75 group-data-panel-open/more:rotate-90")}
        />
        <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
          <span className="min-w-0 wrap-anywhere">{label}</span>
          <OutcomeCounts outcomes={outcomes} />
        </span>
      </CollapsibleTrigger>
      {open ? null : preview}
      <CollapsibleContent className="pt-1 pl-1.75">
        <TreeBranch>
          {rows.map(row => (
            <AttemptRow groupId={`group-${id}`} key={row.attempt.id} model={model} row={row} />
          ))}
        </TreeBranch>
        {steps.map(step => (
          <AttemptPager key={step.id} model={model} step={step} />
        ))}
      </CollapsibleContent>
    </Collapsible>
  );
}
