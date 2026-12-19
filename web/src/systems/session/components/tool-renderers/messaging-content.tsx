import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { Disclosure } from "@compozy/ui";

import type { MessagingToolSummary } from "../../lib/messaging-tool";
import { DetailPayload } from "./detail-payload";

/** Keep provider fields available without repeating an entire nested MCP response in the row. */
export function MessagingContent({
  summary,
  payload,
}: {
  summary: MessagingToolSummary;
  payload: string;
}) {
  const locale = useLocale();

  return (
    <div className="flex min-h-0 min-w-0 flex-col gap-1 overflow-y-auto text-transcript-meta">
      {summary.subject ? (
        <div className="whitespace-pre-wrap text-fg-2 [overflow-wrap:anywhere]">
          {summary.subject}
        </div>
      ) : null}
      {summary.detail && summary.detail !== summary.subject ? (
        <div className="whitespace-pre-wrap text-muted-foreground [overflow-wrap:anywhere]">
          {summary.detail}
        </div>
      ) : null}
      <Disclosure label={m.transcript_cards_tool_details({}, { locale })} className="shrink-0">
        <DetailPayload
          aria-label={m.transcript_cards_tool_details({}, { locale })}
          downloadName="tool-details.json"
          text={payload}
        />
      </Disclosure>
    </div>
  );
}
