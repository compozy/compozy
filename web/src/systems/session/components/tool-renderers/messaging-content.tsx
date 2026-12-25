import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { Disclosure } from "@compozy/ui";

import { useDisclosureChoice } from "../../hooks/use-disclosure-choice";
import type { MessagingToolSummary } from "../../lib/messaging-tool";
import { DetailPayload } from "./detail-payload";

/** Mounted by the open disclosure, so a closed one builds no payload. */
function MessagingPayload({ readPayload }: { readPayload: () => string }) {
  const locale = useLocale();
  return (
    <DetailPayload
      aria-label={m.transcript_cards_tool_details({}, { locale })}
      downloadName="tool-details.json"
      text={readPayload()}
    />
  );
}

/** Keep provider fields available without repeating an entire nested MCP response in the row. */
export function MessagingContent({
  summary,
  readPayload,
}: {
  summary: MessagingToolSummary;
  readPayload: () => string;
}) {
  const locale = useLocale();
  const [detailsOpen, setDetailsOpen] = useDisclosureChoice("details");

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
      <Disclosure
        label={m.transcript_cards_tool_details({}, { locale })}
        open={detailsOpen === true}
        onOpenChange={setDetailsOpen}
        className="shrink-0"
      >
        <MessagingPayload readPayload={readPayload} />
      </Disclosure>
    </div>
  );
}
