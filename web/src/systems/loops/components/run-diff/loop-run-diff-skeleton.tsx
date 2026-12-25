import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import {
  Empty,
  ListGroupHeader,
  PillGroup,
  Skeleton,
  SkeletonRegion,
  SkeletonText,
} from "@compozy/ui";
import { GitCompare } from "@compozy/ui/icons";

import { placeholderSlots } from "../../lib/placeholder-slots";
import { DIFF_GROUP_CLASS, DIFF_ROW_CLASS, DIFF_VIEW_CLASS } from "./loop-run-diff-parts";

const noop = () => undefined;

function DiffGroupSkeleton({ rows }: { rows: number }) {
  return (
    <section aria-hidden="true" className={DIFF_GROUP_CLASS}>
      <ListGroupHeader
        className="px-3"
        count={<SkeletonText className="w-3" />}
        label={<SkeletonText className="w-16" />}
      />
      <ul>
        {placeholderSlots("diff-row", rows).map(slot => (
          <li className={DIFF_ROW_CLASS} key={slot.id}>
            <Skeleton className="mt-0.5 size-3.5 shrink-0 rounded-full" />
            <div className="min-w-0 flex-1">
              <SkeletonText className="w-32 text-small-body font-medium" />
              <SkeletonText className="mt-1 w-3/4 text-form-hint leading-relaxed" />
              <SkeletonText className="mt-1 w-24 font-mono text-mono-id" />
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** The comparison's change groups before the diff has been read. Presentational. */
export function LoopRunDiffBodySkeleton() {
  return (
    <div className="flex flex-col gap-4">
      <DiffGroupSkeleton rows={3} />
      <DiffGroupSkeleton rows={2} />
    </div>
  );
}

/** The pickers' real heading and mode switch over select-shaped placeholders for the runs. */
function DiffPickersSkeleton() {
  const locale = useLocale();

  return (
    <div aria-hidden="true" className="flex flex-wrap items-end gap-x-4 gap-y-3">
      <div className="flex flex-col gap-1.5">
        <span className="eyebrow text-subtle">{m.loops_compare({}, { locale })}</span>
        <PillGroup
          aria-label={m.loops_what_to_compare_against({}, { locale })}
          items={[
            { value: "generation", label: m.loops_round({}, { locale }), disabled: true },
            { value: "run", label: m.loops_run_noun({}, { locale }), disabled: true },
          ]}
          onChange={noop}
          value="generation"
        />
      </div>
      {[m.loops_base({}, { locale }), m.loops_against({}, { locale })].map(label => (
        <div className="flex min-w-0 flex-col gap-1.5 @max-xl/comparison:w-full" key={label}>
          <span className="eyebrow text-subtle">{label}</span>
          <Skeleton className="h-control-compact w-full @xl/comparison:w-44" />
        </div>
      ))}
    </div>
  );
}

/**
 * The compare page before the run has answered: the pickers' heading, mode switch and labels over
 * placeholders, then the diff's groups, or the unselected prompt when the route names no
 * comparison (which is static, so it is real).
 */
export function LoopRunDiffPageSkeleton({ hasComparison }: { hasComparison: boolean }) {
  const locale = useLocale();

  return (
    <SkeletonRegion
      data-testid="loop-run-diff-loading"
      label={m.loops_loading_comparison({}, { locale })}
    >
      <div className={DIFF_VIEW_CLASS}>
        <DiffPickersSkeleton />
        {hasComparison ? <LoopRunDiffBodySkeleton /> : null}
      </div>
      {hasComparison ? null : (
        <Empty
          className="mt-4"
          data-testid="loop-run-diff-unselected"
          description={m.loops_pick_what_to_compare_with_another_round_of({}, { locale })}
          framed
          icon={GitCompare}
          title={m.loops_nothing_compared_yet({}, { locale })}
          titleAs="h3"
        />
      )}
    </SkeletonRegion>
  );
}
