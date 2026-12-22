import { useLocale } from "@compozy/i18n/react";
import { useSecondClock } from "@/hooks/use-second-clock";
import { lastSettledTurn } from "@/systems/session/lib/session-thread-status";
import { toTimelineParts } from "@/systems/session/lib/timeline-message-parts";
import { useSessionTranscriptThreadMessages } from "@/systems/session/hooks/use-session-transcript-thread-messages";
import { useSubagentRoster } from "@/systems/session/hooks/use-subagent-roster";
import {
  deriveWorkingStatus,
  runningTurnStart,
} from "@/systems/session/lib/session-working-status";
import {
  deriveSessionActivityView,
  describeTotalWork,
  type SessionActivityView,
} from "@/systems/session/lib/session-activity-view";
import { isAgentEventPayload } from "@/systems/session/lib/message-parts";
import { isRuntimeActivityEvent } from "@/systems/session/lib/runtime-activity-notice";
import type {
  AgentEventPayload,
  SessionGoalSnapshot,
  SessionPayload,
  SessionUsagePayload,
} from "@/systems/session/types";

export interface SessionContextActivitySource {
  session: SessionPayload;
  running: boolean;
  live: boolean;
  queued: number | undefined;
  goal: SessionGoalSnapshot | null;
}

export function useSessionContextActivity(
  session: SessionPayload,
  running: boolean,
  live: boolean,
  queued: number | undefined,
  goal: SessionGoalSnapshot | null,
  workTime?: SessionUsagePayload["work_time"]
): SessionActivityView {
  const locale = useLocale();

  const messages = useSessionTranscriptThreadMessages();
  const nowMs = useSecondClock(running && live);
  const lastTurn = running ? null : lastSettledTurn(messages, session, locale);
  // The same roster the status line counts from, so both read one agents-running number.
  const roster = useSubagentRoster(session.workspace_id ?? "", session.id);
  const status = deriveWorkingStatus(
    {
      session,
      running,
      thinking: false,
      lastTurn,
      nowMs,
      subagents: roster.rows,
    },
    locale
  );
  // The compiler caches this pure calculation by message identity, outside the leaf clock.
  const summary = activityTranscriptSummary(messages);
  return {
    ...deriveSessionActivityView(
      {
        status,
        lastTurn,
        ...summary,
        queued,
        goal,
        stopped: session.state === "stopped",
      },
      locale
    ),
    totalWork: describeTotalWork(
      workTime,
      session.activity?.turn_id,
      runningTurnStart(session, running),
      nowMs,
      locale
    ),
  };
}

type TranscriptMessages = ReturnType<typeof useSessionTranscriptThreadMessages>;

interface MessageActivitySummary {
  toolCount: number;
  thoughts: number;
  warning: AgentEventPayload | null;
}

// A delta replaces only the live message, so the settled messages keep their counts.
const messageSummaries = new WeakMap<TranscriptMessages[number], MessageActivitySummary>();

function messageActivitySummary(message: TranscriptMessages[number]): MessageActivitySummary {
  const known = messageSummaries.get(message);
  if (known) return known;
  const summary: MessageActivitySummary = { toolCount: 0, thoughts: 0, warning: null };
  for (const part of toTimelineParts(message)) {
    if (part.kind === "tool") summary.toolCount += 1;
    else if (part.kind === "reasoning") summary.thoughts += 1;
    else if (
      part.kind === "data" &&
      isAgentEventPayload(part.data) &&
      part.data.type === "runtime_warning" &&
      isRuntimeActivityEvent(part.data)
    ) {
      summary.warning = part.data;
    }
  }
  messageSummaries.set(message, summary);
  return summary;
}

function activityTranscriptSummary(messages: TranscriptMessages) {
  let toolCount = 0;
  let thoughts = 0;
  let latest: AgentEventPayload | null = null;
  for (const message of messages) {
    const summary = messageActivitySummary(message);
    toolCount += summary.toolCount;
    thoughts += summary.thoughts;
    latest = summary.warning ?? latest;
  }
  return {
    toolCount,
    thoughts,
    warning: latest ? latest.text || latest.runtime?.last_activity_detail : undefined,
  };
}
