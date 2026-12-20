import { useAuiState } from "@assistant-ui/react";
import type { ReactNode } from "react";

import { useHiddenReportIds } from "../hooks/use-hidden-report-ids";
import type { SessionReportData } from "../types";
import {
  EMPTY_HIDDEN_REPORTS,
  SessionHiddenReportsContext,
} from "./session-hidden-reports-context-value";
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

function SessionHiddenReportsResolver({
  reports,
  messages,
  children,
}: {
  reports: readonly SessionReportData[];
  messages: readonly { role?: string; content?: unknown }[];
  children: ReactNode;
}) {
  const hiddenReportIds = useHiddenReportIds(reports, messages);
  return (
    <SessionHiddenReportsContext value={hiddenReportIds}>{children}</SessionHiddenReportsContext>
  );
}

/**
 * Resolves report IDs folded into an away digest with nothing left to draw, so
 * AssistantMessage omits their outer shell instead of leaving blank vertical
 * padding. Ordinary threads without report parts issue no queries.
 */
export function SessionHiddenReportsProvider({ children }: { children: ReactNode }) {
  const messages = useAuiState(state => state.thread.messages);
  const reports = collectThreadReports(messages);
  if (reports.length === 0) {
    return (
      <SessionHiddenReportsContext value={EMPTY_HIDDEN_REPORTS}>
        {children}
      </SessionHiddenReportsContext>
    );
  }
  return (
    <SessionHiddenReportsResolver reports={reports} messages={messages}>
      {children}
    </SessionHiddenReportsResolver>
  );
}
