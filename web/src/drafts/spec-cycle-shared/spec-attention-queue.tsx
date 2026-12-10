import { Dock, HelpTip, StateGlyph } from "@compozy/ui";

import type { SpecAttentionItem, SpecSlice } from "./model";
import { SpecAttentionBody } from "./spec-attention-bodies";
import { PinnedRelative } from "./spec-time";

export interface SpecAttentionQueueProps {
  items: readonly SpecAttentionItem[];
  slices: readonly SpecSlice[];
  prNumber?: number;
}

/**
 * Read-only "Needs your input" section shown strictly for the three real cases where the
 * spec conductor stops and waits for the operator: missing plan approval, a real external
 * child blocker, or merge authorization. Every card instructs the operator to reply in chat.
 */
export function SpecAttentionQueue({ items, slices, prNumber }: SpecAttentionQueueProps) {
  const openItems = items.filter(item => item.status !== "answered");
  if (openItems.length === 0) return null;

  return (
    <section
      aria-label="Needs your input"
      className="flex min-w-0 flex-col gap-3"
      data-slot="spec-attention-queue"
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          <h3 className="m-0 text-meta font-medium text-muted-foreground">Needs your input</h3>
          <HelpTip label="About items that need your input">
            The conductor runs end to end on its own and stops here only for build plan approval,
            external blockers it cannot solve, or final merge authorization. Reply in the chat to
            continue.
          </HelpTip>
        </div>
        {openItems.length > 1 ? (
          <span className="text-xs text-subtle tabular-nums">{openItems.length} waiting</span>
        ) : null}
      </div>

      <div className="flex flex-col gap-2.5">
        {openItems.map(item => (
          <Dock className="gap-3.5 p-4" data-testid={`attention-dock-${item.id}`} key={item.id}>
            <div className="flex flex-col gap-1.5">
              <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <StateGlyph aria-hidden="true" size="sm" state="attention" still />
                <span className="truncate font-medium text-muted-foreground">
                  {item.sourceLabel}
                </span>
                <PinnedRelative className="ml-auto shrink-0 text-xs text-subtle" iso={item.since} />
              </div>
              <h4 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
                {item.title}
              </h4>
            </div>

            <SpecAttentionBody item={item} prNumber={prNumber} slices={slices} />
          </Dock>
        ))}
      </div>
    </section>
  );
}
