import { SubagentSeenSlot } from "./subagent-seen-slot";
import * as m from "@compozy/i18n/messages/session_subagents";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { ArrowUpRight, ChevronLeft, Square } from "@compozy/ui/icons";

import { Button, PopoverTitle, StateGlyph } from "@compozy/ui";

import { useSubagentDisplay } from "../../hooks/use-subagent-display";
import { subagentErrorText } from "../../lib/subagent-error-text";
import { SubagentCodeReturn } from "./subagent-code-return";
import { SubagentElapsed } from "./subagent-elapsed";
import { SubagentFileReturn } from "./subagent-file-return";
import { SubagentLocationFacts } from "./subagent-location-facts";
import { isSubagentOpenable } from "./subagent-status";
import { SubagentWorktreeFactRows } from "./subagent-hover-content";
import { isSubagentStoppable, subagentElapsedClock } from "./subagent-format";
import { SubagentRuntimeMeta } from "./subagent-runtime-meta";
import { subagentTokenLabel } from "./subagent-row-format";
import { SubagentTile } from "./subagent-tile";
import type { SubagentView } from "./types";
import { useSubagentStop } from "./use-subagent-stop";

function DetailFact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5 px-2.5 py-2">
      <dt className="text-transcript-caption text-muted-foreground">{label}</dt>
      <dd className="min-w-0 wrap-anywhere text-small-body text-fg tabular-nums">{children}</dd>
    </div>
  );
}

/** Only what was reported: a delegated row has no usage, and absent is never zero. */
function DetailFacts({ subagent, stale }: { subagent: SubagentView; stale: boolean }) {
  const locale = useLocale();

  const display = useSubagentDisplay(subagent, { stale });
  const clock = subagentElapsedClock(subagent, { stale });
  const facts = [
    <DetailFact key="status" label={m.session_subagents_status({}, { locale })}>
      <span className="inline-flex items-center gap-1.5">
        <StateGlyph size="sm" state={display.glyph} still={display.still} />
        {display.word}
      </span>
    </DetailFact>,
  ];
  if (clock.kind !== "none") {
    facts.push(
      <DetailFact key="time" label={m.session_subagents_time({}, { locale })}>
        <SubagentElapsed className="font-sans text-small-body text-fg" clock={clock} />
      </DetailFact>
    );
  }
  if (subagent.usage) {
    facts.push(
      <DetailFact key="tools" label={m.session_subagents_tools({}, { locale })}>
        {subagent.usage.tool_uses}
      </DetailFact>,
      <DetailFact key="tokens" label={m.session_subagents_tokens({}, { locale })}>
        {subagentTokenLabel(subagent.usage.total_tokens, locale)}
      </DetailFact>
    );
  }
  return (
    <dl
      className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,4.75rem),1fr))] gap-px overflow-hidden rounded-lg border border-line bg-line [&>div]:bg-popover"
      data-slot="subagent-detail-facts"
    >
      {facts}
    </dl>
  );
}

function DetailFallback({ subagent, error }: { subagent: SubagentView; error: string }) {
  if (error) {
    return (
      <p className="text-small-body text-pretty text-destructive" role="alert">
        {error}
      </p>
    );
  }
  const text = subagent.result_preview || subagent.progress;
  return text ? <p className="text-small-body text-pretty text-fg-2">{text}</p> : null;
}

export interface SubagentDetailProps {
  subagent: SubagentView;
  onBack: () => void;
  /** Opens the subagent in its full surface, this window or a new one with ⌘/Ctrl. */
  onOpen?: (newWindow: boolean) => void;
  onStop?: (subagent: SubagentView) => Promise<unknown>;
  /** Asks the other computer again for the parts that did not come back. */
  onRetryReturn?: () => Promise<unknown>;
  /** The subagent's own activity; the host owns its transcript. */
  children?: ReactNode;
  stale?: boolean;
}

/** One subagent inside the panel: who it is, what it spent, and what it did. */
export function SubagentDetail({
  subagent,
  onBack,
  onOpen,
  onStop,
  onRetryReturn,
  children,
  stale = false,
}: SubagentDetailProps) {
  const locale = useLocale();

  const error = subagentErrorText(subagent, locale);
  const stoppable = isSubagentStoppable(subagent) && onStop !== undefined;
  const { pending, stop } = useSubagentStop(
    stoppable ? () => onStop(subagent) : undefined,
    m.session_subagents_could_not_stop_subagent({}, { locale }),
    [subagent]
  );
  return (
    <div
      className="flex min-h-0 flex-col"
      data-slot="subagent-detail"
      data-status={subagent.status}
    >
      <div className="flex flex-wrap items-center gap-1 px-2 pt-2 pb-1">
        <Button
          aria-label={m.session_subagents_back_to_subagents({}, { locale })}
          data-subagent-back
          onClick={onBack}
          size="xs"
          type="button"
          variant="ghost"
        >
          <ChevronLeft aria-hidden="true" />
          {m.session_subagents_subagents({}, { locale })}
        </Button>
        <span className="flex-1" />
        <SubagentSeenSlot subagent={subagent} />
        {stoppable ? (
          <Button disabled={pending} onClick={stop} size="xs" type="button" variant="ghost">
            {pending ? (
              <StateGlyph size="sm" state="running" />
            ) : (
              <Square aria-hidden="true" className="size-3 fill-current" />
            )}
            {pending
              ? m.session_subagents_stopping({}, { locale })
              : m.session_subagents_stop({}, { locale })}
          </Button>
        ) : null}
        {onOpen && isSubagentOpenable(subagent) ? (
          <Button
            onClick={event => onOpen(event.metaKey || event.ctrlKey)}
            size="xs"
            type="button"
            variant="ghost"
          >
            {m.session_subagents_open({}, { locale })}
            <ArrowUpRight aria-hidden="true" />
          </Button>
        ) : null}
      </div>
      <div className="flex max-h-[min(30rem,calc(var(--available-height,30rem)-3rem))] min-h-0 flex-col gap-4 overflow-y-auto overscroll-contain pt-2 pb-2 wrap-anywhere">
        <div className="flex flex-col gap-4 px-4">
          <header className="flex min-w-0 items-start gap-3">
            <SubagentTile stale={stale} subagent={subagent} />
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <PopoverTitle className="text-card-title font-semibold text-pretty text-fg-strong">
                {subagent.title}
              </PopoverTitle>
              <SubagentRuntimeMeta providerMark={false} subagent={subagent} />
            </div>
          </header>
          <DetailFacts stale={stale} subagent={subagent} />
          <SubagentLocationFacts subagent={subagent} />
          <SubagentWorktreeFactRows subagent={subagent} />
          <SubagentCodeReturn onRetry={onRetryReturn} subagent={subagent} />
          <SubagentFileReturn onRetry={onRetryReturn} subagent={subagent} />
        </div>
        {children && error ? (
          // The row's own error stays visible whatever the transcript is doing.
          <p className="px-4 text-small-body text-pretty text-destructive" role="alert">
            {error}
          </p>
        ) : null}
        {children ?? (
          <div className="px-4 pb-2">
            <DetailFallback error={error} subagent={subagent} />
          </div>
        )}
      </div>
    </div>
  );
}
