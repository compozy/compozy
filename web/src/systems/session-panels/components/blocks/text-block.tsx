import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn } from "@compozy/ui";
import { ArrowRight, Link2, MessagesSquare } from "@compozy/ui/icons";
import { useRouter } from "@tanstack/react-router";
import { use } from "react";

import { PanelSectionContext } from "../../contexts/panel-block-context";

import { panelCiteNumber } from "../../lib/panel-feed";
import { isSameOriginPath } from "../../lib/panel-format";
import type { PanelBlock, PanelSpan } from "../../types";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { PanelClockTime } from "./panel-clock-time";
import { PanelHighlight } from "./panel-highlight";

/** A same-origin link; it navigates inside the app and never leaves it. */
function PanelPathLink({ path, label }: { path: string; label: string }) {
  const router = useRouter();
  return (
    <button
      className="mx-0.5 inline-flex items-center gap-1 text-brand-strong underline decoration-line-strong underline-offset-3 outline-none hover:decoration-brand-strong focus-visible:shadow-focus-ring"
      onClick={() => router.history.push(path)}
      type="button"
    >
      <Link2 aria-hidden="true" className="size-3 shrink-0" />
      <span>{label}</span>
    </button>
  );
}

const CHIP = "mx-0.5 inline-flex items-baseline rounded-xxs bg-surface-2 px-1.5 py-0.5";

function spanKey(span: PanelSpan, index: number): string {
  return `${span.type ?? "text"}-${index}`;
}

export interface PanelSpanRunProps {
  spans: readonly PanelSpan[];
  className?: string;
  /** A feed jumps to the cited item; without it a citation reads as a chip. */
  onCite?: (number: number) => void;
  /** A feed filters by the mentioned name; without it a mention reads as text. */
  onMention?: (name: string) => void;
  /** A feed marks its search query inside text and code spans. */
  highlight?: string;
}

/**
 * A run of v1 spans: `text`, `mention`, `cite`, `session`, `code` and same-origin `link`. Ids
 * read in mono; a link to any other origin never navigates.
 */
export function PanelSpanRun({
  spans,
  className,
  onCite,
  onMention,
  highlight,
}: PanelSpanRunProps) {
  const locale = useLocale();

  const { onOpenSession, inspectMember, memberSessionId } = usePanelBlockHost();
  return (
    <span
      className={cn("text-small-body leading-relaxed text-fg [overflow-wrap:anywhere]", className)}
    >
      {spans.map((span, index) => {
        const key = spanKey(span, index);
        const text = span.text ?? span.name ?? span.id ?? "";
        switch (span.type) {
          case "mention": {
            const name = (span.name ?? text).replace(/^@/, "");
            const member = span.name && memberSessionId?.(name);
            return onMention || (member && inspectMember) ? (
              <button
                className="rounded-xxs font-medium text-fg-strong outline-none hover:underline focus-visible:shadow-focus-ring"
                key={key}
                onClick={event => {
                  if (onMention) onMention(name);
                  else if (member) inspectMember?.(member, event.currentTarget);
                }}
                type="button"
              >
                @{name}
              </button>
            ) : (
              <span className="font-medium text-fg-strong" key={key}>
                @{name}
              </span>
            );
          }
          case "cite": {
            const label = text.startsWith("#") ? text : `#${span.ref ?? text}`;
            const cited = panelCiteNumber(span);
            return onCite && cited !== null ? (
              <button
                aria-label={m.panels_go_to_value({ value: label }, { locale })}
                className={cn(
                  CHIP,
                  "font-mono text-mono-id text-fg-strong outline-none transition-colors duration-fast ease-out hover:bg-selected focus-visible:shadow-focus-ring"
                )}
                data-cite={cited}
                key={key}
                onClick={() => onCite(cited)}
                type="button"
              >
                {label}
              </button>
            ) : (
              <span className={cn(CHIP, "font-mono text-mono-id text-fg-strong")} key={key}>
                {label}
              </span>
            );
          }
          case "session": {
            const sessionId = span.id ?? span.ref ?? "";
            return (
              <button
                className="mx-0.5 inline-flex items-center gap-1 rounded-xs border border-line px-1.5 py-0.5 text-meta text-fg outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-ring disabled:cursor-default"
                disabled={!onOpenSession || sessionId === ""}
                key={key}
                onClick={event => {
                  if (inspectMember) inspectMember(sessionId, event.currentTarget);
                  else onOpenSession?.(sessionId);
                }}
                type="button"
              >
                <MessagesSquare aria-hidden="true" className="size-3 shrink-0 text-subtle" />
                <span>{span.text ?? span.name ?? sessionId}</span>
              </button>
            );
          }
          case "tab":
            return <PanelTabLink id={span.id} label={text} reference={span.ref} key={key} />;
          case "time":
            return <PanelClockTime iso={text} key={key} />;
          case "code":
            return (
              <code className={cn(CHIP, "font-mono text-mono-id text-fg")} key={key}>
                <PanelHighlight query={highlight} text={text} />
              </code>
            );
          case "link":
            return isSameOriginPath(span.url) ? (
              <PanelPathLink key={key} label={text || span.url} path={span.url} />
            ) : (
              <span key={key}>{text}</span>
            );
          default:
            return (
              <span key={key}>
                <PanelHighlight query={highlight} text={text} />
              </span>
            );
        }
      })}
    </span>
  );
}

