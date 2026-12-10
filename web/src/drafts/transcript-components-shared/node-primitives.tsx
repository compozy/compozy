/**
 * Built-in node renderers for `ComponentBlockView` (visualization-map v2 §2 & §4).
 *
 * Composes `@compozy/ui` primitives (`Pill`, `MetadataList`, `Progress`, `Markdown`, `Avatar`,
 * `Button`) using project tokens only.
 */
import { CircleAlert, CircleCheck, Info, TriangleAlert } from "@compozy/ui/icons";
import { Fragment, useState } from "react";

import {
  Avatar,
  AvatarFallback,
  Button,
  Markdown,
  MetadataList,
  Pill,
  cn,
  type PillTone,
} from "@compozy/ui";

import { TranscriptTokenIcon } from "./extension-mark";
import type {
  BadgeNode,
  ImageNode,
  MarkdownNode,
  MetadataItem,
  MetadataNode,
  ProgressNode,
  TextNode,
  TextTone,
  TranscriptTone,
} from "./types";
import { ProgressMeterView } from "./viz/progress-meter";
import { useSourcesContext } from "./hooks/use-sources-context";
import { InlineCitationMarker } from "./viz/sources-node";

export { StatNodeView, StatStripView } from "./stat-node";

const PILL_TONE: Record<TranscriptTone, PillTone> = {
  neutral: "neutral",
  info: "info",
  success: "success",
  warning: "warning",
  danger: "destructive",
};

const TEXT_TONE_CLASS: Record<TextTone, string> = {
  default: "text-fg",
  muted: "text-muted-foreground",
  success: "text-success",
  warning: "text-warning",
  danger: "text-destructive",
};

const CALLOUT_TONE_CLASS: Record<TextTone, string> = {
  default: "bg-surface-2/60 text-fg",
  muted: "bg-surface-2/45 text-muted-foreground",
  success: "bg-success-tint text-success",
  warning: "bg-warning-tint text-warning",
  danger: "bg-destructive-tint text-destructive",
};

export function BadgeNodeView({
  label,
  tone = "neutral",
  className,
}: BadgeNode["props"] & { className?: string }) {
  const trimmed = label.trim();
  if (!trimmed) return null;
  const pillTone = PILL_TONE[tone] ?? "neutral";
  const showDot = tone !== "neutral";
  return (
    <Pill
      className={cn("max-w-full rounded-xxs px-1.5 font-medium", className)}
      form="tint"
      size="xs"
      tone={pillTone}
    >
      {showDot ? <Pill.Dot size="sm" tone={pillTone} /> : null}
      <span className="truncate">{trimmed}</span>
    </Pill>
  );
}

function DefaultCalloutIcon({ tone }: { tone: TextTone }) {
  if (tone === "success")
    return <CircleCheck aria-hidden="true" className="mt-0.5 size-4 shrink-0" />;
  if (tone === "warning")
    return <TriangleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0" />;
  if (tone === "danger")
    return <CircleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0" />;
  return <Info aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-subtle" />;
}

/** `text` → body prose OR one-line tinted `"callout"` notice (`visualization-map-v2.md` §2). */
export function TextNodeView({
  content,
  tone = "default",
  weight = "regular",
  variant = "body",
  icon,
}: TextNode["props"]) {
  if (variant === "callout") {
    return (
      <div
        className={cn(
          "flex items-start gap-2.5 rounded-md px-3 py-2.5 text-small-body leading-5 shadow-hairline-inset",
          CALLOUT_TONE_CLASS[tone],
          weight === "medium" ? "font-medium" : "font-normal"
        )}
        data-slot="component-block-callout"
        role="note"
      >
        {icon ? (
          <TranscriptTokenIcon className="mt-0.5 size-4 shrink-0" token={icon} />
        ) : (
          <DefaultCalloutIcon tone={tone} />
        )}
        <p className="m-0 min-w-0 flex-1 [overflow-wrap:anywhere]">{content}</p>
      </div>
    );
  }

  return (
    <p
      className={cn(
        "m-0 text-small-body leading-5 [overflow-wrap:anywhere]",
        TEXT_TONE_CLASS[tone],
        weight === "medium" ? "font-medium" : "font-normal"
      )}
    >
      {content}
    </p>
  );
}

const MARKDOWN_CLAMP_CHARS = 380;
const MARKDOWN_CLAMP_LINES = 6;
const CITATION_RE = /\[(\d+)\]/u;

