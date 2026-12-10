/**
 * Flat attention queue for Overview (`_uiux.md` §S7): oldest first, first open item
 * expanded with numbered answers. When nothing needs the operator, renders one calm
 * line and no empty block.
 */
import { Eyebrow, StateGlyph } from "@compozy/ui";

import type { SwarmAttentionItem } from "./model";
import { AttentionCard } from "./attention-card";

export interface AttentionQueueProps {
  items: readonly SwarmAttentionItem[];
  openId: string | null;
  drafts: Readonly<Record<string, string>>;
  announcement: string;
  highlightedId: string | null;
  onSelectOpen: (id: string | null) => void;
  onDraftChange: (id: string, text: string) => void;
  onAnswer: (id: string, text: string) => void;
  onRetry: (id: string) => void;
  onHoverItem: (id: string | null) => void;
  onAction?: (item: SwarmAttentionItem, kind: "primary" | "secondary") => void;
}

function isDestructive(kind: SwarmAttentionItem["kind"]): boolean {
  return kind === "failed_member" || kind === "failed_add";
}

export function AttentionQueue({
  items,
  openId,
  drafts,
  announcement,
  highlightedId,
  onSelectOpen,
  onDraftChange,
  onAnswer,
  onRetry,
  onHoverItem,
  onAction,
}: AttentionQueueProps) {
  const openItems = items.filter(item => item.status !== "answered");
  const openTarget = openItems.find(item => item.id === openId);
  const amberOwnerId =
    openTarget && !isDestructive(openTarget.kind)
      ? openTarget.id
      : (openItems.find(item => !isDestructive(item.kind))?.id ?? null);

  if (items.length === 0) {
    return (
      <p
        className="m-0 flex items-center gap-2 text-small-body text-muted-foreground"
        data-testid="attention-calm-line"
      >
        <StateGlyph size="sm" state="idle" />
        <span>Nothing needs you right now.</span>
      </p>
    );
  }

  return (
    <section
      aria-label="Needs you"
      className="flex flex-col gap-2"
      data-slot="swarm-attention-queue"
    >
      <div aria-live="polite" className="sr-only" role="status">
        {announcement}
      </div>
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-muted-foreground">
          {openItems.length > 0 ? `Needs you · ${openItems.length}` : "Needs you"}
        </Eyebrow>
        {openItems.length > 1 ? <span className="text-micro text-subtle">Oldest first</span> : null}
      </div>
      <div className="flex flex-col divide-y divide-line-soft overflow-hidden rounded-lg border border-line bg-canvas-soft">
        {items.map(item => {
          const openIndex = openItems.findIndex(entry => entry.id === item.id);
          const expanded = item.id === openId && item.status !== "answered";
          return (
            <AttentionCard
              draft={drafts[item.id] ?? ""}
              expanded={expanded}
              highlighted={highlightedId === item.id}
              index={openIndex >= 0 ? openIndex : 0}
              item={item}
              key={item.id}
              onAction={onAction}
              onAnswer={text => onAnswer(item.id, text)}
              onDraftChange={text => onDraftChange(item.id, text)}
              onHover={onHoverItem}
              onRetry={() => onRetry(item.id)}
              onToggleExpand={() => onSelectOpen(expanded ? null : item.id)}
              showAmberGlyph={item.id === amberOwnerId}
              totalOpen={openItems.length}
            />
          );
        })}
      </div>
    </section>
  );
}
