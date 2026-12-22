import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, StateGlyph, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { Globe, Volume2 } from "@compozy/ui/icons";

import {
  sessionBrowserCount,
  sessionBrowserLines,
  sessionBrowserMark,
  sessionBrowserTabs,
  type SessionBrowserSummary,
} from "../lib/session-browser-summary";

export interface SessionBrowserButtonProps {
  summary: SessionBrowserSummary;
  /** The session Browser is on screen beside the session. */
  open: boolean;
  onToggle: () => void;
}

/** The session header's Browser button: a globe, the number of pages and one mark. */
export function SessionBrowserButton({ summary, open, onToggle }: SessionBrowserButtonProps) {
  const locale = useLocale();
  const { unavailable } = summary;
  const name = m.session_work_browser_name({}, { locale });
  const count = sessionBrowserCount(summary, locale);
  const tabs = sessionBrowserTabs(summary, locale);
  const lines = sessionBrowserLines(summary, locale);
  const mark = sessionBrowserMark(summary);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size={count || mark || unavailable ? "sm" : "icon-sm"}
            aria-label={[name, tabs, ...lines].filter(Boolean).join(", ")}
            aria-pressed={open}
            className={cn("shrink-0", unavailable && "text-muted-foreground")}
            onClick={onToggle}
          />
        }
      >
        <Globe aria-hidden="true" className="size-4" />
        {count ? <span className="text-micro tabular-nums">{count}</span> : null}
        {unavailable ? <span className="text-micro">–</span> : null}
        {mark === "attention" || mark === "running" ? (
          <StateGlyph aria-hidden="true" size="sm" state={mark} />
        ) : null}
        {mark === "sound" ? (
          <Volume2 aria-hidden="true" data-mark={mark} className="size-3.5" />
        ) : null}
      </TooltipTrigger>
      <TooltipContent side="bottom" className="block max-w-72 whitespace-normal">
        <p className="font-medium">{tabs ? `${name} · ${tabs}` : name}</p>
        {lines.map(line => (
          <p key={line} className="text-micro text-muted-foreground">
            {line}
          </p>
        ))}
      </TooltipContent>
    </Tooltip>
  );
}
