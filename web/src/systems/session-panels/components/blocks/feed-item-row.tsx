import { AgentAvatar, cn, Marker, Pill } from "@compozy/ui";
import { Info } from "@compozy/ui/icons";

import { MessageClampToggle } from "@/components/assistant-ui/message-clamp-toggle";
import {
  MESSAGE_CLAMP_COMPACT_PX,
  MESSAGE_CLAMPED_COMPACT_CLASS,
  useMessageClamp,
} from "@/components/assistant-ui/use-message-clamp";
// Deep import: the session barrel reaches this system through the window, so a barrel edge here
// would close a cycle.
import {
  formatMessageTimestamp,
  formatMessageTimestampFull,
} from "@/systems/session/lib/format-timestamp";

import { feedKindLabel, type FeedRow } from "../../lib/panel-feed";
import { panelSignalTone } from "../../lib/panel-format";
import type { PanelItem } from "../../types";
import { PanelHighlight } from "./panel-highlight";
import { PanelSpanRun } from "./text-block";

export interface PanelFeedItemRowProps {
  row: FeedRow;
  /** A new author run starts here: more space above, no hairline. */
  separated: boolean;
  marked: boolean;
  /** The cited item flashes once, then the static mark shows. */
  flashing: boolean;
  onFlashEnd: () => void;
  /** The search query to mark inside the body. */
  highlight: string;
  onCite: (number: number) => void;
  onName: (name: string) => void;
  assetUrl?: (asset: string) => string | null;
}

/** Time only; the full date shows on hover, and the day divider carries the day. */
function FeedClock({ iso }: { iso: string | undefined }) {
  const ms = iso ? Date.parse(iso) : Number.NaN;
  if (!Number.isFinite(ms)) return null;
  return (
    <time
      className="text-micro text-subtle tabular-nums"
      dateTime={iso}
      title={formatMessageTimestampFull(ms)}
    >
      {formatMessageTimestamp(ms)}
    </time>
  );
}

function FeedItemBody({
  item,
  highlight,
  onCite,
  onName,
}: {
  item: PanelItem;
  highlight: string;
  onCite: (n: number) => void;
  onName: (name: string) => void;
}) {
  const { contentRef, clampable, clamped, expanded, toggle } =
    useMessageClamp(MESSAGE_CLAMP_COMPACT_PX);
  const spans = item.spans ?? [];
  return (
    <>
      <div
        className={cn(
          "min-w-0 [overflow-wrap:anywhere]",
          clamped ? MESSAGE_CLAMPED_COMPACT_CLASS : null
        )}
        data-clamped={clamped || undefined}
        data-testid="panel-feed-item-body"
        ref={contentRef}
      >
        {spans.length > 0 ? (
          <PanelSpanRun
            className="whitespace-pre-wrap"
            highlight={highlight}
            onCite={onCite}
            onMention={onName}
            spans={spans}
          />
        ) : (
          <span className="text-small-body leading-relaxed whitespace-pre-wrap text-fg">
            <PanelHighlight query={highlight} text={item.text ?? ""} />
          </span>
        )}
      </div>
      <MessageClampToggle
        className="-ml-1 justify-self-start"
        clampable={clampable}
        expanded={expanded}
        onToggle={toggle}
        testId="panel-feed-clamp-toggle"
      />
    </>
  );
}

function FeedItemMedia({
  item,
  assetUrl,
}: {
  item: PanelItem;
  assetUrl?: (asset: string) => string | null;
}) {
  const media = item.media ?? [];
  if (media.length === 0 || !assetUrl) return null;
  return (
    <div className="flex flex-wrap gap-2 pt-0.5">
      {media.map(entry => {
        // A reference the host refuses (a remote URL) gets no image, only its caption.
        const src = assetUrl(entry.asset);
        return (
          <figure
            className="m-0 flex items-center gap-2 rounded-sm border border-line bg-canvas-soft px-2 py-1"
            key={entry.asset}
          >
            {src ? (
              <img
                alt={entry.caption ?? ""}
                className="h-9 w-14 rounded-xxs object-cover"
                loading="lazy"
                src={src}
              />
            ) : null}
            {entry.caption || entry.meta ? (
              <figcaption className="flex min-w-0 flex-col">
                {entry.caption ? (
                  <span className="max-w-44 truncate text-micro font-medium text-fg">
                    {entry.caption}
                  </span>
                ) : null}
                {entry.meta ? (
                  <span className="max-w-44 truncate text-micro text-subtle tabular-nums">
                    {entry.meta}
                  </span>
                ) : null}
              </figcaption>
            ) : null}
          </figure>
        );
      })}
    </div>
  );
}

