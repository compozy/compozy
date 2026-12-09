/**
 * AffectUI `cited-answer-clean.tsx` port for grounded answers with linked `[n]` citations.
 *
 * Provides `SourcesContext` so sibling `MarkdownNodeView` renders interactive `[1]`/`[2]`/`[3]`
 * citation markers that cross-highlight the matching source chip and unfold its verified quote
 * preview in place — with Copy quote (drawn check feedback) and Open source link.
 */
import { ArrowUpRight, Check, Copy, X } from "@compozy/ui/icons";
import { createContext, useContext, useState, type ReactNode } from "react";

import { HoverCard, HoverCardContent, HoverCardTrigger, cn } from "@compozy/ui";

import type { SourceItem, SourcesNode } from "../types";

export interface SourcesContextValue {
  items: readonly SourceItem[];
  hotId: string | null;
  openId: string | null;
  setHotId: (id: string | null) => void;
  toggleOpenId: (id: string) => void;
  indexOfNumber: (num: number) => SourceItem | null;
}

const SourcesContext = createContext<SourcesContextValue | null>(null);

export function SourcesProvider({
  items,
  children,
}: {
  items: readonly SourceItem[];
  children: ReactNode;
}) {
  const [hotId, setHotId] = useState<string | null>(null);
  const [openId, setOpenId] = useState<string | null>(null);

  const toggleOpenId = (id: string) => {
    setOpenId(prev => (prev === id ? null : id));
  };

  const indexOfNumber = (num: number) => {
    if (num < 1 || num > items.length) return null;
    return items[num - 1] ?? null;
  };

  return (
    <SourcesContext.Provider
      value={{ items, hotId, openId, setHotId, toggleOpenId, indexOfNumber }}
    >
      {children}
    </SourcesContext.Provider>
  );
}

export function useSourcesContext(): SourcesContextValue | null {
  return useContext(SourcesContext);
}

function domainOf(url?: string): string {
  if (!url) return "";
  try {
    return new URL(url).hostname.replace(/^www\./u, "");
  } catch {
    return url;
  }
}

function glyphLetter(site: string, title: string): string {
  const match = (site || title).match(/[\p{L}\p{N}]/u);
  return match ? match[0]!.toUpperCase() : "S";
}

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/gu, "\\$&");
}

function HighlightedQuote({
  quote,
  highlights,
}: {
  quote: string;
  highlights?: readonly string[];
}) {
  const phrases = (highlights ?? []).map(p => p.trim()).filter(Boolean);
  if (phrases.length === 0) return <>{quote}</>;
  const pattern = new RegExp(`(${phrases.map(escapeRegExp).join("|")})`, "giu");
  return (
    <>
      {quote.split(pattern).map((part, i) =>
        i % 2 === 1 ? (
          <mark
            className="rounded-xxs bg-info-tint px-0.5 text-fg-strong"
            key={i}
          >
            {part}
          </mark>
        ) : (
          part
        )
      )}
    </>
  );
}

