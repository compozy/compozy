/** The scheduled restart while it waits: one calm control in the system bar, and a question each hour. */
import { Clock, Info, TriangleAlert } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Alert,
  Button,
  Popover,
  PopoverContent,
  PopoverTrigger,
  StateGlyph,
  type StateGlyphState,
} from "@compozy/ui";

import type { RestartWaitReason } from "./model";

const VISIBLE_WAITS = 5;

const WAIT_GLYPH: Record<RestartWaitReason["kind"], StateGlyphState> = {
  turn: "running",
  subagent: "running",
  automation: "running",
  typing: "attention",
};

export interface RestartWaitControlProps {
  /** `Updates when idle` or `Restarts when idle`. */
  label: string;
  title: string;
  nowLabel: string;
  waits: readonly RestartWaitReason[];
  defaultOpen?: boolean;
  onNow: () => void;
  onCancel: () => void;
  onOpenWait: (id: string) => void;
}

/** The system bar says that a restart waits. Its popover says what for. */
export function RestartWaitControl({
  label,
  title,
  nowLabel,
  waits,
  defaultOpen = false,
  onNow,
  onCancel,
  onOpenWait,
}: RestartWaitControlProps) {
  return (
    <Popover defaultOpen={defaultOpen}>
      <PopoverTrigger
        render={
          <Button
            aria-label={label}
            className="rounded-pill bg-fg/6 px-3 text-fg-2 hover:bg-fg/10"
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
      >
        <div className="flex flex-col gap-0.5 px-4 pt-3.5 pb-2.5">
          <h2 className="text-body font-medium text-fg-strong">{title}</h2>
          <p className="text-small-body text-muted-foreground">
            You can keep working. It starts when {waits.length === 1 ? "this ends" : "these end"}.
          </p>
        </div>
        <WaitList onOpenWait={onOpenWait} waits={waits} />
        <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-3">
          <Button className="me-auto" onClick={onCancel} size="sm" type="button" variant="ghost">
            Cancel
          </Button>
          <Button onClick={onNow} size="sm" type="button" variant="neutral">
            {nowLabel}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

function WaitList({
  waits,
  onOpenWait,
}: {
  waits: readonly RestartWaitReason[];
  onOpenWait: (id: string) => void;
}) {
  const [expanded, setExpanded] = useState(false);
  const folds = waits.length > VISIBLE_WAITS + 1;
  const shown = folds && !expanded ? waits.slice(0, VISIBLE_WAITS) : waits;
  return (
    <div className="flex max-h-[min(24rem,50dvh)] flex-col overflow-y-auto px-2 pb-2">
      <ul className="flex flex-col">
        {shown.map(wait => (
          <li key={wait.id}>
            <button
              className="flex min-h-11 w-full min-w-0 items-center gap-3 rounded-md px-2 py-1.5 text-start outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset"
              onClick={() => onOpenWait(wait.id)}
              type="button"
            >
              <StateGlyph size="md" state={WAIT_GLYPH[wait.kind]} />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-small-body font-medium text-fg-strong">
                  {wait.label}
                </span>
                <span className="truncate text-meta text-muted-foreground">
                  {wait.detail} · {wait.project}
                </span>
              </span>
            </button>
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
          {expanded ? "Show fewer" : `Show ${waits.length - VISIBLE_WAITS} more`}
        </Button>
      ) : null}
    </div>
  );
}

export interface RestartNoticeProps {
  tone: "info" | "destructive";
  message: string;
  description: string;
  /** Least important first. */
  actions: ReactNode;
}

/** One line above the window, with its actions. Only the hourly question and a result use it. */
export function RestartNotice({ tone, message, description, actions }: RestartNoticeProps) {
  const Icon = tone === "info" ? Info : TriangleAlert;
  return (
    <Alert
      className="flex flex-wrap items-center justify-between gap-3 rounded-none border-0 px-3.5 py-3"
      role={tone === "info" ? "status" : "alert"}
      variant={tone}
    >
      <div className="flex min-w-0 flex-1 basis-64 items-start gap-2">
        <Icon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
        <div className="flex min-w-0 flex-col gap-0.5 text-small-body">
          <span className="font-medium text-fg-strong">{message}</span>
          <span className="text-fg-2">{description}</span>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">{actions}</div>
    </Alert>
  );
}
