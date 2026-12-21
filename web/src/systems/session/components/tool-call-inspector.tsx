import { readTerminalEnvelope } from "../lib/session-terminal-tools";
import { ResultList } from "./tool-renderers/structured-tool-content";
import { useState, type ReactNode } from "react";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/transcript_cards";
import * as tools from "@compozy/i18n/messages/transcript_tools";
import { Eyebrow, TranscriptDisclosure } from "@compozy/ui";
import { Braces } from "@compozy/ui/icons";
import type { UIMessage } from "../types";
import type { SessionTimelineDataPart } from "../lib/session-timeline-parts";
import type { SessionToolBodyField } from "../lib/tool-matched-field";
import type { MessagingToolSummary } from "../lib/messaging-tool";
import { isAgentEventPayload } from "../lib/message-parts";
import { PermissionDataPart } from "./permission-data-part";
import { MessagingContent } from "./tool-renderers/messaging-content";

import { DetailPayload } from "./tool-renderers/detail-payload";

import { ExpandedToolContent } from "./tool-renderers/expanded-tool-content";
import { MatchedToolFieldContent } from "./tool-renderers/matched-field-content";
import { ToolResultArtifact } from "./tool-result-artifact";

export type InspectorPermissions = readonly SessionTimelineDataPart[];

export function InspectorFrame({
  children,
  permissions,
  payload,
}: {
  children: ReactNode;
  permissions?: InspectorPermissions;
  payload: string;
}) {
  const locale = useLocale();
  const [raw, setRaw] = useState(false);
  const permission = tools.transcript_tools_permission({}, { locale });
  return (
    <div
      data-testid="tool-call-inspector"
      className="flex min-w-0 flex-col gap-2 text-small-body text-muted-foreground select-text"
    >
      {raw ? (
        <DetailPayload text={payload} downloadName="tool-call.json" defaultExpanded />
      ) : (
        children
      )}
      {permissions?.length ? (
        <section aria-label={permission} data-testid="tool-call-permission">
          <Eyebrow>{permission}</Eyebrow>
          {permissions.map(({ id, data, partIndex }) =>
            isAgentEventPayload(data) && typeof data.request_id === "string" ? (
              <div key={id} data-part-index={partIndex}>
                <PermissionDataPart
                  paired
                  data={{
                    ...data,
                    request_id: data.request_id,
                    raw:
                      typeof data.raw === "object" && data.raw !== null
                        ? { ...data.raw }
                        : undefined,
                  }}
                />
              </div>
            ) : null
          )}
        </section>
      ) : null}
      <TranscriptDisclosure
        data-testid="tool-call-raw-toggle"
        expanded={raw}
        onToggle={() => setRaw(!raw)}
        label={
          raw
            ? tools.transcript_tools_formatted_view({}, { locale })
            : tools.transcript_tools_raw_payload({}, { locale })
        }
        icon={<Braces aria-hidden="true" className="size-3.5" />}
        className="border-t border-line-soft pt-1 text-transcript-meta text-subtle"
      />
    </div>
  );
}
/** The expanded body: the original title, the matched field in full, then the tool's own display. */
export function ToolCallInspector({
  permissions,
  message,
  titleDetail,
  messaging,
  payload,
  matchedField,
  showArtifactResult,
}: {
  permissions?: InspectorPermissions;
  message: UIMessage;
  titleDetail?: string;
  messaging: MessagingToolSummary | null;
  payload: string;
  matchedField: SessionToolBodyField | null;
  showArtifactResult: boolean;
}) {
  const locale = useLocale();

  const steps = messaging ? readTerminalEnvelope(message.toolResult?.rawOutput).steps : undefined;
  return (
    <InspectorFrame permissions={permissions} payload={payload}>
      {titleDetail ? (
        <DetailPayload
          aria-label={m.transcript_cards_tool_title({}, { locale })}
          text={titleDetail}
          defaultExpanded
          downloadName="tool-title.txt"
        />
      ) : null}
      {matchedField ? <MatchedToolFieldContent message={message} field={matchedField} /> : null}
      {showArtifactResult && message.toolResult ? (
        <ToolResultArtifact result={message.toolResult} />
      ) : messaging ? (
        <>
          {Array.isArray(steps) ? <ResultList items={steps} steps /> : null}
          <MessagingContent summary={messaging} payload={payload} />
        </>
      ) : (
        <ExpandedToolContent message={message} />
      )}
    </InspectorFrame>
  );
}
