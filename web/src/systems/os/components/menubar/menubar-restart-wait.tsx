import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/restart";
import { useLocale } from "@compozy/i18n/react";
import { Clock } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Popover, PopoverContent, PopoverTrigger, StateGlyph } from "@compozy/ui";

import { isSingular } from "@/lib/plural";
import {
  distinctRestartWaits,
  restartWaitControlLabel,
  restartWaitKey,
  restartWaitLabel,
  restartWaitReasonText,
  type RestartWait,
  type ScheduledRestart,
} from "@/systems/settings";

import { useRestartWaitFocus } from "../../hooks/use-restart-wait-focus";

const VISIBLE_WAITS = 5;

export interface MenubarRestartWaitProps {
  schedule: ScheduledRestart;
  /** The version that a waiting update installs, when it is known. */
  version: string | null;
  isPending: boolean;
  onNow: () => void;
  onCancel: () => void;
  onOpenSession: (wait: RestartWait) => void;
}

/** The menubar says that a restart waits. Its popover says what for, and links to it. */
export function MenubarRestartWait({
  schedule,
  version,
  isPending,
  onNow,
  onCancel,
  onOpenSession,
}: MenubarRestartWaitProps) {
  const locale = useLocale();
  const [open, setOpen] = useState(false);
  const controlRef = useRestartWaitFocus(schedule.id);
  const isUpdate = schedule.action === "update";
  const label = restartWaitControlLabel(schedule, locale);
  const title =
    isUpdate && version ? m.restart_updates_version_when_idle({ version }, { locale }) : label;
  const waits = distinctRestartWaits(schedule.waits_for);
  const hidden = schedule.hidden.items;
  const hiddenValues = { count: hidden.toLocaleString(locale) };
  return (
    <Popover onOpenChange={setOpen} open={open}>
      <PopoverTrigger
        ref={controlRef}
        render={
          <Button
            aria-label={label}
            className="rounded-pill bg-fg/6 px-3 text-fg-2 hover:bg-fg/10 aria-expanded:bg-fg/10"
            data-state={schedule.state}
            data-testid="os-menubar-restart-wait"
            size="sm"
            type="button"
            variant="ghost"
          />
        }
      >
        <Clock aria-hidden="true" className="size-3.5" />
        <span className="max-sm:sr-only">{label}</span>
      </PopoverTrigger>
      <PopoverContent
        align="end"
        aria-label={title}
        className="w-88 max-w-[calc(100vw-1rem)] gap-0 p-0"
        data-testid="os-menubar-restart-wait-details"
      >
        <div className="flex flex-col gap-0.5 px-4 pt-3.5 pb-2.5">
          <h2 className="text-body font-medium text-fg-strong">{title}</h2>
          <p className="text-small-body text-muted-foreground">
            {waitText(schedule, waits.length, locale)}
          </p>
        </div>
        {waits.length > 0 ? (
          <WaitList
            onOpenSession={wait => {
              setOpen(false);
              onOpenSession(wait);
            }}
            waits={waits}
          />
        ) : null}
        {hidden > 0 ? (
          <p className="px-4 pb-3 text-meta text-muted-foreground">
            {isSingular(hidden, locale)
              ? m.restart_hidden_one(hiddenValues, { locale })
              : m.restart_hidden_other(hiddenValues, { locale })}
          </p>
        ) : null}
        <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
          <Button
            className="me-auto"
            disabled={isPending}
            onClick={onCancel}
            size="sm"
            type="button"
            variant="ghost"
          >
            {m.restart_cancel({}, { locale })}
          </Button>
          <Button
            disabled={isPending || schedule.immediate}
            onClick={onNow}
            size="sm"
            type="button"
            variant="neutral"
          >
            {isUpdate
              ? m.restart_update_now({}, { locale })
              : m.restart_restart_now({}, { locale })}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

function waitText(schedule: ScheduledRestart, count: number, locale: Locale): string {
  if (schedule.immediate) return m.restart_wait_immediate({}, { locale });
  if (count === 0 || schedule.hidden.items > 0) return m.restart_wait_idle({}, { locale });
  return isSingular(count, locale)
    ? m.restart_wait_ends_one({}, { locale })
    : m.restart_wait_ends_other({}, { locale });
}

function WaitList({
  waits,
  onOpenSession,
}: {
  waits: readonly RestartWait[];
  onOpenSession: (wait: RestartWait) => void;
}) {
  const locale = useLocale();
  const [expanded, setExpanded] = useState(false);
  // One row behind a button costs the same height as the button.
  const folds = waits.length > VISIBLE_WAITS + 1;
  const shown = folds && !expanded ? waits.slice(0, VISIBLE_WAITS) : waits;
  return (
    <div className="flex max-h-[min(24rem,50dvh)] flex-col overflow-y-auto px-2 pb-2">
      <ul className="flex flex-col">
        {shown.map(wait => (
          <li key={restartWaitKey(wait)}>
            {wait.session_id ? (
              <button
                className="flex min-h-11 w-full min-w-0 items-center gap-3 rounded-md px-2 py-1.5 text-start outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset"
                onClick={() => onOpenSession(wait)}
                type="button"
              >
                <WaitRow wait={wait} />
              </button>
            ) : (
              <div className="flex min-h-11 min-w-0 items-center gap-3 px-2 py-1.5">
                <WaitRow wait={wait} />
              </div>
            )}
          </li>
        ))}
      </ul>
      {folds ? (
        <Button
          aria-expanded={expanded}
          className="mx-2 mt-1 self-start"
          onClick={() => setExpanded(value => !value)}
          size="sm"
          type="button"
          variant="ghost"
        >
          {expanded
            ? m.restart_show_fewer({}, { locale })
            : m.restart_show_more(
                { count: (waits.length - VISIBLE_WAITS).toLocaleString(locale) },
                { locale }
              )}
        </Button>
      ) : null}
    </div>
  );
}

function WaitRow({ wait }: { wait: RestartWait }) {
  const locale = useLocale();
  const isAgent = wait.reason !== "terminal_typing" && wait.reason !== "drain_active";
  return (
    <>
      <StateGlyph size="md" state={isAgent ? "running" : "attention"} />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-small-body font-medium text-fg-strong">
          {restartWaitLabel(wait, locale)}
        </span>
        <span className="truncate text-meta text-muted-foreground">
          {[restartWaitReasonText(wait.reason, locale), wait.workspace_name]
            .filter(Boolean)
            .join(" · ")}
        </span>
      </span>
    </>
  );
}
