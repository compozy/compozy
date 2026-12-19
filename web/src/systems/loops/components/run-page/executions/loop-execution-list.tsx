import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Button, ScrollArea, Time, cn } from "@compozy/ui";

import {
  executionDisplayStatus,
  executionFailureWords,
  executionStatusChip,
} from "../../../lib/loop-execution-view";
import type { LoopExecution } from "../../../types";
import { LoopNodeStateChip } from "../loop-node-state-chip";

export interface LoopExecutionListProps {
  executions: readonly LoopExecution[];
  supersededBy: ReadonlyMap<string, { id: string; attempt: number }>;
  total: number;
  selectedId: string | null;
  hasMore: boolean;
  isLoadingMore?: boolean;
  onSelect: (executionId: string) => void;
  onLoadMore?: () => void;
}

/** Scrollable rail of a step's execution attempts, newest first. */
export function LoopExecutionList({
  executions,
  supersededBy,
  total,
  selectedId,
  hasMore,
  isLoadingMore = false,
  onSelect,
  onLoadMore,
}: LoopExecutionListProps) {
  const locale = useLocale();

  const remaining = Math.max(0, total - executions.length);
  return (
    <ScrollArea className="min-h-0 w-72 shrink-0 border-r border-line-soft">
      <ul className="flex flex-col p-2" data-testid="loop-execution-list">
        {executions.map(execution => {
          const displayStatus = executionDisplayStatus(
            execution.status,
            supersededBy.has(execution.id)
          );
          const failureWords = executionFailureWords(execution.failure_kind, locale);
          const when = execution.ended_at ?? execution.started_at ?? execution.queued_at;
          const isSelected = execution.id === selectedId;
          return (
            <li key={execution.id}>
              <button
                aria-current={isSelected ? "true" : undefined}
                className={cn(
                  "flex w-full flex-col gap-0.5 rounded-md px-2.5 py-2 text-left hover:bg-hover",
                  isSelected && "bg-selected hover:bg-selected"
                )}
                data-testid={`loop-execution-row-${execution.id}`}
                onClick={() => onSelect(execution.id)}
                type="button"
              >
                <span className="flex items-center justify-between gap-2">
                  <span className="font-mono text-mono-id text-fg-2">
                    {m.loops_attempt_2({}, { locale })} {execution.attempt}
                  </span>
                  <LoopNodeStateChip chip={executionStatusChip(displayStatus, locale)} />
                </span>
                <span className="flex items-center justify-between gap-2 text-form-hint text-faint">
                  <span className="min-w-0 truncate">
                    {failureWords && displayStatus !== "canceled" ? failureWords : null}
                  </span>
                  <Time className="shrink-0" iso={when} />
                </span>
              </button>
            </li>
          );
        })}
      </ul>
      {hasMore && onLoadMore ? (
        <div className="px-2 pb-3">
          <Button
            className="w-full"
            data-testid="loop-execution-list-load-more"
            disabled={isLoadingMore}
            onClick={onLoadMore}
            size="sm"
            type="button"
            variant="ghost"
          >
            {isLoadingMore
              ? m.loops_loading_older_attempts({}, { locale })
              : remaining > 0
                ? m.loops_show_remaining_older_value(
                    {
                      remaining,
                      value:
                        remaining === 1
                          ? m.loops_attempt({}, { locale })
                          : m.loops_attempts({}, { locale }),
                    },
                    { locale }
                  )
                : m.loops_show_older_attempts({}, { locale })}
          </Button>
        </div>
      ) : null}
    </ScrollArea>
  );
}