function PanelTabLink({
  id,
  label,
  reference,
}: {
  id?: string;
  label: string;
  reference?: string;
}) {
  const { onTabLink } = usePanelBlockHost();
  const open = id ? onTabLink?.(id, reference) : undefined;
  if (!open) return <span>{label}</span>;
  return (
    <button className="underline underline-offset-3" onClick={open} type="button">
      {label}
    </button>
  );
}

/** Spans that only navigate: a tab of this panel or a session. */
function isNavigationSpan(span: PanelSpan): boolean {
  return span.type === "tab" || span.type === "session";
}

/** One navigation button of a card: open a tab of this panel or a session. */
function PanelNavButton({ span }: { span: PanelSpan }) {
  const { onTabLink, onOpenSession, inspectMember } = usePanelBlockHost();
  const label = span.text ?? span.name ?? span.id ?? "";
  const id = span.id ?? span.ref ?? "";
  const open =
    span.type === "tab"
      ? span.id
        ? onTabLink?.(span.id, span.ref)
        : undefined
      : onOpenSession && id
        ? () => onOpenSession(id)
        : undefined;
  return (
    <Button
      disabled={!open}
      onClick={event => {
        if (span.type === "session" && inspectMember) inspectMember(id, event.currentTarget);
        else open?.();
      }}
      size="xs"
      type="button"
      variant="secondary"
    >
      <span>{label}</span>
      <ArrowRight aria-hidden="true" className="size-3" />
    </Button>
  );
}

/**
 * `text`: plain `text` or a run of spans. Inside a notice card the text is quiet body copy, and
 * a text of navigation spans only is a row of navigation buttons.
 */
export function TextBlock({ block }: { block: PanelBlock }) {
  const { card } = use(PanelSectionContext);
  const spans = block.spans ?? [];
  if (card && spans.length > 0 && spans.every(isNavigationSpan)) {
    return (
      <div className="flex flex-wrap items-center gap-2" data-slot="panel-text-block">
        {spans.map((span, index) => (
          <PanelNavButton key={spanKey(span, index)} span={span} />
        ))}
      </div>
    );
  }
  return (
    <p className="m-0" data-slot="panel-text-block" title={block.hint}>
      {spans.length > 0 ? (
        <PanelSpanRun className={card ? "text-muted-foreground" : undefined} spans={spans} />
      ) : (
        <span
          className={cn(
            "text-small-body leading-relaxed",
            card ? "text-muted-foreground" : "text-fg"
          )}
        >
          {block.text}
        </span>
      )}
    </p>
  );
}
