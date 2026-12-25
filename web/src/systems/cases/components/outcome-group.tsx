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
  MonoId,
  TreeBranch,
  TreeBranchNode,
} from "@compozy/ui";

import type { CaseViewModel } from "../hooks/use-case-view";
import { usePagerFocus } from "../hooks/use-pager-focus";
import { clock, duration, number, plural } from "../lib/format";
import {
  agentText,
  attemptDuration,
  attemptLabel,
  attemptTitle,
  gapLabel,
  relationLabel,
} from "../lib/labels";
import { countRows, nestedRows, nestGroup, type NestedRow } from "../lib/nesting";
import { OutcomeCounts } from "../lib/outcome-counts";
import { gapsFor, markOf, startEvidence, type GroupRow, type OutcomeCount } from "../lib/selectors";
import { relationKindOf, type Case, type Step } from "../types";
import { AttemptDetail } from "./attempt-detail";
import { EvidenceTag } from "./evidence";
import { OutcomeMark } from "./outcome-mark";
import { StepFace } from "./step-face";
import { UntrustedText } from "./untrusted-text";

const CHEVRON =
  "size-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none";

/** One fact under a closed row: the sender's words are elsewhere, so this stays short. */
function RowNotes({ data, row }: { data: Case; row: GroupRow }) {
  const locale = useLocale();
  const { attempt } = row;
  const evidence = startEvidence(data, attempt);
  const relation = relationKindOf(attempt.relation?.kind);
  const shared = attempt.shared_with_case_ids?.length;
  const gaps = gapsFor(data, attempt.id);
  const { error } = attempt;
  if (evidence === "recorded" && !shared && gaps.length === 0 && !relation && !error) return null;
  return (
    <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
      {relation ? relationLabel(relation, locale) : null}
      {shared ? (
        <span>{m.cases_shared_by({ count: number(shared + 1, locale) }, { locale })}</span>
      ) : null}
      {gaps.map(gap => (
        <span key={gap.id}>{gapLabel(gap, agentText(row.step, locale), locale)}</span>
      ))}
      {evidence === "recorded" ? null : <EvidenceTag evidence={evidence} />}
      {error ? (
        <span className="flex w-full min-w-0 flex-wrap items-baseline gap-x-2">
          {error.code ? <MonoId className="min-w-0 max-w-full" value={error.code} /> : null}
          <UntrustedText className="min-w-0 text-fg-2">{error.detail}</UntrustedText>
        </span>
      ) : null}
    </span>
  );
}

function AttemptState({ row, className }: { row: GroupRow; className: string }) {
  const locale = useLocale();
  const length = attemptDuration(row.attempt, locale);
  return (
    <span className={className}>
      <OutcomeMark className="size-3" status={markOf(row.attempt)} />
      <span>{attemptLabel(row.attempt, locale)}</span>
      {length ? <span className="text-subtle tabular-nums">{length}</span> : null}
    </span>
  );
}

/** The levels that an attempt ran, closed with their count and outcomes (US-006 EC-2). */
function NestedLevel({ model, row, below }: NestedRow & { model: CaseViewModel }) {
  const locale = useLocale();
  if (below.length === 0) return null;
  return (
    <div className="pl-10">
      <OutcomeGroup
        id={nestGroup(row.attempt.id)}
        navGroup={row.attempt.id}
        label={plural(below.length, m.cases_nested_one, m.cases_nested_other, locale)}
        model={model}
        outcomes={countRows(below)}
        rows={below}
      />
    </div>
  );
}

export function AttemptRow({
  model,
  row,
  groupId,
  below = [],
}: {
  model: CaseViewModel;
  row: GroupRow;
  groupId: string;
  below?: GroupRow[];
}) {
  const locale = useLocale();
  const { attempt, step } = row;
  const { data } = model;
  const open = model.selectedId === attempt.id;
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
        <StepFace size={20} step={step} />
        <span className="flex min-w-0 flex-1 flex-col gap-x-2 @2xl/case:flex-row @2xl/case:items-baseline">
          <span className="shrink-0 text-small-body font-medium text-fg">
            {agentText(step, locale)}
          </span>
          <UntrustedText className="min-w-0 text-small-body text-muted-foreground @2xl/case:truncate">
            {attemptTitle(attempt, locale)}
          </UntrustedText>
          <AttemptState
            className="inline-flex items-center gap-1.5 text-xs text-fg-2 @md/case:hidden"
            row={row}
          />
        </span>
        <AttemptState
          className="hidden shrink-0 items-center gap-1.5 text-xs text-fg-2 @md/case:inline-flex"
          row={row}
        />
        <span className="hidden min-w-10 shrink-0 text-right text-xs text-subtle tabular-nums @2xl/case:block">
          {attempt.started_at ? clock(attempt.started_at, locale) : null}
        </span>
        <ChevronRight aria-hidden="true" className={cn(CHEVRON, open && "rotate-90")} />
      </button>
      {open ? (
        <AttemptDetail
          attempt={attempt}
          className="pt-2 pr-2 pb-5 pl-3 @md/case:pl-10"
          data={data}
          owner={attempt.id}
        />
      ) : (
        <div className="pb-1 pl-10 empty:hidden">
          <RowNotes data={data} row={row} />
        </div>
      )}
      <NestedLevel below={below} model={model} row={row} />
    </TreeBranchNode>
  );
}

