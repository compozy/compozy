import { cn } from "@compozy/ui";
import { Link2, MessagesSquare } from "@compozy/ui/icons";
import { useRouter } from "@tanstack/react-router";

import { isSameOriginPath } from "../../lib/panel-format";
import type { PanelBlock, PanelSpan } from "../../types";
import { usePanelBlockHost } from "./panel-block-context";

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

/**
 * A run of v1 spans: `text`, `mention`, `cite`, `session`, `code` and same-origin `link`. Ids
 * read in mono; a link to any other origin never navigates.
 */
export function PanelSpanRun({ spans, className }: { spans: readonly PanelSpan[]; className?: string }) {
  const { onOpenSession } = usePanelBlockHost();
  return (
    <span
      className={cn("text-small-body leading-relaxed text-fg [overflow-wrap:anywhere]", className)}
    >
      {spans.map((span, index) => {
        const key = spanKey(span, index);
        const text = span.text ?? span.name ?? span.id ?? "";
        switch (span.type) {
          case "mention":
            return (
              <span className="font-medium text-fg-strong" key={key}>
                @{(span.name ?? text).replace(/^@/, "")}
              </span>
            );
          case "cite":
            return (
              <span className={cn(CHIP, "font-mono text-mono-id text-fg-strong")} key={key}>
                {text.startsWith("#") ? text : `#${span.ref ?? text}`}
              </span>
            );
          case "session": {
            const sessionId = span.id ?? span.ref ?? "";
            return (
              <button
                className="mx-0.5 inline-flex items-center gap-1 rounded-xs border border-line px-1.5 py-0.5 text-meta text-fg outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-ring disabled:cursor-default"
                disabled={!onOpenSession || sessionId === ""}
                key={key}
                onClick={() => onOpenSession?.(sessionId)}
                type="button"
              >
                <MessagesSquare aria-hidden="true" className="size-3 shrink-0 text-subtle" />
                <span>{span.text ?? span.name ?? sessionId}</span>
              </button>
            );
          }
          case "code":
            return (
              <code className={cn(CHIP, "font-mono text-mono-id text-fg")} key={key}>
                {text}
              </code>
            );
          case "link":
            return isSameOriginPath(span.url) ? (
              <PanelPathLink key={key} label={text || span.url} path={span.url} />
            ) : (
              <span key={key}>{text}</span>
            );
          default:
            return <span key={key}>{text}</span>;
        }
      })}
    </span>
  );
}

/** `text`: plain `text` or a run of spans. */
export function TextBlock({ block }: { block: PanelBlock }) {
  return (
    <p className="m-0" data-slot="panel-text-block">
      {block.spans && block.spans.length > 0 ? (
        <PanelSpanRun spans={block.spans} />
      ) : (
        <span className="text-small-body leading-relaxed text-fg">{block.text}</span>
      )}
    </p>
  );
}
