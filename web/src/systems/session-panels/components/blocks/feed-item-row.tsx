import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Marker, Pill } from "@compozy/ui";
import { Info, TriangleAlert, OctagonX, CircleCheck, FileText, Link2 } from "@compozy/ui/icons";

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

import { feedKindLabel, feedKindTone, type FeedRow } from "../../lib/panel-feed";
import { PanelMemberAvatar } from "./panel-member-avatar";
import type { PanelItem } from "../../types";
import { PanelHighlight } from "./panel-highlight";
import { PanelSpanRun } from "./text-block";

export interface PanelFeedItemRowProps {
  row: FeedRow;
  /** A new author run starts here. */
  separated: boolean;
  marked: boolean;
  /** The cited item flashes once, then the static mark shows. */
  flashing: boolean;
  onFlashEnd: () => void;
  /** The search query to mark inside the body. */
  highlight: string;
  onCite: (number: number) => void;
  onTrace?: (number: number, trigger: HTMLElement) => void;
  onName: (name: string) => void;
  assetUrl?: (asset: string) => string | null;
}

/** Time only; the full date shows on hover, and the day divider carries the day. */
function FeedClock({ iso }: { iso: string | undefined }) {
  const locale = useLocale();

  const ms = iso ? Date.parse(iso) : Number.NaN;
  if (!Number.isFinite(ms)) return null;
  return (
    <time
      className="text-micro text-subtle tabular-nums"
      dateTime={iso}
      title={formatMessageTimestampFull(ms, locale)}
    >
      {formatMessageTimestamp(ms, locale)}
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
            className="text-body whitespace-pre-wrap [&_[data-cite]]:text-brand-strong"
            highlight={highlight}
            onCite={onCite}
            onMention={onName}
            spans={spans}
          />
        ) : (
          <span className="text-body leading-relaxed whitespace-pre-wrap text-fg">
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
          <figure className="m-0 flex min-w-0 max-w-full items-center gap-2" key={entry.asset}>
            {src ? (
              <img
                alt={entry.caption ?? ""}
                className="h-14 w-20 shrink-0 rounded-sm object-cover object-top"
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

function TraceButton({ row, onTrace }: Pick<PanelFeedItemRowProps, "row" | "onTrace">) {
  const locale = useLocale();

  const number = row.number;
  if (number === null || !onTrace) return null;
  return (
    <Button
      type="button"
      size="xs"
      variant="quiet"
      className="gap-1 text-muted-foreground hover:text-brand-strong"
      aria-label={m.panels_trace_citations_for_number({ number }, { locale })}
      title={m.panels_trace_citations({}, { locale })}
      onClick={event => onTrace(number, event.currentTarget)}
    >
      <Link2 aria-hidden="true" className="size-3" />
      <span className="hidden @min-[27rem]/work-panel:inline">
        {m.panels_trace({}, { locale })}
      </span>
    </Button>
  );
}

function FeedSystemRow({
  row,
  separated,
  onTrace,
}: Pick<PanelFeedItemRowProps, "row" | "separated" | "onTrace">) {
  const { item, number } = row;
  return (
    <div className={cn("py-1", separated && "mt-2")} data-feed-number={number ?? undefined}>
      <Marker icon={<Info aria-hidden="true" className="size-3" />}>
        {number !== null ? (
          <span className="mr-1.5 font-mono text-mono-id text-faint">#{number}</span>
        ) : null}
        {item.text ?? (item.spans ?? []).map(span => span.text ?? span.name ?? "").join("")}
        <TraceButton row={row} onTrace={onTrace} />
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

const kindMarks = {
  attn: TriangleAlert,
  destructive: OctagonX,
  success: CircleCheck,
  neutral: null,
};

function FeedKind({ kind }: { kind: PanelItem["kind"] }) {
  const label = feedKindLabel(kind);
  if (!label) return null;
  const tone = feedKindTone(kind);
  const KindMark = kind === "brief" ? FileText : kindMarks[tone];
  return (
    <Pill className="max-w-full gap-1" size="xs" tone={tone}>
      {KindMark ? <KindMark aria-hidden="true" /> : null}
      <span className="truncate">{label}</span>
    </Pill>
  );
}

/** Author, kind tag, number and time. The author name filters the feed by that member. */
function FeedItemHead({
  row,
  onName,
  onTrace,
}: Pick<PanelFeedItemRowProps, "row" | "onName" | "onTrace">) {
  const { item, number } = row;
  const author = item.author ?? "";
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      {author !== "" ? (
        <button
          className="min-w-0 max-w-full truncate rounded-xxs text-item-title font-semibold text-fg-strong outline-none hover:underline focus-visible:shadow-focus-ring"
          onClick={() => onName(author)}
          title={author}
          type="button"
        >
          {author}
        </button>
      ) : null}
      <FeedKind kind={item.kind} />
      <span className="ml-auto flex shrink-0 items-center gap-1.5">
        <TraceButton row={row} onTrace={onTrace} />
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
 * then the clamped body with live mentions, citations and session links.
 */
export function PanelFeedItemRow({
  row,
  separated,
  marked,
  flashing,
  onFlashEnd,
  highlight,
  onCite,
  onTrace,
  onName,
  assetUrl,
}: PanelFeedItemRowProps) {
  const { item, number } = row;
  if (item.kind === "system")
    return <FeedSystemRow row={row} separated={separated} onTrace={onTrace} />;
  const author = item.author ?? "";
  const tone = feedKindTone(item.kind);
  return (
    <article
      className={cn(
        "relative grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 px-1 py-2.5",
        separated && "border-t border-line-soft pt-3.5"
      )}
      data-feed-number={number ?? undefined}
      data-flashing={flashing || undefined}
      data-marked={marked || undefined}
      data-slot="panel-feed-item"
    >
      <FeedItemCiteRing flashing={flashing} marked={marked} onFlashEnd={onFlashEnd} />
      <div className="flex flex-col items-center gap-2">
        {author ? <PanelMemberAvatar name={author} size={28} /> : null}
        <span
          aria-hidden="true"
          className={cn("w-px flex-1 bg-line-soft", {
            "bg-attn/50": tone === "attn",
            "bg-destructive/50": tone === "destructive",
            "bg-success/50": tone === "success",
          })}
        />
      </div>
      <div className="flex min-w-0 flex-col gap-1.5">
        <FeedItemHead onName={onName} row={row} onTrace={onTrace} />
        <FeedItemBody highlight={highlight} item={item} onCite={onCite} onName={onName} />
        <FeedItemMedia assetUrl={assetUrl} item={item} />
      </div>
    </article>
  );
}
