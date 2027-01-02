import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";

import { subagentDisplay } from "./subagent-format";
import type { SubagentView } from "./types";

/** Ranked from the rows' own display, so a resumed child reads as working in both. */
function barSegment(subagent: SubagentView, locale: Locale) {
  const { glyph, settled, tone } = subagentDisplay(subagent, undefined, locale);
  if (tone === "destructive") return { rank: 2, tone: "bg-destructive" };
  if (glyph === "stopped") return { rank: 1, tone: "bg-fg/30" };
  if (settled) return { rank: 0, tone: "bg-success" };
  if (tone === "unconfirmed" || glyph === "queued") return { rank: 4, tone: "bg-fg/15" };
  return { rank: 3, tone: "app-motion-safe:animate-pulse bg-success/50" };
}

/**
 * One segment per subagent, filling like progress: finished, stopped, failed, working, then the queue.
 * It counts subagents, never steps: nothing reports how far along one subagent is.
 */
export function SubagentFleetBar({ subagents }: { subagents: readonly SubagentView[] }) {
  const locale = useLocale();

  const ordered = [...subagents].sort(
    (a, b) => barSegment(a, locale).rank - barSegment(b, locale).rank
  );
  return (
    <span aria-hidden="true" className="flex h-1 gap-0.5" data-slot="subagent-fleet-bar">
      {ordered.map(subagent => (
        <span
          key={subagent.id}
          className={cn("min-w-0 flex-1 rounded-full", barSegment(subagent, locale).tone)}
        />
      ))}
    </span>
  );
}
