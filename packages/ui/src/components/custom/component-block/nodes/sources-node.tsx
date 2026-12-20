import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `sources` node (AffectUI `cited-answer-clean.tsx`): numbered source chips that match the
 * `[n]` markers in sibling `markdown`. A chip opens an in-place preview with the title, site,
 * domain, and date, plus "Open source" and "Copy citation".
 */
import { useState } from "react";

import { ArrowUpRight, Check, Copy, X } from "../../../../icons";
import { cn } from "../../../../lib/utils";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "../../../hover-card";
import { isHttpsUrl, moreLabel } from "../block-utils";
import { useCopyFeedback } from "../hooks/use-copy-feedback";
import type { SourceItem, SourcesNode } from "../types";

const VISIBLE_SOURCES = 4;

function domainOf(url: string): string {
  try {
    return new URL(url).hostname.replace(/^www\./u, "");
  } catch {
    return url;
  }
}

function glyphLetter(site: string, title: string): string {
  const match = (site || title).match(/[\p{L}\p{N}]/u);
  return match?.[0]?.toUpperCase() ?? "S";
}

function SourcePreview({
  source,
  copied,
  onClose,
  onCopy,
}: {
  source: SourceItem;
  copied: boolean;
  onClose: () => void;
  onCopy: () => void;
}) {
  const locale = useLocale();
  const link = isHttpsUrl(source.url) ? source.url : null;
  return (
    <div
      className="flex flex-col gap-2 rounded-md bg-surface-2/45 p-3 shadow-hairline-inset"
      data-slot="component-block-source-preview"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span
            aria-hidden="true"
            className="flex size-5 shrink-0 items-center justify-center rounded-xxs bg-card text-count font-medium text-muted-foreground shadow-hairline"
          >
            {glyphLetter(source.site, source.title)}
          </span>
          <div className="min-w-0">
            <div className="truncate text-small-body leading-5 font-medium text-fg-strong">
              {source.title}
            </div>
            <div className="flex flex-wrap items-center gap-1.5 text-transcript-caption text-subtle">
              <span>{source.site}</span>
              {link ? (
                <>
                  <span aria-hidden="true">·</span>
                  <span>{domainOf(link)}</span>
                </>
              ) : null}
              {source.date ? (
                <>
                  <span aria-hidden="true">·</span>
                  <span>{source.date}</span>
                </>
              ) : null}
            </div>
          </div>
        </div>
        <button
          aria-label={m.ui_content_close_source_preview({}, { locale })}
          className="flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-xs text-subtle transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
          onClick={onClose}
          type="button"
        >
          <X aria-hidden="true" className="size-3.5" />
        </button>
      </div>

      <div className="flex flex-wrap items-center gap-3 pt-0.5 text-meta">
        <button
          className="inline-flex cursor-pointer items-center gap-1 font-medium text-muted-foreground transition-colors hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
          onClick={onCopy}
          type="button"
        >
          {copied ? (
            <>
              <Check aria-hidden="true" className="size-3.5 text-success" />
              <span className="text-success">{m.ui_content_citation_copied({}, { locale })}</span>
            </>
          ) : (
            <>
              <Copy aria-hidden="true" className="size-3.5" />
              <span>{m.ui_content_copy_citation({}, { locale })}</span>
            </>
          )}
        </button>
        {link ? (
          <a
            className="inline-flex items-center gap-1 font-medium text-muted-foreground no-underline transition-colors hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
            href={link}
            rel="noreferrer noopener"
            target="_blank"
          >
            <span>{m.ui_content_open_source({}, { locale })}</span>
            <ArrowUpRight aria-hidden="true" className="size-3.5" />
          </a>
        ) : null}
      </div>
    </div>
  );
}

export function SourcesNodeView({ items, overflow }: SourcesNode["props"]) {
  const locale = useLocale();
  const [openId, setOpenId] = useState<string | null>(null);
  const [showAll, setShowAll] = useState(false);
  const { copied, copy } = useCopyFeedback();

  if (items.length === 0) return null;

  const visible = showAll ? items : items.slice(0, VISIBLE_SOURCES);
  const hiddenCount = items.length - visible.length;
  const openSource = openId ? (items.find(source => source.id === openId) ?? null) : null;

  return (
    <div className="flex min-w-0 flex-col gap-2.5" data-slot="component-block-sources">
      <div
        aria-label={m.ui_content_sources({}, { locale })}
        className="flex flex-wrap items-center gap-1.5"
        role="group"
      >
        {visible.map((source, index) => {
          const open = openId === source.id;
          return (
            <HoverCard key={source.id}>
              <HoverCardTrigger
                render={
                  <button
                    aria-expanded={open}
                    aria-label={m.ui_content_citation(
                      { num: index + 1, title: source.title },
                      { locale }
                    )}
                    className={cn(
                      "inline-flex h-7 max-w-[200px] cursor-pointer items-center gap-1.5 rounded-sm px-2 text-meta transition-colors duration-100 focus-visible:shadow-focus-ring focus-visible:outline-none",
                      open
                        ? "bg-surface-3 text-fg-strong shadow-inset-strong"
                        : "bg-surface-2/60 text-muted-foreground shadow-hairline-inset hover:bg-surface-2 hover:text-fg"
                    )}
                    data-slot="source-chip"
                    onClick={() => setOpenId(prev => (prev === source.id ? null : source.id))}
                    type="button"
                  />
                }
              >
                <span className="flex size-4 shrink-0 items-center justify-center rounded-xxs bg-card text-count font-medium text-subtle tabular-nums shadow-hairline">
                  {index + 1}
                </span>
                <span className="truncate font-medium">{source.site}</span>
              </HoverCardTrigger>
              <HoverCardContent align="start" side="top">
                <div className="flex flex-col gap-1">
                  <div className="text-small-body leading-5 font-medium text-fg-strong">
                    {source.title}
                  </div>
                  {source.date ? (
                    <div className="text-transcript-caption text-subtle">{source.date}</div>
                  ) : null}
                </div>
              </HoverCardContent>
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
        {overflow && overflow > 0 ? (
          <span className="text-meta text-subtle" data-slot="component-block-overflow">
            {moreLabel(overflow, locale)}
          </span>
        ) : null}
      </div>

      {openSource ? (
        <SourcePreview
          copied={copied === openSource.id}
          onClose={() => setOpenId(null)}
          onCopy={() => {
            void copy(openSource.id, `${openSource.title}, ${openSource.site} (${openSource.url})`);
          }}
          source={openSource}
        />
      ) : null}
    </div>
  );
}
