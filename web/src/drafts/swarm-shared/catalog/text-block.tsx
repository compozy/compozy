/**
 * `text` block renderer (`_dx.md` §Block catalog (v1)).
 * Renders every v1 span kind: `text`, `mention`, `cite`, `session`, `code`, and
 * same-origin-only `link` (external URLs are refused cleanly without navigating).
 */
import { Link2, MessageSquare, ShieldAlert } from "@compozy/ui/icons";

import { Tooltip, TooltipContent, TooltipTrigger, cn, toast } from "@compozy/ui";

import { SessionMentionChip } from "@/components/assistant-ui/session-composer-mention-chip";

import type { PanelTextSpan } from "../block-model";

function isSafeSameOriginHref(href: string): boolean {
  return href.startsWith("/") && !href.startsWith("//");
}

/** Content keys for the spans: a repeated span gets its occurrence number. */
function keyedSpans(spans: readonly PanelTextSpan[]) {
  const seen = new Map<string, number>();
  return spans.map(span => {
    const base = `${span.kind}-${span.value}-${String(span.ref ?? "")}`;
    const occurrence = seen.get(base) ?? 0;
    seen.set(base, occurrence + 1);
    return { span, key: occurrence === 0 ? base : `${base}-${occurrence}` };
  });
}

export interface TextSpanRunProps {
  spans: readonly PanelTextSpan[];
  onCite?: (ref: number) => void;
  onMention?: (name: string) => void;
  onOpenSession?: (sessionId: string) => void;
  className?: string;
}

export function TextSpanRun({
  spans,
  onCite,
  onMention,
  onOpenSession,
  className,
}: TextSpanRunProps) {
  return (
    <span
      className={cn("text-small-body leading-relaxed text-fg [overflow-wrap:anywhere]", className)}
    >
      {keyedSpans(spans).map(({ span, key }) => {
        if (span.kind === "text") {
          return <span key={key}>{span.value}</span>;
        }

        if (span.kind === "mention") {
          const name = span.value.replace(/^@/, "");
          return (
            <span className="mx-0.5 inline-flex align-baseline" key={key}>
              <SessionMentionChip
                kind="agent"
                label={`@${name}`}
                onOpen={() => {
                  if (onMention) onMention(name);
                  else toast.message(`Filtered to @${name}`);
                }}
                target={name}
              />
            </span>
          );
        }

        if (span.kind === "cite") {
          const refNum =
            typeof span.ref === "number" ? span.ref : Number(span.value.replace(/^#/, ""));
          return (
            <button
              className="mx-0.5 inline-flex items-baseline rounded-xxs bg-surface-2 px-1.5 py-0.5 font-mono text-mono-id text-fg-strong outline-none hover:underline focus-visible:shadow-focus-ring"
              key={key}
              onClick={() => {
                if (Number.isFinite(refNum) && onCite) onCite(refNum);
                else toast.message(`Jumped to ${span.value}`);
              }}
              type="button"
            >
              {span.value.startsWith("#") ? span.value : `#${span.value}`}
            </button>
          );
        }

        if (span.kind === "session") {
          const sessionId = typeof span.ref === "string" ? span.ref : span.value;
          return (
            <button
              className="mx-0.5 inline-flex items-center gap-1 rounded-xs border border-line bg-canvas-soft px-1.5 py-0.5 font-mono text-mono-id text-fg outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-ring"
              key={key}
              onClick={() => {
                if (onOpenSession) onOpenSession(sessionId);
                else toast.message(`Opened session ${sessionId}`);
              }}
              type="button"
            >
              <MessageSquare aria-hidden="true" className="size-3 shrink-0 text-subtle" />
              <span>{span.value}</span>
            </button>
          );
        }

        if (span.kind === "code") {
          return (
            <code
              className="mx-0.5 rounded-xxs border border-line-soft bg-code-bg px-1.5 py-0.5 font-mono text-mono-id text-fg"
              key={key}
            >
              {span.value}
            </code>
          );
        }

        const href = typeof span.ref === "string" ? span.ref : span.value;
        if (isSafeSameOriginHref(href)) {
          return (
            <button
              className="mx-0.5 inline-flex items-center gap-1 text-brand-strong underline decoration-line-strong underline-offset-3 outline-none hover:decoration-brand-strong focus-visible:shadow-focus-ring"
              key={key}
              onClick={() => toast.message(`Navigated to ${href}`)}
              type="button"
            >
              <Link2 aria-hidden="true" className="size-3 shrink-0" />
              <span>{span.value}</span>
            </button>
          );
        }

        return (
          <Tooltip key={key}>
            <TooltipTrigger
              render={
                <button
                  className="mx-0.5 inline-flex cursor-default items-center gap-1 rounded-xxs bg-surface-2 px-1.5 py-0.5 text-micro text-subtle"
                  type="button"
                />
              }
            >
              <ShieldAlert aria-hidden="true" className="size-3 shrink-0" />
              <span>{span.value}</span>
            </TooltipTrigger>
            <TooltipContent>External links are blocked inside extension panels.</TooltipContent>
          </Tooltip>
        );
      })}
    </span>
  );
}

export interface TextBlockProps {
  spans: readonly PanelTextSpan[];
  onCite?: (ref: number) => void;
  onMention?: (name: string) => void;
  onOpenSession?: (sessionId: string) => void;
}

export function TextBlock({ spans, onCite, onMention, onOpenSession }: TextBlockProps) {
  return (
    <p className="m-0" data-slot="catalog-text-block">
      <TextSpanRun
        onCite={onCite}
        onMention={onMention}
        onOpenSession={onOpenSession}
        spans={spans}
      />
    </p>
  );
}
