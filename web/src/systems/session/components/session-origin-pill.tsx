import { ArrowRightLeft, GitFork } from "@compozy/ui/icons";

import { Button, cn, Pill, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { SessionOriginView } from "../lib/session-origin";

export interface SessionOriginPillProps {
  origin: SessionOriginView;
  /** Opens the source session; absent (or an unreadable source) renders plain text. */
  onOpenSource?: (sessionId: string) => void;
  /**
   * The session head form: a short `Forked` / `Continued` / `Switched` label.
   * Hover or keyboard focus shows the full origin in a tooltip.
   */
  compact?: boolean;
}

function originGlyph(origin: SessionOriginView) {
  return origin.kind === "fork" ? GitFork : ArrowRightLeft;
}

function originOpenAction(origin: SessionOriginView): string {
  return origin.replacement ? "Open earlier conversation" : "Open the source session";
}

function compactOriginLabel(origin: SessionOriginView): string {
  if (origin.replacement) return "Switched";
  return origin.kind === "fork" ? "Forked" : "Continued";
}

const COMPACT_CLASS =
  "inline-flex h-6.5 shrink-0 items-center gap-1.5 rounded-md px-2 text-eyebrow font-medium text-muted-foreground";

/**
 * The head form of the origin: the short label stays visible, and the tooltip
 * names the source. A readable source opens on select; otherwise the label is a
 * focusable text that still reads the full origin.
 */
function CompactSessionOriginPill({ origin, onOpenSource }: SessionOriginPillProps) {
  const Glyph = originGlyph(origin);
  const full = `${origin.verb} ${origin.pillSubject}`;
  const linked = origin.linkable && onOpenSource !== undefined;
  const shared = {
    "data-compact": "true",
    "data-kind": origin.kind,
    "data-link": linked ? "true" : "false",
    "data-testid": "session-origin-pill",
  };

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          linked ? (
            <Button
              {...shared}
              aria-label={`${full}. ${originOpenAction(origin)}`}
              className={cn(COMPACT_CLASS, "hover:text-fg")}
              onClick={() => onOpenSource(origin.parentSessionId)}
              size="sm"
              type="button"
              variant="quiet"
            />
          ) : (
            <span {...shared} aria-label={full} className={COMPACT_CLASS} tabIndex={0} />
          )
        }
      >
        <Glyph aria-hidden="true" className="size-3.5 shrink-0" />
        {compactOriginLabel(origin)}
      </TooltipTrigger>
      <TooltipContent role="tooltip" className="max-w-80 text-wrap wrap-anywhere" side="bottom">
        {full}
        {linked ? null : " · Source unavailable"}
      </TooltipContent>
    </Tooltip>
  );
}

/**
 * `Continued from {agent}` / `Forked from {title}` after the provider in the
 * status line. Information, not state: a neutral pill that keeps its verb when
 * the head narrows, truncating only the subject.
 */
export function SessionOriginPill({
  origin,
  onOpenSource,
  compact = false,
}: SessionOriginPillProps) {
  if (compact) {
    return <CompactSessionOriginPill onOpenSource={onOpenSource} origin={origin} />;
  }
  const Glyph = originGlyph(origin);
  const linked = origin.linkable && onOpenSource !== undefined;
  const content = (
    <>
      <Glyph aria-hidden="true" className="shrink-0 text-subtle" />
      <span className="shrink-0">{origin.verb}</span>{" "}
      <span className="min-w-0 max-w-[22ch] truncate text-fg">{origin.pillSubject}</span>
    </>
  );
  const shared = {
    "data-kind": origin.kind,
    "data-link": linked ? "true" : "false",
    "data-testid": "session-origin-pill",
    size: "xs" as const,
    className: cn("min-w-0 shrink overflow-hidden", linked && "cursor-pointer hover:text-fg"),
  };

  if (!linked) {
    return <Pill {...shared}>{content}</Pill>;
  }
  return (
    <Pill
      {...shared}
      aria-label={`${origin.verb} ${origin.pillSubject}. ${originOpenAction(origin)}`}
      render={<button type="button" onClick={() => onOpenSource(origin.parentSessionId)} />}
    >
      {content}
    </Pill>
  );
}
