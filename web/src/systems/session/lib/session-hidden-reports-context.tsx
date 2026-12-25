import type { SessionReportData } from "@compozy/client-core";
import { useAuiState } from "@assistant-ui/react";
import type { ReactNode } from "react";

import { useHiddenReportIds } from "../hooks/use-hidden-report-ids";
import { SessionHiddenReportsContext } from "./session-hidden-reports-context-value";
import { reportPartData } from "./session-report";

const NO_REPORTS: readonly SessionReportData[] = [];
// A stream delta replaces the live message only, so every other message keeps its reports.
const reportsByContent = new WeakMap<readonly unknown[], readonly SessionReportData[]>();

function contentReports(content: readonly unknown[]): readonly SessionReportData[] {
  const cached = reportsByContent.get(content);
  if (cached) return cached;
  const found = content.flatMap((part): SessionReportData[] => {
    const data = reportPartData(part);
    return data === null ? [] : [data];
  });
  const reports = found.length === 0 ? NO_REPORTS : found;
  reportsByContent.set(content, reports);
  return reports;
}

function collectThreadReports(
  messages: readonly { content?: unknown }[]
): readonly SessionReportData[] {
  const reports = messages.flatMap(message =>
    Array.isArray(message.content) ? contentReports(message.content) : NO_REPORTS
  );
  return reports.length === 0 ? NO_REPORTS : reports;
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
