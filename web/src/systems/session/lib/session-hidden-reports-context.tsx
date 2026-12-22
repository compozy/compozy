import type { SessionReportData } from "@compozy/client-core";
import { useAuiState } from "@assistant-ui/react";
import type { ReactNode } from "react";

import { useHiddenReportIds } from "../hooks/use-hidden-report-ids";
import { SessionHiddenReportsContext } from "./session-hidden-reports-context-value";
import { reportPartData } from "./session-report";

function collectThreadReports(messages: readonly { content?: unknown }[]): SessionReportData[] {
  const reports: SessionReportData[] = [];
  for (const message of messages) {
    if (!Array.isArray(message.content)) continue;
    for (const part of message.content) {
      const data = reportPartData(part);
      if (data !== null) reports.push(data);
    }
  }
  return reports;
}

/**
 * Resolves report IDs folded into an away digest with nothing left to draw, so
 * AssistantMessage omits their outer shell instead of leaving blank vertical
 * padding. Keeps the child tree at a stable position so arriving reports do not
 * remount open transcript groups, and disables instance queries until a report
 * is present.
 */
export function SessionHiddenReportsProvider({ children }: { children: ReactNode }) {
  const messages = useAuiState(state => state.thread.messages);
  const reports = collectThreadReports(messages);
  const hiddenReportIds = useHiddenReportIds(reports, messages);
  return (
    <SessionHiddenReportsContext value={hiddenReportIds}>{children}</SessionHiddenReportsContext>
  );
}