function FeedSystemRow({ row, separated }: { row: FeedRow; separated: boolean }) {
  const { item, number } = row;
  return (
    <div className={cn("py-1", separated && "mt-2")} data-feed-number={number ?? undefined}>
      <Marker icon={<Info aria-hidden="true" className="size-3" />}>
        {number !== null ? (
          <span className="mr-1.5 font-mono text-mono-id text-faint">#{number}</span>
        ) : null}
        {item.text ?? (item.spans ?? []).map(span => span.text ?? span.name ?? "").join("")}
      </Marker>
    </div>
  );
}

/** The cited item's ring: a one-time flash, then the static mark. */
function FeedItemCiteRing({
  marked,
  flashing,
  onFlashEnd,
}: {
  marked: boolean;
  flashing: boolean;
  onFlashEnd: () => void;
}) {
  if (flashing) {
    return (
      <span
        aria-hidden="true"
        className="panel-feed-cite-flash pointer-events-none absolute -inset-px z-10 rounded-md ring-1 ring-line-strong"
        onAnimationEnd={onFlashEnd}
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

/** Author, kind tag, number and time. The author name filters the feed by that member. */
function FeedItemHead({ row, onName }: { row: FeedRow; onName: (name: string) => void }) {
  const { item, number } = row;
  const author = item.author ?? "";
  const kind = feedKindLabel(item.kind);
  return (
    <div className="flex min-w-0 items-center gap-1.5">
      {author !== "" ? (
        <button
          className="max-w-[22ch] shrink-0 truncate rounded-xxs text-small-body font-medium text-fg-strong outline-none hover:underline focus-visible:shadow-focus-ring"
          onClick={() => onName(author)}
          title={author}
          type="button"
        >
          {author}
        </button>
      ) : null}
      {kind ? (
        <Pill
          className="shrink-0"
          size="xs"
          tone={panelSignalTone(item.kind) === "danger" ? "destructive" : "neutral"}
        >
          {kind}
        </Pill>
      ) : null}
      <span className="ml-auto flex shrink-0 items-center gap-1.5">
        {number !== null ? (
          <span className="font-mono text-mono-id text-subtle tabular-nums">#{number}</span>
        ) : null}
        <FeedClock iso={item.time} />
      </span>
    </div>
  );
}

/**
 * One flat feed entry (`_uiux.md` S8): avatar by author name, author, kind tag, number and time,
 * then the clamped body with live mentions, citations and session links. No card, no hairline.
 */
export function PanelFeedItemRow({
  row,
  separated,
  marked,
  flashing,
  onFlashEnd,
  highlight,
  onCite,
  onName,
  assetUrl,
}: PanelFeedItemRowProps) {
  const { item, number } = row;
  if (item.kind === "system") return <FeedSystemRow row={row} separated={separated} />;
  const author = item.author ?? "";
  return (
    <article
      className={cn(
        "relative grid grid-cols-[24px_minmax(0,1fr)] gap-x-2.5 rounded-md px-1.5 py-1",
        separated && "mt-2"
      )}
      data-feed-number={number ?? undefined}
      data-flashing={flashing || undefined}
      data-marked={marked || undefined}
      data-slot="panel-feed-item"
    >
      <FeedItemCiteRing flashing={flashing} marked={marked} onFlashEnd={onFlashEnd} />
      <div className="pt-0.5">
        {author !== "" ? (
          <AgentAvatar
            appearance={{ avatar: "generated", seed: author }}
            label={author}
            quietIdle
            size={24}
            state="idle"
          />
        ) : null}
      </div>
      <div className="flex min-w-0 flex-col gap-1">
        <FeedItemHead onName={onName} row={row} />
        <FeedItemBody highlight={highlight} item={item} onCite={onCite} onName={onName} />
        <FeedItemMedia assetUrl={assetUrl} item={item} />
      </div>
    </article>
  );
}
