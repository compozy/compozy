import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, Progress, cn } from "@compozy/ui";
import type { BrowserLoadStage } from "../hooks/use-browser-load-stage";
import { AbovePage } from "./desktop-layers";

const reach: Record<Exclude<BrowserLoadStage, "hidden">, string> = {
  start: "[&_[data-slot=progress-indicator]]:scale-x-30",
  middle: "[&_[data-slot=progress-indicator]]:scale-x-60",
  late: "[&_[data-slot=progress-indicator]]:scale-x-80",
  stalled: "[&_[data-slot=progress-indicator]]:scale-x-90",
  done: "[&_[data-slot=progress-indicator]]:scale-x-100",
};

/** The bar at the top edge of the page. It covers the page and takes no space from it. */
export function BrowserLoadProgress({ stage }: { stage: BrowserLoadStage }) {
  const locale = useLocale();
  if (stage === "hidden") return null;
  return (
    <div className="relative z-10 -mb-0.5 h-0.5 shrink-0">
      <AbovePage>
        <Progress
          aria-label={m.browser_loading_page({}, { locale })}
          value={null}
          className={cn(
            "[&_[data-slot=progress-track]]:h-0.5",
            "[&_[data-slot=progress-indicator]]:w-full [&_[data-slot=progress-indicator]]:origin-left",
            "[&_[data-slot=progress-indicator]]:starting:scale-x-0",
            "app-motion-safe:[&_[data-slot=progress-indicator]]:transition-transform",
            reach[stage]
          )}
        />
      </AbovePage>
    </div>
  );
}

export interface BrowserLoadStatusProps {
  stage: BrowserLoadStage;
  host?: string;
  /** Absent when this viewer cannot stop the load. */
  onStop?: () => void;
}

/** Tells the operator that a load is slow. The region stays mounted, so a reader hears the change. */
export function BrowserLoadStatus({ stage, host, onStop }: BrowserLoadStatusProps) {
  const locale = useLocale();
  const stalled = stage === "stalled";
  const text = !stalled
    ? ""
    : host
      ? m.browser_still_loading_host({ host }, { locale })
      : m.browser_still_loading_this_page({}, { locale });
  return (
    <>
      <span role="status" className="sr-only">
        {text}
      </span>
      {stalled && (
        <span
          aria-hidden="true"
          className="hidden max-w-48 shrink-0 truncate px-1 text-small-body text-muted-foreground @2xl/browser-bar:block"
        >
          {text}
        </span>
      )}
      {stalled && onStop && (
        <Button size="sm" variant="secondary" className="shrink-0" onClick={onStop}>
          {m.browser_stop({}, { locale })}
        </Button>
      )}
    </>
  );
}
