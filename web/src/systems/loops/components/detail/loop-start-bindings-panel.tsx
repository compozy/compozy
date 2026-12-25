import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight, Plus, Zap } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import { Button, buttonVariants, Pill, SkeletonRegion, SkeletonText, StatusDot } from "@compozy/ui";

import {
  bindingKindLabel,
  bindingsGist,
  countLoopBindings,
  loopAutomateStarts,
  type LoopBindingRow,
} from "../../lib/loop-bindings";
import { placeholderSlots } from "../../lib/placeholder-slots";
import { LoopRailSection } from "../loop-rail-section";

interface LoopStartBindingsPanelProps {
  /** The Loop the automations start; the footer links to its filtered Automations list. */
  loopName: string;
  /** The DSL `start[]` allowlist kinds, read-only (edited only in the definition). */
  declaredKinds: readonly string[];
  /** Attached loop-target automations for this Loop (via the `loop=<name>` filter). */
  bindings: readonly LoopBindingRow[];
  jobs?: LoopBindingPagination;
  triggers?: LoopBindingPagination;
  isLoading?: boolean;
}

export interface LoopBindingPagination {
  error?: Error | null;
  hasMore: boolean;
  isFetchingMore: boolean;
  loadMore: () => void;
  loaded: number;
  total: number;
}

export function LoopStartBindingsPanel({
  loopName,
  declaredKinds,
  bindings,
  jobs,
  triggers,
  isLoading = false,
}: LoopStartBindingsPanelProps) {
  const locale = useLocale();

  const counts = countLoopBindings(bindings.length, jobs, triggers);
  const unknown = !isLoading && counts.total === 0 && Boolean(jobs?.error ?? triggers?.error);
  return (
    <LoopRailSection
      data-testid="loop-start-bindings"
      // "Manual only" would be a claim about a read that has not answered, or that failed.
      gist={
        isLoading ? (
          <SkeletonText className="ml-auto w-24" />
        ) : unknown ? (
          m.loops_couldnt_load({}, { locale })
        ) : (
          bindingsGist(counts.total, locale)
        )
      }
      icon={<Zap aria-hidden="true" className="size-3.5" />}
      title={m.loops_automations_2({}, { locale })}
    >
      <div className="[&>*:first-child]:border-t-0">
        {counts.paginated && counts.hasMore ? (
          <p
            className="border-t border-line-soft px-4 py-2 text-form-hint text-faint"
            data-testid="loop-bindings-progress"
          >
            {m.loops_showing({}, { locale })} {counts.loaded} {m.loops_of({}, { locale })}{" "}
            {counts.total}
          </p>
        ) : null}
        {unknown ? null : <LoopBindingsList bindings={bindings} isLoading={isLoading} />}
        <LoopBindingsPageError pagination={jobs} />
        <LoopBindingsPageError pagination={triggers} />
        <LoopBindingsLoadMore jobs={jobs} triggers={triggers} />
        <LoopBindingsFooter
          declaredKinds={declaredKinds}
          loopName={loopName}
          total={counts.total}
        />
      </div>
    </LoopRailSection>
  );
}

function LoopBindingsList({
  bindings,
  isLoading,
}: {
  bindings: readonly LoopBindingRow[];
  isLoading: boolean;
}) {
  const locale = useLocale();

  if (isLoading) {
    return (
      <SkeletonRegion label={m.loops_loading_automations({}, { locale })}>
        {placeholderSlots("binding", 2).map(slot => (
          <div
            aria-hidden="true"
            className="border-t border-line-soft px-4 py-2.5 first-of-type:border-t-0"
            key={slot.id}
          >
            <SkeletonText className="w-32 text-form-label" />
            <SkeletonText className="mt-1 ml-3.5 w-40 text-form-hint" />
          </div>
        ))}
      </SkeletonRegion>
    );
  }
  if (bindings.length === 0) {
    return (
      <p
        className="border-t border-line-soft px-4 py-3 text-form-hint leading-relaxed text-subtle"
        data-testid="loop-bindings-empty"
      >
        {m.loops_runs_only_when_you_start_it({}, { locale })}
      </p>
    );
  }
  return bindings.map(binding => <LoopBindingItem key={binding.id} binding={binding} />);
}

