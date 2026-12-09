/**
 * Flat feed entry row for `FeedBlock`: no card boxes, no chat bubbles, no hairlines
 * between items (spacing only). Uses `CatalogClockTime` (time-only with full date on
 * hover/focus), `Markdown` + `MessageClampToggle`, and normal text color on error bodies.
 */
import "../swarm.css";

import { CornerUpLeft, Info } from "@compozy/ui/icons";

import { Markdown, Marker, Pill, cn } from "@compozy/ui";

import { MessageClampToggle } from "@/components/assistant-ui/message-clamp-toggle";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { CatalogClockTime } from "./catalog-time";
import type { CatalogFeedItem, CatalogFeedItemKind } from "./catalog-types";
import { CATALOG_CLAMPED_CLASS, useCatalogClamp } from "./hooks/use-catalog-clamp";
import { TextSpanRun } from "./text-block";

export interface FeedItemRowProps {
  item: CatalogFeedItem;
  quoted?: CatalogFeedItem;
  separated?: boolean;
  marked?: boolean;
  flashing?: boolean;
  onJumpToNumber?: (num: number) => void;
  onSelectAuthor?: (author: string) => void;
}

const KIND_META: Partial<
  Record<CatalogFeedItemKind, { label: string; tone: "neutral" | "destructive" }>
> = {
  done: { label: "Done", tone: "neutral" },
  blocked: { label: "Blocked", tone: "neutral" },
  error: { label: "Error", tone: "destructive" },
};

function ClampedMarkdown({ text }: { text: string }) {
  const { contentRef, clampable, clamped, expanded, toggle } = useCatalogClamp();
  return (
    <>
      <div
        className={cn(
          "min-w-0 text-fg [overflow-wrap:anywhere]",
          clamped ? CATALOG_CLAMPED_CLASS : null
        )}
        data-clamped={clamped || undefined}
        ref={contentRef}
      >
        <Markdown className="text-small-body leading-snug text-fg" compact>
          {text}
        </Markdown>
      </div>
      <MessageClampToggle
        clampable={clampable}
        className="-ml-1 justify-self-start"
        expanded={expanded}
        onToggle={toggle}
        testId="catalog-feed-item-clamp-toggle"
      />
    </>
  );
}

/** System entries render as a quiet marker line, never as an authored row. */
function SystemFeedRow({ item, separated }: { item: CatalogFeedItem; separated: boolean }) {
  return (
    <div className={cn("py-1", separated && "mt-3")} data-feed-number={item.number}>
      <Marker icon={<Info aria-hidden="true" className="size-3" />}>
        {item.number !== undefined ? (
          <span className="mr-1.5 font-mono text-mono-id text-faint">#{item.number}</span>
        ) : null}
        {item.spans.map(s => s.value).join("")}
      </Marker>
    </div>
  );
}

/** Jump ring while a citation lands, then a quiet tint while the entry stays marked. */
function FeedRowHighlight({ flashing, marked }: { flashing: boolean; marked: boolean }) {
  if (flashing) {
    return (
      <span
        aria-hidden="true"
        className="swarm-jump-ring pointer-events-none absolute -inset-px z-10 rounded-md ring-1 ring-line-strong"
      />
    );
  }
  if (!marked) return null;
  return (
    <span
      aria-hidden="true"
      className="pointer-events-none absolute -inset-px z-10 rounded-md bg-surface-2/40 ring-1 ring-line-strong"
    />
  );
}

