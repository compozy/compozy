import { Button, cn, Eyebrow, Pill } from "@compozy/ui";
import { ArrowDown, ArrowLeft, ArrowUp, ChevronRight, Link2, X } from "@compozy/ui/icons";
import { useRef, useState } from "react";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { citationText, type CitationEntry } from "../../lib/panel-citations";
import { feedKindLabel, feedKindTone } from "../../lib/panel-feed";
import { PanelClockTime } from "./panel-clock-time";
import { PanelMemberAvatar } from "./panel-member-avatar";

type Entries = ReadonlyMap<number, CitationEntry>;

function CitationAuthor({ entry }: { entry: CitationEntry }) {
  const { author, time, kind } = entry.item;
  const label = feedKindLabel(kind);
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1 text-meta">
      <span className="font-mono text-mono-id text-muted-foreground">#{entry.number}</span>
      {author ? (
        <>
          <PanelMemberAvatar name={author} size={17} />
          <span className="min-w-0 max-w-full truncate font-medium text-fg-strong">{author}</span>
        </>
      ) : null}
      {label ? (
        <Pill size="xs" tone={feedKindTone(kind)}>
          {label}
        </Pill>
      ) : null}
      {time ? <PanelClockTime iso={time} className="ms-auto text-micro text-subtle" /> : null}
    </span>
  );
}

function TraceMessage({ entry, jump }: { entry: CitationEntry; jump: (number: number) => void }) {
  const { memberSessionId, inspectMember } = usePanelBlockHost();
  const author = entry.item.author;
  const session = author && memberSessionId?.(author);
  return (
    <article className="border-s-2 border-brand-cyan bg-brand-cyan/5 px-3 py-2.5">
      <CitationAuthor entry={entry} />
      <p className="my-2 max-h-40 overflow-y-auto overscroll-contain text-small-body leading-relaxed whitespace-pre-wrap wrap-anywhere text-fg">
        {citationText(entry.item)}
      </p>
      <div className="flex flex-wrap items-center gap-1">
        <Button type="button" size="xs" variant="secondary" onClick={() => jump(entry.number)}>
          Jump to #{entry.number}
        </Button>
        {session && inspectMember ? (
          <Button
            type="button"
            size="xs"
            variant="quiet"
            className="max-w-full text-brand-cyan"
            onClick={event => inspectMember(session, event.currentTarget)}
          >
            <span className="truncate">Inspect {author}</span>
          </Button>
        ) : null}
      </div>
    </article>
  );
}

