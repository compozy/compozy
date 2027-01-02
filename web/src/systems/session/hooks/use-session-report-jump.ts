import { useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { sessionKeys } from "../lib/query-keys";
import { requestSessionFind } from "../lib/session-find-request";
import { reportPartData } from "../lib/session-report";
import type { SessionTranscriptData } from "../lib/session-transcript-query";

function reportSequence(data: SessionTranscriptData | undefined, reportId: string) {
  for (const page of data?.pages ?? []) {
    for (const entry of page.entries) {
      const parts: readonly unknown[] = entry.message.parts ?? [];
      if (parts.some(part => reportPartData(part)?.report_id === reportId)) {
        return entry.start_sequence;
      }
    }
  }
  return null;
}

/**
 * Moves the conversation to one of its reports. The list draws only the rows on screen, so the
 * loaded transcript gives the position and the conversation scrolls to it.
 */
export function useSessionReportJump(session: {
  workspaceId: string;
  sessionId: string;
  computerId: ComputerId;
}): (reportId: string) => void {
  const client = useQueryClient();
  const { workspaceId, sessionId, computerId } = session;
  return reportId => {
    const key = sessionKeys.forComputer(computerId).transcript(workspaceId, sessionId);
    const sequence = reportSequence(client.getQueryData<SessionTranscriptData>(key), reportId);
    if (sequence !== null) requestSessionFind({ sessionId, computerId }, { text: "", sequence });
  };
}