/** Inline `[n]` citation pill rendered inside `MarkdownNodeView` when `SourcesProvider` is active. */
export function InlineCitationMarker({ num }: { num: number }) {
  const ctx = useSourcesContext();
  const source = ctx?.indexOfNumber(num);
  if (!ctx || !source) return <span>[{num}]</span>;

  const isLit = ctx.hotId === source.id || ctx.openId === source.id;

  return (
    <HoverCard>
      <HoverCardTrigger
        render={
          <button
            aria-expanded={ctx.openId === source.id}
            aria-label={`Source ${num}: ${source.site} — ${source.title}`}
            className={cn(
              "mx-0.5 inline-flex h-[17px] min-w-[17px] cursor-pointer items-center justify-center rounded-xxs px-1 align-baseline text-count leading-none font-medium tabular-nums transition-colors duration-100 focus-visible:shadow-focus-ring focus-visible:outline-none",
              isLit
                ? "bg-fg text-canvas"
                : "bg-surface-2 text-muted-foreground shadow-hairline-inset hover:bg-surface-3 hover:text-fg-strong"
            )}
            onBlur={() => ctx.setHotId(null)}
            onClick={() => ctx.toggleOpenId(source.id)}
            onFocus={() => ctx.setHotId(source.id)}
            onPointerEnter={() => ctx.setHotId(source.id)}
            onPointerLeave={() => ctx.setHotId(null)}
            type="button"
          />
        }
      >
        {num}
      </HoverCardTrigger>
      <HoverCardContent align="start" side="top">
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center gap-1.5 text-transcript-caption text-subtle">
            <span className="font-medium text-fg">{source.site}</span>
            {source.date ? (
              <>
                <span aria-hidden="true">·</span>
                <span>{source.date}</span>
              </>
            ) : null}
          </div>
          <div className="text-small-body leading-5 font-medium text-fg-strong">
            {source.title}
          </div>
          {source.quote ? (
            <p className="m-0 border-l-2 border-line-strong pl-2 text-meta leading-4 text-muted-foreground">
              &ldquo;{source.quote}&rdquo;
            </p>
          ) : null}
        </div>
      </HoverCardContent>
    </HoverCard>
  );
}