function FeedRowHeader({
  item,
  onSelectAuthor,
}: {
  item: CatalogFeedItem;
  onSelectAuthor?: (author: string) => void;
}) {
  const kindMeta = item.kind ? KIND_META[item.kind] : undefined;
  return (
    <div className="flex min-w-0 items-center gap-1.5">
      <button
        className="max-w-[22ch] shrink-0 truncate text-small-body font-medium text-fg-strong outline-none hover:underline focus-visible:shadow-focus-ring"
        onClick={() => onSelectAuthor?.(item.author)}
        title={item.author}
        type="button"
      >
        {item.author}
      </button>
      {kindMeta ? (
        <Pill className="shrink-0" size="xs" tone={kindMeta.tone}>
          {kindMeta.label}
        </Pill>
      ) : null}
      <span className="ml-auto flex shrink-0 items-center gap-1.5 text-micro text-subtle">
        {item.number !== undefined ? (
          <span className="font-mono text-mono-id text-subtle tabular-nums">#{item.number}</span>
        ) : null}
        <CatalogClockTime className="text-micro text-subtle" iso={item.time} />
      </span>
    </div>
  );
}

function QuotedEntry({
  quoted,
  onJumpToNumber,
}: {
  quoted: CatalogFeedItem;
  onJumpToNumber?: (num: number) => void;
}) {
  return (
    <button
      className="flex w-full items-center gap-1.5 border-l-2 border-line-strong py-0.5 pl-2 text-left text-micro text-muted-foreground outline-none transition-colors hover:text-fg focus-visible:shadow-focus-ring"
      onClick={() => {
        if (quoted.number !== undefined) onJumpToNumber?.(quoted.number);
      }}
      type="button"
    >
      <CornerUpLeft aria-hidden="true" className="size-3 shrink-0 text-subtle" />
      {quoted.number !== undefined ? (
        <span className="shrink-0 font-mono text-mono-id text-subtle">#{quoted.number}</span>
      ) : null}
      <span className="shrink-0 font-medium text-fg-2">{quoted.author}</span>
      <span className="min-w-0 flex-1 truncate">
        {quoted.markdown ?? quoted.spans.map(s => s.value).join("")}
      </span>
    </button>
  );
}

function FeedMediaStrip({ media }: { media: CatalogFeedItem["media"] }) {
  if (media.length === 0) return null;
  return (
    <div className="flex flex-wrap gap-2 pt-0.5">
      {media.map(cap => (
        <figure
          className="m-0 flex items-center gap-2 rounded-sm border border-line bg-canvas-soft px-2 py-1"
          key={cap.id}
        >
          <img alt={cap.caption} className="h-9 w-14 rounded-xxs object-cover" src={cap.asset} />
          <figcaption className="flex min-w-0 flex-col">
            <span className="max-w-44 truncate text-micro font-medium text-fg">{cap.caption}</span>
            <span className="text-micro text-subtle tabular-nums">
              {cap.width}×{cap.height}
            </span>
          </figcaption>
        </figure>
      ))}
    </div>
  );
}

export function FeedItemRow({
  item,
  quoted,
  separated = false,
  marked = false,
  flashing = false,
  onJumpToNumber,
  onSelectAuthor,
}: FeedItemRowProps) {
  if (item.kind === "system") return <SystemFeedRow item={item} separated={separated} />;

  return (
    <article
      className={cn(
        "relative grid scroll-mt-3 grid-cols-[24px_minmax(0,1fr)] gap-x-2.5 rounded-md px-1.5 py-1",
        separated && "mt-2"
      )}
      data-feed-number={item.number}
      data-marked={marked ? "true" : undefined}
    >
      <FeedRowHighlight flashing={flashing} marked={marked} />

      <div className="pt-0.5">
        <AgentAvatar
          appearance={{ avatar: "generated", seed: item.author }}
          label={item.author}
          quietIdle
          size={24}
          still
        />
      </div>

      <div className="flex min-w-0 flex-col gap-1">
        <FeedRowHeader item={item} onSelectAuthor={onSelectAuthor} />
        {quoted ? <QuotedEntry onJumpToNumber={onJumpToNumber} quoted={quoted} /> : null}
        {item.markdown ? (
          <ClampedMarkdown text={item.markdown} />
        ) : (
          <TextSpanRun onCite={onJumpToNumber} onMention={onSelectAuthor} spans={item.spans} />
        )}
        <FeedMediaStrip media={item.media} />
      </div>
    </article>
  );
}
