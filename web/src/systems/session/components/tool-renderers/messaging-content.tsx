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
      <Disclosure label="Tool details" className="shrink-0">
        <DetailPayload aria-label="Tool details" downloadName="tool-details.json" text={payload} />
      </Disclosure>
    </div>
  );
}