function LoopBindingItem({ binding }: { binding: LoopBindingRow }) {
  const locale = useLocale();

  return (
    <div
      className="border-t border-line-soft px-4 py-2.5"
      data-testid="loop-binding-row"
      data-enabled={binding.enabled}
    >
      <div className="flex min-w-0 items-center gap-2">
        <StatusDot
          label={binding.enabled ? m.loops_on({}, { locale }) : m.loops_off_2({}, { locale })}
          size="sm"
          tone={binding.enabled ? "success" : "faint"}
        />
        <span
          className={`min-w-0 wrap-anywhere text-form-label ${
            binding.enabled ? "text-fg-strong" : "text-muted-foreground"
          }`}
        >
          {binding.name}
        </span>
        <Pill className="ms-auto shrink-0" size="xs" tone="neutral">
          {bindingKindLabel(binding.kind, locale)}
        </Pill>
      </div>
      <div className="mt-1 ps-3.5 wrap-anywhere text-form-hint text-subtle">{binding.meta}</div>
    </div>
  );
}

function LoopBindingsPageError({ pagination }: { pagination?: LoopBindingPagination }) {
  if (!pagination?.error) return null;
  return (
    <p className="border-t border-line-soft px-4 py-2 text-form-hint text-destructive" role="alert">
      {pagination.error.message}
    </p>
  );
}

function LoopBindingsLoadMore({
  jobs,
  triggers,
}: {
  jobs?: LoopBindingPagination;
  triggers?: LoopBindingPagination;
}) {
  const locale = useLocale();

  if (!jobs?.hasMore && !triggers?.hasMore) return null;
  return (
    <div className="flex flex-wrap gap-2 border-t border-line-soft px-4 py-2.5">
      {jobs?.hasMore ? (
        <LoadMoreButton
          idleLabel={m.loops_load_more_schedules({}, { locale })}
          loadingLabel={m.loops_loading_schedules({}, { locale })}
          pagination={jobs}
          testId="loop-bindings-load-more-jobs"
        />
      ) : null}
      {triggers?.hasMore ? (
        <LoadMoreButton
          idleLabel={m.loops_load_more_event_automations({}, { locale })}
          loadingLabel={m.loops_loading_event_automations({}, { locale })}
          pagination={triggers}
          testId="loop-bindings-load-more-triggers"
        />
      ) : null}
    </div>
  );
}

function LoadMoreButton({
  pagination,
  idleLabel,
  loadingLabel,
  testId,
}: {
  pagination: LoopBindingPagination;
  idleLabel: string;
  loadingLabel: string;
  testId: string;
}) {
  return (
    <Button
      aria-busy={pagination.isFetchingMore}
      data-testid={testId}
      disabled={pagination.isFetchingMore}
      onClick={pagination.loadMore}
      size="sm"
      type="button"
      variant="ghost"
    >
      {pagination.isFetchingMore ? loadingLabel : idleLabel}
    </Button>
  );
}

/** Links the count to the Loop's automations, or says the Loop only starts by hand. */
function LoopBindingsFooter({
  declaredKinds,
  loopName,
  total,
}: {
  declaredKinds: readonly string[];
  loopName: string;
  total: number;
}) {
  const locale = useLocale();

  if (total > 0) {
    return (
      <div className="border-t border-line-soft px-2 py-1.5">
        <Link
          className={buttonVariants({ size: "sm", variant: "ghost" })}
          data-testid="loop-bindings-open-automations"
          search={{ loop: loopName }}
          to="/automations"
        >
          {bindingsGist(total, locale)}
          <ArrowRight aria-hidden="true" className="size-3" />
        </Link>
      </div>
    );
  }
  if (loopAutomateStarts(declaredKinds).length > 0) return null;
  return (
    <div className="flex items-center gap-1.5 border-t border-line-soft px-4 py-2.5 text-badge text-faint">
      <Plus aria-hidden="true" className="size-3" />
      {m.loops_this_loop_can_only_be_started_by_hand({}, { locale })}
    </div>
  );
}