function shouldClampMarkdown(content: string, truncated?: boolean): boolean {
  if (truncated) return true;
  if (content.length > MARKDOWN_CLAMP_CHARS) return true;
  return content.split(/\r?\n/u).length > MARKDOWN_CLAMP_LINES;
}

/** Splits a line into citation, bold, and plain tokens keyed by their character offset. */
function inlineTokens(line: string): { token: string; start: number }[] {
  const tokens: { token: string; start: number }[] = [];
  let start = 0;
  for (const token of line.split(/(\[\d+\]|\*\*[^*]+\*\*)/gu)) {
    tokens.push({ token, start });
    start += token.length;
  }
  return tokens;
}

/** Renders one line of cited prose: `[n]` markers, bold runs, and plain text. */
function renderInlineTokens(line: string) {
  return inlineTokens(line).map(({ token, start }) => {
    const citeMatch = /^\[(\d+)\]$/u.exec(token);
    if (citeMatch) {
      return <InlineCitationMarker key={start} num={Number(citeMatch[1])} />;
    }
    const boldMatch = /^\*\*([^*]+)\*\*$/u.exec(token);
    if (boldMatch) {
      return (
        <strong className="font-medium text-fg-strong" key={start}>
          {boldMatch[1]}
        </strong>
      );
    }
    return <Fragment key={start}>{token}</Fragment>;
  });
}

/** Renders bold `**text**` and inline `[n]` citations linked to sibling `sources` (`cited-answer-clean`). */
function CitedProseBlock({ content }: { content: string }) {
  const paragraphs = content.split(/\n{2,}/u).filter(p => p.trim().length > 0);

  return (
    <div className="flex flex-col gap-2.5 text-small-body leading-5 text-fg-2">
      {paragraphs.map((paragraph, pIdx) => {
        const lines = paragraph.split(/\r?\n/u);
        const isBulletList = lines.every(l => l.trim().startsWith("- "));
        if (isBulletList) {
          return (
            <ul className="m-0 flex list-disc flex-col gap-1.5 pl-4" key={pIdx}>
              {lines.map((line, lIdx) => (
                <li className="[overflow-wrap:anywhere]" key={lIdx}>
                  {renderInlineTokens(line.trim().slice(2))}
                </li>
              ))}
            </ul>
          );
        }
        return (
          <p className="m-0 [overflow-wrap:anywhere]" key={pIdx}>
            {renderInlineTokens(paragraph)}
          </p>
        );
      })}
    </div>
  );
}

/** `markdown` → `Markdown compact` (or interactive cited prose when sibling `sources` exist). */
export function MarkdownNodeView({ content, truncated }: MarkdownNode["props"]) {
  const sourcesCtx = useSourcesContext();
  const hasCitations = Boolean(sourcesCtx && CITATION_RE.test(content));

  const clampable = !hasCitations && shouldClampMarkdown(content, truncated);
  const [expanded, setExpanded] = useState(false);
  const clamped = clampable && !expanded;

  return (
    <div className="flex min-w-0 flex-col gap-1.5" data-slot="component-block-markdown">
      <div className={cn("relative min-w-0", clamped && "max-h-[220px] overflow-hidden")}>
        {hasCitations ? (
          <CitedProseBlock content={content} />
        ) : (
          <Markdown className="text-small-body leading-5 text-fg-2" compact>
            {content}
          </Markdown>
        )}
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
          {expanded ? "Show less" : "Show more"}
        </Button>
      ) : null}
    </div>
  );
}

function initialsOf(name: string): string {
  const parts = name.trim().split(/\s+/u).filter(Boolean);
  if (parts.length === 0) return "?";
  if (parts.length === 1) return parts[0]!.slice(0, 2).toUpperCase();
  return `${parts[0]![0] ?? ""}${parts[parts.length - 1]![0] ?? ""}`.toUpperCase();
}

function MetadataAvatar({ url, alt }: { url: string; alt: string }) {
  const [failed, setFailed] = useState(false);
  return (
    <Avatar className="size-5 shrink-0 data-[size=sm]:size-5" size="sm">
      {failed ? (
        <AvatarFallback className="text-count">{initialsOf(alt)}</AvatarFallback>
      ) : (
        <img
          alt={alt}
          className="aspect-square size-full rounded-full object-cover"
          decoding="sync"
          loading="eager"
          onError={() => setFailed(true)}
          referrerPolicy="no-referrer"
          src={url}
        />
      )}
    </Avatar>
  );
}