export function SourcesNodeView({ items, max = 4 }: SourcesNode["props"]) {
  const ctx = useSourcesContext();
  const [localHot, setLocalHot] = useState<string | null>(null);
  const [localOpen, setLocalOpen] = useState<string | null>(null);
  const [showAll, setShowAll] = useState(false);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  if (items.length === 0) return null;

  const hotId = ctx ? ctx.hotId : localHot;
  const openId = ctx ? ctx.openId : localOpen;
  const setHot = ctx ? ctx.setHotId : setLocalHot;
  const toggleOpen = ctx
    ? ctx.toggleOpenId
    : (id: string) => setLocalOpen(prev => (prev === id ? null : id));

  const visibleCount = showAll ? items.length : Math.min(max, items.length);
  const visible = items.slice(0, visibleCount);
  const hiddenCount = items.length - visible.length;
  const openSource = openId ? items.find(s => s.id === openId) ?? null : null;

  const copyQuote = (source: SourceItem) => {
    const snippet = `"${source.quote ?? source.title}" — ${source.title}, ${source.site}${source.url ? ` (${source.url})` : ""}`;
    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
      navigator.clipboard.writeText(snippet).catch(() => {});
    }
    setCopiedId(source.id);
    window.setTimeout(() => {
      setCopiedId(curr => (curr === source.id ? null : curr));
    }, 1800);
  };

  return (
    <div className="flex min-w-0 flex-col gap-2.5" data-slot="component-block-sources">
      <div
        aria-label="Sources"
        className="flex flex-wrap items-center gap-1.5"
        role="group"
      >
        {visible.map((source, index) => {
          const isLit = hotId === source.id || openId === source.id;
          return (
            <HoverCard key={source.id}>
              <HoverCardTrigger
                render={
                  <button
                    aria-expanded={openId === source.id}
                    className={cn(
                      "inline-flex h-7 max-w-[200px] cursor-pointer items-center gap-1.5 rounded-sm px-2 text-meta transition-colors duration-100 focus-visible:shadow-focus-ring focus-visible:outline-none",
                      isLit
                        ? "bg-surface-3 text-fg-strong shadow-inset-strong"
                        : "bg-surface-2/60 text-muted-foreground shadow-hairline-inset hover:bg-surface-2 hover:text-fg"
                    )}
                    onBlur={() => setHot(null)}
                    onClick={() => toggleOpen(source.id)}
                    onFocus={() => setHot(source.id)}
                    onPointerEnter={() => setHot(source.id)}
                    onPointerLeave={() => setHot(null)}
                    type="button"
                  />
                }
              >
                <span className="flex size-4 shrink-0 items-center justify-center rounded-xxs bg-card text-count font-medium text-subtle tabular-nums shadow-hairline">
                  {index + 1}
                </span>
                <span className="truncate font-medium">{source.site}</span>
              </HoverCardTrigger>
              {source.quote ? (
                <HoverCardContent align="start" side="top">
                  <div className="flex flex-col gap-1">
                    <div className="text-small-body leading-5 font-medium text-fg-strong">
                      {source.title}
                    </div>
                    <p className="m-0 text-meta leading-4 text-muted-foreground">
                      <HighlightedQuote highlights={source.highlight} quote={source.quote} />
                    </p>
                  </div>
                </HoverCardContent>
              ) : null}
            </HoverCard>
          );
        })}

        {hiddenCount > 0 ? (
          <button
            className="inline-flex h-7 cursor-pointer items-center rounded-sm bg-surface-2/50 px-2 text-meta font-medium text-subtle shadow-hairline-inset transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
            onClick={() => setShowAll(true)}
            type="button"
          >
            +{hiddenCount}
          </button>
        ) : null}
      </div>

      {/* Unfolded in-place quote preview (AffectUI `cited-answer-clean.tsx`) */}
      {openSource ? (
        <div
          className="flex flex-col gap-2 rounded-md bg-surface-2/45 p-3 shadow-hairline-inset"
          data-slot="component-block-source-preview"
        >
          <div className="flex items-start justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <span className="flex size-5 shrink-0 items-center justify-center rounded-xxs bg-card text-count font-medium text-muted-foreground shadow-hairline">
                {glyphLetter(openSource.site, openSource.title)}
              </span>
              <div className="min-w-0">
                <div className="truncate text-small-body leading-5 font-medium text-fg-strong">
                  {openSource.title}
                </div>
                <div className="flex flex-wrap items-center gap-1.5 text-transcript-caption text-subtle">
                  <span>{openSource.site}</span>
                  {openSource.url ? (
                    <>
                      <span aria-hidden="true">·</span>
                      <span>{domainOf(openSource.url)}</span>
                    </>
                  ) : null}
                  {openSource.date ? (
                    <>
                      <span aria-hidden="true">·</span>
                      <span>{openSource.date}</span>
                    </>
                  ) : null}
                </div>
              </div>
            </div>
            <button
              aria-label="Close source preview"
              className="flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-xs text-subtle transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
              onClick={() => toggleOpen(openSource.id)}
              type="button"
            >
              <X aria-hidden="true" className="size-3.5" />
            </button>
          </div>

          {openSource.quote ? (
            <blockquote className="m-0 border-l-2 border-line-strong pl-2.5 text-meta leading-5 text-fg-2">
              <HighlightedQuote highlights={openSource.highlight} quote={openSource.quote} />
            </blockquote>
          ) : null}

          <div className="flex flex-wrap items-center gap-3 pt-0.5 text-meta">
            <button
              className="inline-flex cursor-pointer items-center gap-1 font-medium text-muted-foreground transition-colors hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
              onClick={() => copyQuote(openSource)}
              type="button"
            >
              {copiedId === openSource.id ? (
                <>
                  <Check aria-hidden="true" className="size-3.5 text-success" />
                  <span className="text-success">Quote copied</span>
                </>
              ) : (
                <>
                  <Copy aria-hidden="true" className="size-3.5" />
                  <span>Copy quote</span>
                </>
              )}
            </button>
            {openSource.url ? (
              <a
                className="inline-flex items-center gap-1 font-medium text-muted-foreground no-underline transition-colors hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
                href={openSource.url}
                rel="noreferrer noopener"
                target="_blank"
              >
                <span>Open source</span>
                <ArrowUpRight aria-hidden="true" className="size-3.5" />
              </a>
            ) : null}
          </div>
        </div>
      ) : null}
    </div>
  );
}
