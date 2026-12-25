import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useId, type ReactNode } from "react";
import { CircleDot, GitCompare, Info } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Empty,
  ListGroupHeader,
  Pill,
  SkeletonRegion,
} from "@compozy/ui";

import type { LoopDiffGroupView, LoopDiffView } from "../../lib/loop-run-diff-model";
import { LoopRunDiffInputs } from "./loop-run-diff-inputs";
import { LoopRunDiffRow } from "./loop-run-diff-row";
import { DIFF_GROUP_CLASS, DIFF_VIEW_CLASS } from "./loop-run-diff-parts";
import { LoopRunDiffBodySkeleton } from "./loop-run-diff-skeleton";

export interface LoopRunDiffViewProps {
  view: LoopDiffView | null;
  /** The comparison has not answered: its body shows the diff's skeleton. */
  isLoading?: boolean;

  error?: string;

  pickers?: ReactNode;
}

interface DiffBodyProps {
  view: LoopDiffView;
}

interface DiffGroupProps {
  group: LoopDiffGroupView;
}

const liveSideSentenceForLocale = (locale = getLocale()): Record<"base" | "against", string> => ({
  base: m.loops_the_left_run_is_still_running_results_may({}, { locale }),
  against: m.loops_the_right_run_is_still_running_results_may({}, { locale }),
});

function DiffGroup({ group }: DiffGroupProps) {
  const headingId = `loop-diff-group-${useId()}-heading`;
  return (
    <section
      aria-labelledby={headingId}
      className={DIFF_GROUP_CLASS}
      data-testid={`loop-diff-group-${group.change}`}
    >
      <ListGroupHeader
        className="px-3"
        count={group.rows.length}
        label={<span id={headingId}>{group.label}</span>}
      />
      <ul>
        {group.rows.map(row => (
          <LoopRunDiffRow key={row.key} row={row} />
        ))}
      </ul>
    </section>
  );
}

function DiffBody({ view }: DiffBodyProps) {
  const locale = useLocale();

  return (
    <>
      {view.hasDefinitionDivergence ? (
        <Alert data-testid="loop-diff-divergence" role="note" variant="info">
          <Info aria-hidden="true" />
          <AlertTitle>
            {m.loops_these_runs_used_different_versions_of_the_loop({}, { locale })}
          </AlertTitle>
          <AlertDescription>
            {m.loops_only_steps_in_both_are_compared_a_step({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
      {view.liveSide ? (
        <p
          className="flex flex-wrap items-center gap-2 text-form-hint text-muted-foreground"
          data-testid="loop-diff-live-side"
        >
          <Pill size="sm" tone="info">
            <CircleDot aria-hidden="true" />
            {m.loops_live_2({}, { locale })}
          </Pill>
          {liveSideSentenceForLocale(locale)[view.liveSide]}
        </p>
      ) : null}
      <LoopRunDiffInputs inputs={view.inputs} />
      {view.isEmpty ? (
        <Empty
          data-testid="loop-diff-empty"
          description={m.loops_both_runs_match_nothing_changed_reran_or_was({}, { locale })}
          framed
          icon={GitCompare}
          title={m.loops_no_differences({}, { locale })}
          titleAs="h3"
        />
      ) : (
        <div className="flex flex-col gap-4">
          {view.groups.map(group => (
            <DiffGroup group={group} key={group.change} />
          ))}
        </div>
      )}
    </>
  );
}

export function LoopRunDiffView({ view, isLoading, error, pickers }: LoopRunDiffViewProps) {
  const locale = useLocale();

  return (
    <section className={DIFF_VIEW_CLASS} data-testid="loop-run-diff-view">
      {pickers}
      {error ? (
        <Alert role="status" variant="neutral">
          <Info aria-hidden="true" />
          <AlertTitle>{m.loops_no_comparison_was_returned({}, { locale })}</AlertTitle>
          <AlertDescription>
            <span className="font-mono text-mono-id wrap-anywhere text-subtle">{error}</span>
          </AlertDescription>
        </Alert>
      ) : null}
      {!error && isLoading ? (
        <SkeletonRegion label={m.loops_loading_comparison({}, { locale })}>
          <LoopRunDiffBodySkeleton />
        </SkeletonRegion>
      ) : null}
      {!error && !isLoading && view ? <DiffBody view={view} /> : null}
    </section>
  );
}
