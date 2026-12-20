import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { ChevronDown } from "@compozy/ui/icons";
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Eyebrow,
  Skeleton,
  SkeletonRegion,
  SkeletonText,
  Spinner,
} from "@compozy/ui";
import { placeholderSlots } from "../../lib/placeholder-slots";
import type { GoalTurnsRead } from "../../hooks/use-goal-turns";
import { GoalTurnTimeline } from "./goal-turn-timeline";

/** Exposes paginated Goal history with loading, retry, and retained-data states. */
export function LoopRunTurnsDisclosure({ read, isLive }: { read: GoalTurnsRead; isLive: boolean }) {
  const locale = useLocale();

  return (
    <Collapsible className="border-t border-line-soft p-4">
      <CollapsibleTrigger className="group inline-flex min-h-6 items-center gap-1.5 rounded-xs px-1 text-badge font-medium text-muted-foreground hover:text-fg-strong focus-visible:outline-none focus-visible:shadow-focus-ring">
        <Eyebrow className="text-muted-foreground">{m.loops_goal_turns({}, { locale })}</Eyebrow>
        <span className="font-mono text-mono-id tabular-nums text-faint">
          {read.turns.length}
          {read.hasMore ? "+" : ""}
        </span>
        <ChevronDown
          aria-hidden="true"
          className="size-3 -rotate-90 app-motion-safe:transition-transform group-data-panel-open:rotate-0"
        />
      </CollapsibleTrigger>
      <CollapsibleContent>
        {read.isError ? (
          <div role="alert" className="mt-3 text-small-body text-destructive">
            {m.loops_could_not_load_goal_turns({}, { locale })}{" "}
            {read.turns.length > 0
              ? m.loops_showing_the_last_available_history({}, { locale })
              : ""}
            {read.onRetry ? (
              <Button onClick={read.onRetry} size="sm" variant="ghost">
                {m.loops_try_again({}, { locale })}
              </Button>
            ) : null}
          </div>
        ) : null}
        {read.isLoading ? (
          <SkeletonRegion
            className="mt-3 flex flex-col gap-3"
            label={m.loops_loading_goal_turns({}, { locale })}
          >
            {placeholderSlots("turn", 2).map(slot => (
              <div aria-hidden="true" className="flex items-start gap-3" key={slot.id}>
                <Skeleton className="mt-0.5 size-4 shrink-0 rounded-full" />
                <div className="min-w-0 flex-1">
                  <SkeletonText className="w-40 text-small-body" />
                  <SkeletonText className="mt-1 w-3/4 text-form-label" />
                </div>
              </div>
            ))}
          </SkeletonRegion>
        ) : null}
        {read.turns.length > 0 || (!read.isLoading && !read.isError) ? (
          <GoalTurnTimeline turns={read.turns} live={isLive} className="mt-3" />
        ) : null}
        {read.hasMore && read.onLoadMore ? (
          <Button
            className="mt-2"
            disabled={read.isLoadingMore}
            onClick={read.onLoadMore}
            size="sm"
            variant="ghost"
          >
            {read.isLoadingMore ? <Spinner className="size-3.5" /> : null}
            {m.loops_load_more_turns({}, { locale })}
          </Button>
        ) : null}
      </CollapsibleContent>
    </Collapsible>
  );
}