function MetadataValueContent({
  item,
  prominent = false,
}: {
  item: MetadataItem;
  prominent?: boolean;
}) {
  const valueToneClass = item.tone
    ? TEXT_TONE_CLASS[item.tone]
    : prominent
      ? "text-fg-strong"
      : "text-fg";
  const hasPhoto = Boolean(item.image?.url && isSafeImageUrl(item.image.url));

  return (
    <span
      className={cn(
        "inline-flex min-w-0 items-center gap-1.5 [overflow-wrap:anywhere]",
        prominent ? "text-card-title font-medium tabular-nums" : "text-small-body font-normal",
        valueToneClass
      )}
    >
      {hasPhoto && item.image ? (
        <MetadataAvatar alt={item.image.alt} url={item.image.url} />
      ) : item.icon ? (
        <TranscriptTokenIcon
          className={cn("size-3.5 shrink-0", !item.tone && "text-subtle")}
          token={item.icon}
        />
      ) : null}
      <span className="min-w-0">{item.value}</span>
    </span>
  );
}

function qualifiesForFactStrip(items: readonly MetadataItem[]): boolean {
  if (items.length === 0 || items.length > 3) return false;
  return items.every(
    item => item.label.length <= 20 && item.value.length <= 28 && !item.value.includes("\n")
  );
}

export function MetadataNodeView({ items }: MetadataNode["props"]) {
  if (items.length === 0) return null;

  if (qualifiesForFactStrip(items)) {
    const colClass =
      items.length === 1
        ? "grid-cols-1"
        : items.length === 2
          ? "grid-cols-1 divide-y divide-line-soft @[320px]/card:grid-cols-2 @[320px]/card:divide-x @[320px]/card:divide-y-0"
          : "grid-cols-1 divide-y divide-line-soft @[360px]/card:grid-cols-3 @[360px]/card:divide-x @[360px]/card:divide-y-0";
    return (
      <dl
        className={cn("m-0 grid border-y border-line-soft", colClass)}
        data-slot="component-block-fact-strip"
      >
        {items.map(item => (
          <div
            className="flex min-w-0 flex-col gap-1 px-3 py-2.5 first:pl-0 last:pr-0"
            key={`${item.label}:${item.value}`}
          >
            <dt className="truncate text-eyebrow font-normal text-subtle">{item.label}</dt>
            <dd className="m-0 min-w-0">
              <MetadataValueContent item={item} prominent />
            </dd>
          </div>
        ))}
      </dl>
    );
  }

  return (
    <MetadataList
      className="gap-y-0 divide-y divide-line-soft border-y border-line-soft"
      data-slot="component-block-metadata-list"
    >
      {items.map(item => (
        <MetadataList.Row
          className="min-h-9 grid-cols-1 gap-x-4 gap-y-0.5 py-2 @[340px]/card:grid-cols-[minmax(96px,min(40%,164px))_minmax(0,1fr)] @[340px]/card:items-center"
          key={`${item.label}:${item.value}`}
          label={item.label}
          termProps={{
            className: "truncate text-meta font-normal tracking-normal text-subtle",
          }}
          valueProps={{
            className: "min-w-0 text-small-body text-fg [overflow-wrap:anywhere]",
          }}
        >
          <MetadataValueContent item={item} />
        </MetadataList.Row>
      ))}
    </MetadataList>
  );
}

export function ProgressNodeView(props: ProgressNode["props"]) {
  return <ProgressMeterView {...props} />;
}

function isSafeImageUrl(url?: string): boolean {
  if (!url) return false;
  const trimmed = url.trim();
  if (trimmed.length === 0) return false;
  return (
    trimmed.startsWith("https://") || trimmed.startsWith("/") || trimmed.startsWith("data:image/")
  );
}

export function ImageNodeView({ url, alt, aspect = "wide" }: ImageNode["props"]) {
  if (!isSafeImageUrl(url)) return null;
  return (
    <figure
      className={cn(
        "m-0 overflow-hidden rounded-lg bg-surface-2/45 shadow-hairline-inset",
        aspect === "square" ? "aspect-square w-full max-w-[200px]" : "aspect-video w-full"
      )}
      data-slot="component-block-image"
    >
      <img
        alt={alt}
        className="size-full object-cover"
        decoding="sync"
        loading="eager"
        referrerPolicy="no-referrer"
        src={url}
      />
    </figure>
  );
}