function TraceBranch({
  incoming,
  refs,
  entries,
  follow,
  jump,
}: {
  incoming: boolean;
  refs: readonly number[];
  entries: Entries;
  follow: (number: number) => void;
  jump: (number: number) => void;
}) {
  const Direction = incoming ? ArrowDown : ArrowUp;
  const label = incoming ? "Cited by" : "Cites";
  return (
    <section aria-label={label} className="min-w-0">
      <div className="flex items-center gap-1.5 py-2">
        <Direction aria-hidden="true" className="size-3.5 text-brand-cyan" />
        <Eyebrow className="text-muted-foreground">{label}</Eyebrow>
        <span className="text-micro text-subtle tabular-nums">{refs.length}</span>
      </div>
      {refs.length === 0 ? (
        <p className="m-0 ps-5 text-meta text-muted-foreground">
          {incoming ? "No loaded messages cite this one." : "No recorded citations."}
        </p>
      ) : null}
      <div className="ms-1.5 flex flex-col">
        {refs.map((number, index) => {
          const entry = entries.get(number);
          return (
            <div
              key={number}
              className={cn(
                "relative min-w-0 border-s ps-3",
                index === refs.length - 1 ? "border-transparent" : "border-line-strong"
              )}
            >
              <span
                aria-hidden="true"
                className="absolute top-0 -start-px h-5 w-3 rounded-es-md border-b border-s border-line-strong"
              />
              {entry ? (
                <button
                  type="button"
                  aria-label={`Trace #${number} from ${entry.item.author ?? "unknown"}`}
                  onClick={() => follow(number)}
                  className="group flex w-full min-w-0 items-center gap-1 rounded-md px-2 py-2 text-start outline-none hover:bg-selected focus-visible:shadow-focus-inset"
                >
                  <span className="flex min-w-0 flex-1 flex-col gap-1">
                    <CitationAuthor entry={entry} />
                    <span className="line-clamp-2 text-meta wrap-anywhere text-muted-foreground">
                      {citationText(entry.item)}
                    </span>
                  </span>
                  <ChevronRight
                    aria-hidden="true"
                    className="size-3.5 shrink-0 text-subtle group-hover:text-brand-cyan"
                  />
                </button>
              ) : (
                <div className="flex flex-wrap items-center gap-2 py-1.5 ps-2 text-meta text-muted-foreground">
                  <span>#{number} outside loaded messages</span>
                  <Button size="xs" variant="secondary" type="button" onClick={() => jump(number)}>
                    Jump to #{number}
                  </Button>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}

function focusTrace(node: HTMLElement | null) {
  node?.focus({ preventScroll: true });
}

export function FeedCitationTrace({
  origin,
  entries,
  onClose,
  onJump,
}: {
  origin: number;
  entries: Entries;
  onClose: () => void;
  onJump: (number: number) => void;
}) {
  const [path, setPath] = useState([origin]);
  const current = path.at(-1) ?? origin;
  const entry = entries.get(current);
  const body = useRef<HTMLDivElement>(null);
  const move = (next: number[]) => {
    if (body.current) {
      body.current.scrollTop = 0;
      body.current.focus({ preventScroll: true });
    }
    setPath(next);
  };
  const back = () => (path.length > 1 ? move(path.slice(0, -1)) : onClose());
  const follow = (number: number) => move([...path, number].slice(-100));
  const jump = (number: number) => {
    onClose();
    onJump(number);
  };
  return (
    <section
      ref={focusTrace}
      aria-label="Citation trace"
      tabIndex={-1}
      className="@container/trace absolute inset-0 z-30 flex min-h-0 min-w-0 flex-col bg-canvas outline-none"
      onKeyDown={event => {
        if (event.key !== "Escape" || event.defaultPrevented) return;
        event.stopPropagation();
        event.preventDefault();
        back();
      }}
    >
      <div className="flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b border-line-soft px-3 py-2">
        <Button type="button" size="xs" variant="quiet" onClick={back}>
          <ArrowLeft aria-hidden="true" />
          Back
        </Button>
        <span className="inline-flex items-center gap-1.5 text-meta font-medium text-fg-strong">
          <Link2 aria-hidden="true" className="size-3.5 text-brand-cyan" />
          Citation trace
        </span>
        <span className="text-micro text-muted-foreground">
          {entries.size} loaded {entries.size === 1 ? "message" : "messages"}
        </span>
        <Button
          type="button"
          aria-label="Close citation trace"
          className="ms-auto"
          size="icon-xs"
          variant="quiet"
          onClick={onClose}
        >
          <X aria-hidden="true" />
        </Button>
      </div>
      <div
        ref={body}
        tabIndex={-1}
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-3 outline-none"
      >
        <div
          aria-live="polite"
          className="mb-2.5 flex flex-wrap items-center gap-1 font-mono text-micro text-subtle"
        >
          {path.length > 5 ? <span>…</span> : null}
          {path.length > 1 ? (
            <span>
              {path
                .slice(-5, -1)
                .map(ref => "#" + ref)
                .join(" › ")}{" "}
              ›
            </span>
          ) : null}
          <span className="text-brand-cyan">#{current}</span>
        </div>
        {entry ? (
          <>
            <TraceMessage entry={entry} jump={jump} />
            <div className="mt-2 grid min-w-0 gap-3 @min-[33rem]/trace:grid-cols-2">
              <TraceBranch
                incoming={false}
                entries={entries}
                refs={entry.cites}
                follow={follow}
                jump={jump}
              />
              <TraceBranch
                incoming
                entries={entries}
                refs={entry.citedBy}
                follow={follow}
                jump={jump}
              />
            </div>
          </>
        ) : (
          <p className="text-meta text-muted-foreground">Message #{current} is no longer loaded.</p>
        )}
      </div>
    </section>
  );
}
