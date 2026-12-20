import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Eyebrow, Pill } from "@compozy/ui";
import { ArrowDown, ArrowLeft, ArrowUp, ChevronRight, Link2, X } from "@compozy/ui/icons";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { usePanelCitationHistory } from "../../hooks/use-panel-citation-history";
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
  const locale = useLocale();

  const { memberSessionId, inspectMember } = usePanelBlockHost();
  const author = entry.item.author;
  const session = author && memberSessionId?.(author);
  return (
    <article className="border-s-2 border-brand-strong bg-brand-glow px-3 py-2.5">
      <CitationAuthor entry={entry} />
      <p className="my-2 max-h-40 overflow-y-auto overscroll-contain text-small-body leading-relaxed whitespace-pre-wrap wrap-anywhere text-fg">
        {citationText(entry.item)}
      </p>
      <div className="flex flex-wrap items-center gap-1">
        <Button type="button" size="xs" variant="secondary" onClick={() => jump(entry.number)}>
          {m.panels_jump_to({}, { locale })}
          {entry.number}
        </Button>
        {session && inspectMember ? (
          <Button
            type="button"
            size="xs"
            variant="quiet"
            className="max-w-full text-brand-strong"
            onClick={event => inspectMember(session, event.currentTarget)}
          >
            <span className="truncate">
              {m.panels_inspect({}, { locale })} {author}
            </span>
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
  const locale = useLocale();

  const Direction = incoming ? ArrowDown : ArrowUp;
  const label = incoming ? m.panels_cited_by({}, { locale }) : m.panels_cites({}, { locale });
  return (
    <section aria-label={label} className="min-w-0">
      <div className="flex items-center gap-1.5 py-2">
        <Direction aria-hidden="true" className="size-3.5 text-brand-strong" />
        <Eyebrow className="text-muted-foreground">{label}</Eyebrow>
        <span className="text-micro text-subtle tabular-nums">{refs.length}</span>
      </div>
      {refs.length === 0 ? (
        <p className="m-0 ps-5 text-meta text-muted-foreground">
          {incoming
            ? m.panels_no_loaded_messages_cite_this_one({}, { locale })
            : m.panels_no_recorded_citations({}, { locale })}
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
                  aria-label={m.panels_trace_number_from_author(
                    { number, author: entry.item.author ?? m.panels_unknown({}, { locale }) },
                    { locale }
                  )}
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
                    className="size-3.5 shrink-0 text-subtle group-hover:text-brand-strong"
                  />
                </button>
              ) : (
                <div className="flex flex-wrap items-center gap-2 py-1.5 ps-2 text-meta text-muted-foreground">
                  <span>
                    #{number} {m.panels_outside_loaded_messages({}, { locale })}
                  </span>
                  <Button size="xs" variant="secondary" type="button" onClick={() => jump(number)}>
                    {m.panels_jump_to({}, { locale })}
                    {number}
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
  const locale = useLocale();

  const { body, path, current, back, follow } = usePanelCitationHistory(origin, onClose);
  const entry = entries.get(current);
  const jump = (number: number) => {
    onClose();
    onJump(number);
  };
  return (
    <section
      ref={focusTrace}
      aria-label={m.panels_citation_trace({}, { locale })}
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
          {m.panels_back({}, { locale })}
        </Button>
        <span className="inline-flex items-center gap-1.5 text-meta font-medium text-fg-strong">
          <Link2 aria-hidden="true" className="size-3.5 text-brand-strong" />
          {m.panels_citation_trace({}, { locale })}
        </span>
        <span className="text-micro text-muted-foreground">
          {entries.size} {m.panels_loaded({}, { locale })}{" "}
          {entries.size === 1
            ? m.panels_message_count({}, { locale })
            : m.panels_messages_count({}, { locale })}
        </span>
        <Button
          type="button"
          aria-label={m.panels_close_citation_trace({}, { locale })}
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
          <span className="text-brand-strong">#{current}</span>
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
          <p className="text-meta text-muted-foreground">
            {m.panels_message({}, { locale })}
            {current} {m.panels_is_no_longer_loaded({}, { locale })}
          </p>
        )}
      </div>
    </section>
  );
}