/** How much of a long step is loaded, and the way to load more. The group states every total. */
export function PageNote({
  model,
  steps,
  groupId,
  onLoad,
}: {
  model: CaseViewModel;
  steps: readonly Step[];
  groupId: string;
  onLoad: () => void;
}) {
  const locale = useLocale();
  const notes = steps.map(step => {
    if (!step.next_cursor) return null;
    const state = model.paging.stateOf(step.id);
    return (
      <div className="flex flex-wrap items-center gap-3 py-2 pl-2 text-xs" key={step.id}>
        <Button
          aria-disabled={state === "loading"}
          data-nav={`more-${step.id}`}
          data-nav-group={groupId}
          onClick={() => {
            onLoad();
            model.paging.load(step.id);
          }}
          size="sm"
          type="button"
          variant="secondary"
        >
          {state === "failed"
            ? m.cases_try_again({}, { locale })
            : m.cases_load_more({ count: number(model.paging.next(step), locale) }, { locale })}
        </Button>
        {state === "failed" ? (
          <span className="text-destructive" role="alert">
            {m.cases_page_failed({}, { locale })}
          </span>
        ) : null}
        <span className="text-muted-foreground" role="status">
          {m.cases_loaded_of(
            {
              loaded: number(step.attempts.length, locale),
              total: number(step.attempts_total, locale),
            },
            { locale }
          )}
        </span>
      </div>
    );
  });
  return <>{notes}</>;
}

/** When the group's attempts ran, from the step totals: the first page does not change it. */
function GroupSpan({ steps }: { steps: readonly Step[] }) {
  const locale = useLocale();
  const starts = steps.flatMap(step => (step.first_started_at ? [step.first_started_at] : []));
  const ends = steps.flatMap(step => (step.last_ended_at ? [step.last_ended_at] : []));
  const from = starts.reduce<string | null>((low, at) => (low && low < at ? low : at), null);
  if (!from) return null;
  const to = ends.reduce<string | null>((high, at) => (high && high > at ? high : at), null);
  const text = to
    ? m.cases_time_range(
        {
          from: clock(from, locale),
          to: clock(to, locale),
          duration: duration(Date.parse(to) - Date.parse(from), locale),
        },
        { locale }
      )
    : m.cases_time_live({ from: clock(from, locale) }, { locale });
  return <span className="text-xs text-muted-foreground tabular-nums">{text}</span>;
}

export function OutcomeGroup({
  model,
  id,
  label,
  outcomes,
  rows,
  steps = [],
  preview,
  navGroup,
}: {
  model: CaseViewModel;
  id: string;
  label: ReactNode;
  outcomes: readonly OutcomeCount[];
  rows: readonly GroupRow[];
  /** Steps whose attempts the group holds; a step with more pages says how many are shown. */
  steps?: readonly Step[];
  /** Content that stays readable while the group is closed. */
  preview?: ReactNode;
  /** The row that holds this group. Left on a closed group goes there. */
  navGroup?: string;
}) {
  const open = model.openGroups.has(id);
  const { region, remember } = usePagerFocus(
    rows,
    steps.some(step => step.next_cursor)
  );
  return (
    <Collapsible className="mt-1" onOpenChange={() => model.toggleGroup(id)} open={open}>
      <CollapsibleTrigger
        className="group/more flex min-h-8 w-full items-start gap-2 rounded-md py-1.5 pr-2 text-left text-small-body text-fg-2 outline-none transition-colors duration-fast hover:text-fg-strong focus-visible:shadow-focus-ring"
        data-nav={`group-${id}`}
        data-nav-group={navGroup}
        data-testid={`group-${id}`}
      >
        <ChevronRight
          aria-hidden="true"
          className={cn(CHEVRON, "mt-0.75 group-data-panel-open/more:rotate-90")}
        />
        <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
          <span className="min-w-0 wrap-anywhere">{label}</span>
          <OutcomeCounts outcomes={outcomes} />
          <GroupSpan steps={steps} />
        </span>
      </CollapsibleTrigger>
      {open ? null : preview}
      <CollapsibleContent className="pt-1 pl-1.75" ref={region}>
        <TreeBranch>
          {nestedRows(model.data, rows).map(({ row, below }) => (
            <AttemptRow
              below={below}
              groupId={`group-${id}`}
              key={row.attempt.id}
              model={model}
              row={row}
            />
          ))}
        </TreeBranch>
        <PageNote groupId={`group-${id}`} model={model} onLoad={remember} steps={steps} />
      </CollapsibleContent>
    </Collapsible>
  );
}
