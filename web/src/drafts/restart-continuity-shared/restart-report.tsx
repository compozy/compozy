/** The restart report: what needs a person first, the rest in one fold, then earlier restarts. */
import { ChevronRight, MessageSquare } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Disclosure,
  StateGlyph,
  type StateGlyphState,
} from "@compozy/ui";

import { SettingsGroup } from "@/systems/settings/components/settings-group";

import type { RestartOutcome, RestartRecord, RestartReportItem } from "./model";
import { RestartItemIcon } from "./restart-item-parts";
import { countsLine, itemPlace } from "./restart-text";

/** What a click did with one open item. */
export type ItemProgress = "starting" | "done" | "refused";

const OUTCOME: Record<RestartOutcome, string> = {
  needs_you: "Needs you",
  continued: "Continued",
  relaunched: "Came back",
  reopened: "Waits as before",
  ended: "Ended",
};

function ReportRow({
  icon,
  label,
  mono,
  children,
  end,
}: {
  icon: ReactNode;
  label: string;
  mono: boolean;
  children: ReactNode;
  end?: ReactNode;
}) {
  return (
    <li className="flex min-h-14 min-w-0 items-center gap-3 px-4 py-2.5 not-first:border-t not-first:border-line-soft">
      <span className="grid size-4 shrink-0 place-items-center">{icon}</span>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span
          className={cn(
            "text-small-body wrap-anywhere text-fg-strong",
            mono ? "font-mono" : "font-medium"
          )}
        >
          {label}
        </span>
        <span className="text-meta text-pretty text-muted-foreground">{children}</span>
      </div>
      {end ? (
        <div className="flex shrink-0 items-center gap-2 text-meta text-muted-foreground">
          {end}
        </div>
      ) : null}
    </li>
  );
}

const PROGRESS: Record<ItemProgress, { glyph: StateGlyphState; text: string }> = {
  starting: { glyph: "running", text: "Starting" },
  done: { glyph: "running", text: "Running" },
  refused: { glyph: "attention", text: "Did not start" },
};
const ACTION_LABEL = {
  continue: "Continue",
  run_again: "Run again",
  open: "Open session",
} as const;

export function NeedsYouList({
  items,
  progress,
  onAct,
}: {
  items: readonly RestartReportItem[];
  progress: Readonly<Record<string, ItemProgress>>;
  onAct: (item: RestartReportItem) => void;
}) {
  return (
    <ul aria-label="Needs you" className="flex flex-col">
      {items.map(item => {
        const now = progress[item.id];
        const settled = now === "starting" || now === "done";
        const place = itemPlace(item);
        return (
          <ReportRow
            end={
              settled ? (
                PROGRESS[now].text
              ) : item.action ? (
                <Button
                  aria-label={`${ACTION_LABEL[item.action]}: ${item.label}`}
                  onClick={() => onAct(item)}
                  size="sm"
                  type="button"
                  variant={item.action === "open" ? "ghost" : "neutral"}
                >
                  {ACTION_LABEL[item.action]}
                </Button>
              ) : undefined
            }
            icon={<StateGlyph size="md" state={now ? PROGRESS[now].glyph : "attention"} />}
            key={item.id}
            label={item.label}
            mono={item.kind === "terminal"}
          >
            {settled ? place : [place, item.reason].filter(Boolean).join(" · ")}
          </ReportRow>
        );
      })}
    </ul>
  );
}

export function SettledList({
  items,
  progress = {},
  onAct,
}: {
  items: readonly RestartReportItem[];
  progress?: Readonly<Record<string, ItemProgress>>;
  onAct?: (item: RestartReportItem) => void;
}) {
  return (
    <ul className="flex flex-col">
      {items.map(item => {
        const now = progress[item.id];
        return (
          <ReportRow
            end={
              <>
                <span>{now ? PROGRESS[now].text : (item.reason ?? OUTCOME[item.outcome])}</span>
                {item.action === "run_again" && onAct && !now ? (
                  <Button
                    aria-label={`Run again: ${item.label}`}
                    onClick={() => onAct(item)}
                    size="sm"
                    type="button"
                    variant="ghost"
                  >
                    Run again
                  </Button>
                ) : null}
              </>
            }
            icon={
              item.kind === "turn" ? (
                <MessageSquare aria-hidden="true" className="size-3.5 text-subtle" />
              ) : (
                <RestartItemIcon kind={item.kind} />
              )
            }
            key={item.id}
            label={item.label}
            mono={item.kind === "terminal"}
          >
            {itemPlace(item)}
          </ReportRow>
        );
      })}
    </ul>
  );
}

export function SettledFold({
  items,
  progress,
  onAct,
  defaultOpen = false,
}: {
  items: readonly RestartReportItem[];
  progress: Readonly<Record<string, ItemProgress>>;
  onAct: (item: RestartReportItem) => void;
  defaultOpen?: boolean;
}) {
  const counts: RestartRecord["counts"] = {};
  for (const item of items) counts[item.outcome] = (counts[item.outcome] ?? 0) + 1;
  return (
    <Disclosure defaultOpen={defaultOpen} label={countsLine(counts)} size="md" variant="framed">
      <SettledList items={items} onAct={onAct} progress={progress} />
    </Disclosure>
  );
}

export function EarlierRestarts({
  records,
  openId,
}: {
  records: readonly RestartRecord[];
  openId?: string;
}) {
  return (
    <SettingsGroup title="Earlier restarts">
      <ul className="flex flex-col">
        {records.map(record => (
          <EarlierRow defaultOpen={record.id === openId} key={record.id} record={record} />
        ))}
      </ul>
    </SettingsGroup>
  );
}

function EarlierRow({ record, defaultOpen }: { record: RestartRecord; defaultOpen: boolean }) {
  const [open, setOpen] = useState(defaultOpen);
  const empty = record.items.length === 0;
  const text = (
    <>
      <ChevronRight
        aria-hidden="true"
        className={cn(
          "size-3.5 shrink-0 text-faint transition-transform duration-base ease-out motion-reduce:transition-none",
          open && "rotate-90",
          empty && "invisible"
        )}
      />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="text-small-body font-medium text-fg-strong">{record.title}</span>
        <span className="text-meta text-muted-foreground">{countsLine(record.counts)}</span>
      </span>
      <span className="shrink-0 text-meta text-muted-foreground tabular-nums">{record.when}</span>
    </>
  );
  const row = "flex min-h-14 w-full min-w-0 items-center gap-3 px-4 py-2.5 text-start";
  if (empty) {
    return <li className={cn(row, "not-first:border-t not-first:border-line-soft")}>{text}</li>;
  }
  return (
    <li className="not-first:border-t not-first:border-line-soft">
      <Collapsible onOpenChange={setOpen} open={open}>
        <CollapsibleTrigger
          className={cn(row, "outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset")}
          type="button"
        >
          {text}
        </CollapsibleTrigger>
        <CollapsibleContent className="border-t border-line-soft bg-sunken">
          <SettledList items={record.items} />
        </CollapsibleContent>
      </Collapsible>
    </li>
  );
}
