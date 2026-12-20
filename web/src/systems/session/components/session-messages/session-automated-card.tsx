import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

  const label = source
    ? m.transcript_messages_automated_message_from_source({ source }, { locale })
    : m.transcript_messages_automated_message({}, { locale });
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
          <span className="shrink-0 text-transcript-caption text-subtle">
            {m.transcript_messages_automated_message({}, { locale })}
          </span>
          {receipt ? (
            <span className="text-transcript-caption text-subtle">
              {receipt === "Superseded"
                ? m.transcript_messages_superseded({}, { locale })
                : receipt === "Pending"
                  ? m.transcript_messages_pending({}, { locale })
                  : m.transcript_messages_interrupted({}, { locale })}
            </span>
          ) : null}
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
