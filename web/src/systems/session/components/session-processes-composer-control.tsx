import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { Cpu } from "@compozy/ui/icons";

import {
  Button,
  InputGroupButton,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from "@compozy/ui";

import { processControlLabel } from "../lib/session-processes";
import { SessionProcessList, type SessionProcessListProps } from "./session-process-list";

export interface SessionProcessesComposerControlProps extends Omit<
  SessionProcessListProps,
  "placeholderCount" | "stopAllExcludesTools"
> {
  /** Process trees the session left running; the trigger shows only while it is positive. */
  count: number;
  /**
   * Stops every tree the session left running. Tool calls still running in the agent's turn
   * are left to it; offered while a Background or Terminal tree is listed.
   */
  onStopAll?: () => void;
  /** The popover opened or closed; the owner reads the list while it is open. */
  onOpenChange?: (open: boolean) => void;
  /** Opens with the popover shown (prototypes and stories). */
  defaultOpen?: boolean;
}

/**
 * The composer's processes control: shown only while the session has processes
 * still running, including after it stops or is archived, so a dev server an
 * agent left behind never runs unseen. Its popover lists each process tree with its
 * ports and a Stop for its whole tree, plus Stop all.
 */
export function SessionProcessesComposerControl({
  count,
  onStopAll,
  onOpenChange,
  defaultOpen,
  ...list
}: SessionProcessesComposerControlProps) {
  const locale = useLocale();

  if (count <= 0) return null;
  const stoppingAll = list.stopping === "all";
  const canStopAll =
    onStopAll !== undefined &&
    list.trees.some(tree => tree.kind !== "tool") &&
    !list.missing &&
    list.supported !== false;
  return (
    <Popover defaultOpen={defaultOpen} onOpenChange={open => onOpenChange?.(open)}>
      <PopoverTrigger
        render={
          <InputGroupButton
            type="button"
            size="tool"
            aria-label={processControlLabel(count, locale)}
            data-testid="composer-processes-button"
            className="shrink-0 data-[popup-open]:bg-surface-2"
          />
        }
      >
        <Cpu aria-hidden="true" className="size-4" />
        <span className="font-mono text-mono-id tabular-nums">{count}</span>
      </PopoverTrigger>
      <PopoverContent
        side="top"
        align="start"
        className="max-h-[var(--available-height)] w-96 max-w-[calc(100vw-2rem)] gap-2 overflow-y-auto overscroll-contain"
        data-testid="composer-processes-popover"
      >
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1 px-0.5">
          <PopoverTitle className="text-transcript-meta font-semibold text-fg-strong">
            {m.composer_processes({}, { locale })}
          </PopoverTitle>
          <span className="text-transcript-caption text-subtle">
            {m.composer_started_by_this_session({}, { locale })}
          </span>
          {canStopAll ? (
            <Button
              type="button"
              variant="quiet"
              size="xs"
              className="ml-auto"
              disabled={Boolean(list.stopping)}
              onClick={onStopAll}
              data-testid="composer-processes-stop-all"
            >
              {stoppingAll
                ? m.composer_stopping({}, { locale })
                : m.composer_stop_all({}, { locale })}
            </Button>
          ) : null}
        </div>
        <SessionProcessList {...list} placeholderCount={count} stopAllExcludesTools={canStopAll} />
      </PopoverContent>
    </Popover>
  );
}
