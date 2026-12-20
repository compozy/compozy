import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `markdown` node: safe compact markdown. When the block has a `sources` node, `[n]` markers
 * in paragraphs and list items link to source item `n` (AffectUI `cited-answer-clean.tsx`).
 * Long content clamps behind "Show more".
 */
import { Children, useState, type ReactNode } from "react";
import type { Components } from "streamdown";

import { cn } from "../../../../lib/utils";
import { Button } from "../../../button";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "../../../hover-card";
import { Markdown } from "../../markdown";
import { MarkdownLi, MarkdownParagraph } from "../../markdown-prose-parts";
import { isHttpsUrl } from "../block-utils";
import { useBlockSources } from "../hooks/use-block-context";
import type { MarkdownNode, SourceItem } from "../types";

const MARKDOWN_CLAMP_CHARS = 380;
const MARKDOWN_CLAMP_LINES = 6;
const CITATION_SPLIT = /(\[\d+\])/u;
const CITATION_TOKEN = /^\[(\d+)\]$/u;

function shouldClamp(content: string): boolean {
  if (content.length > MARKDOWN_CLAMP_CHARS) return true;
  return content.split(/\r?\n/u).length > MARKDOWN_CLAMP_LINES;
}

function citedSource(items: readonly SourceItem[], num: number): SourceItem | null {
  const item = num >= 1 ? items[num - 1] : undefined;
  return item && isHttpsUrl(item.url) ? item : null;
}

function CitationMarker({ num, source }: { num: number; source: SourceItem }) {
  const locale = useLocale();
  return (
    <HoverCard>
      <HoverCardTrigger
        aria-label={m.ui_content_citation({ num, title: source.title }, { locale })}
        className="mx-0.5 inline-flex h-[17px] min-w-[17px] items-center justify-center rounded-xxs bg-surface-2 px-1 align-baseline text-count leading-none font-medium text-muted-foreground tabular-nums no-underline shadow-hairline-inset transition-colors duration-100 hover:bg-surface-3 hover:text-fg-strong focus-visible:shadow-focus-ring focus-visible:outline-none"
        data-slot="citation-marker"
        href={source.url}
        rel="noreferrer noopener"
        target="_blank"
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
          <div className="text-small-body leading-5 font-medium text-fg-strong">{source.title}</div>
        </div>
      </HoverCardContent>
    </HoverCard>
  );
}

/** Splits one text run into plain text and citation markers. Keys use the character offset. */
function citeText(text: string, items: readonly SourceItem[]): ReactNode {
  if (!text.includes("[")) return text;
  const parts: ReactNode[] = [];
  let offset = 0;
  for (const token of text.split(CITATION_SPLIT)) {
    const match = CITATION_TOKEN.exec(token);
    const num = match ? Number(match[1]) : 0;
    const source = match ? citedSource(items, num) : null;
    if (source) parts.push(<CitationMarker key={`cite-${offset}`} num={num} source={source} />);
    else if (token) parts.push(token);
    offset += token.length;
  }
  return parts;
}

function withCitations(children: ReactNode, items: readonly SourceItem[] | null): ReactNode {
  if (!items || items.length === 0) return children;
  return Children.map(children, child =>
    typeof child === "string" ? citeText(child, items) : child
  );
}

function CitedParagraph(props: Parameters<typeof MarkdownParagraph>[0]) {
  const items = useBlockSources();
  return <MarkdownParagraph {...props}>{withCitations(props.children, items)}</MarkdownParagraph>;
}

function CitedListItem(props: Parameters<typeof MarkdownLi>[0]) {
  const items = useBlockSources();
  return <MarkdownLi {...props}>{withCitations(props.children, items)}</MarkdownLi>;
}

const CITED_COMPONENTS: Partial<Components> = {
  p: CitedParagraph,
  li: CitedListItem,
};

export function MarkdownNodeView({ content }: MarkdownNode["props"]) {
  const locale = useLocale();
  const items = useBlockSources();
  const [expanded, setExpanded] = useState(false);
  const cited = Boolean(items && items.length > 0 && /\[\d+\]/u.test(content));
  const clampable = !cited && shouldClamp(content);
  const clamped = clampable && !expanded;

  return (
    <div className="flex min-w-0 flex-col gap-1.5" data-slot="component-block-markdown">
      <div className={cn("relative min-w-0", clamped && "max-h-[220px] overflow-hidden")}>
        <Markdown
          className="text-small-body leading-5 text-fg-2"
          compact
          components={cited ? CITED_COMPONENTS : undefined}
        >
          {content}
        </Markdown>
        {clamped ? (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-x-0 bottom-0 h-14 bg-gradient-to-t from-card via-card/85 to-transparent"
          />
        ) : null}
      </div>
      {clampable ? (
        <Button
          aria-expanded={expanded}
          className="-ml-1 h-auto w-fit px-1 py-0.5 text-meta font-medium text-subtle hover:text-fg"
          onClick={() => setExpanded(prev => !prev)}
          size="xs"
          type="button"
          variant="link"
        >
          {expanded
            ? m.ui_content_show_less({}, { locale })
            : m.ui_content_show_more({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}
