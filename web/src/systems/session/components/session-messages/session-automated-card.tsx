import type { ReactNode } from "react";
import { Puzzle } from "@compozy/ui/icons";

import { SessionMessageFrame } from "./session-message-frame";

/** A notice and its earlier receipt share attribution, layout and long-text disclosure. */
export function SessionAutomatedCard({
  source,
  receipt,
  timestampMs = null,
  footer,
  children,
}: {
  source: string | null;
  receipt?: "Pending" | "Superseded" | "Interrupted";
  timestampMs?: number | null;
  footer?: ReactNode;
  children: ReactNode;
}) {
  const label = source ? `Automated message from ${source}` : "Automated message";
  return (
    <SessionMessageFrame
      aria-label={label}
      data-testid="session-automated-message"
      avatar={
        <span className="grid size-6 place-items-center rounded-full border border-line bg-surface-2 text-muted-foreground">
          <Puzzle aria-hidden="true" className="size-3.5" />
        </span>
      }
      header={
        <>
          {source ? (
            <span
              className="min-w-0 truncate text-transcript-meta font-medium text-fg-strong"
              title={source}
            >
              {source}
            </span>
          ) : null}
          <span className="shrink-0 text-transcript-caption text-subtle">Automated message</span>
          {receipt ? <span className="text-transcript-caption text-subtle">{receipt}</span> : null}
        </>
      }
      timestampMs={timestampMs}
      subdued={receipt === "Superseded"}
      footer={footer}
    >
      {children}
    </SessionMessageFrame>
  );
}
