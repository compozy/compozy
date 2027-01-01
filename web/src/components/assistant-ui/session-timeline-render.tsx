import {
  isAgentEventPayload,
  isClarifyEventData,
  isCompactionItemData,
  isSessionReportData,
} from "@compozy/client-core";
import { isRestartEvent } from "@compozy/client-core/transcript";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { useAuiState } from "@assistant-ui/react";
import { Target } from "@compozy/ui/icons";
import { createContext, memo, use } from "react";
import type { ReactNode } from "react";
import { useSelector } from "@xstate/store-react";

import { Marker, MarkerMeta } from "@compozy/ui";
import { Link } from "@tanstack/react-router";
import { useWindowBindingSearch } from "@/systems/workspace";
import { useAssistantMessageTimeline } from "./hooks/use-assistant-message-timeline";
import { usePrefersReducedMotion } from "./hooks/use-prefers-reduced-motion";
import {
  notifyDisclosureToggled,
  useOptionalThreadScrollStore,
} from "./hooks/thread-scroll-context";
import {
  useOptionalSessionNavigationTarget,
  useRevealHold,
} from "./hooks/session-navigation-target-context";
import {
  TimelineRowContext,
  toggleTimelineExpansion,
  useTimelineRowContext,
} from "./hooks/use-timeline-row-context";
import { SessionAnswerText, SessionDataEventMarker } from "./session-message-parts";
import { SessionChangedFilesRowView } from "./session-changed-files-row";
import { SessionLiveToolRowView, SessionLiveToolSpace } from "./session-live-tool-row";
import { betweenGroupedCalls } from "./session-timeline-work";
import { SessionWorkEntries } from "./session-work-entry";
import { SessionToolGroupRow } from "./session-tool-group-row";
import { isCompozyPermissionData } from "./session-timeline-permissions";
import { toolComponentOf } from "./session-timeline-components";
import { rowContainsPart, rowsContainPart } from "./session-timeline-reveal";
import { SessionTurnFoldRowView } from "./session-turn-fold-row";
import { SessionSubagentRowView } from "./session-subagent-row";
import { SessionSentMessageRowView } from "./session-sent-message-row";
import {
  type SessionChangedFilesRow,
  type SessionComponentRow,
  type SessionDataRow,
  type SessionLiveToolRow,
  type SessionReasoningRow,
  type SessionRow,
  type SessionSubagentRow,
  type SessionTextRow,
  type SessionTurnFoldRow,
  type SessionWorkRow,
  deriveSessionRows,
  sessionRowEqual,
} from "./session-timeline.logic";
import {
  ClarificationDataPart,
  ComponentBlockRow,
  type GoalPromptMeta,
  PermissionDataPart,
  RuntimeActivityNotice,
  SessionCompactionItem,
  SessionOpenUIMessageContext,
  SessionReportPart,
  ThinkingBlock,
} from "@/systems/session";
import {
  AgentMessageMark,
  WithoutAgentMessages,
} from "@/systems/session/components/agent-messages/agent-message-mark";
import { SessionRestartRow } from "@/systems/session/components/session-restart-row";
import { TimelineMessageIdContext, resolveAgentMessageRow } from "./session-agent-message-parts";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import { DisclosureOwner } from "@/systems/session/contexts/disclosure-owner";
import { FilePathLinksContext } from "@/systems/session/lib/file-path-links-context";

// Rows inside a failed turn's open fold know their turn failed, so the failed
// call earns the danger glyph (ADR-009); everywhere else a failure is absorbed.
const TurnFailedContext = createContext(false);

// `data-part-index` names the projected part each row renders, so a find jump
// can land on the matched content rather than the message's top edge.
function SessionTextRowView({ row }: { row: SessionTextRow }) {
  return (
    <div
      className="session-answer contents"
      data-part-index={row.part.partIndex}
      data-part-indices={row.parts
        .map(part => part.partIndex)
        .filter(index => index !== undefined)
        .join(" ")}
    >
      <SessionAnswerText
        partId={row.part.id}
        text={row.part.text}
        streaming={row.part.state === "running"}
      />
    </div>
  );
}

function SessionReasoningRowView({ row }: { row: SessionReasoningRow }) {
  const hold = useRevealHold(
    row.id,
    reveal => reveal.partIndex !== null && rowContainsPart(row, reveal.partIndex)
  );
  return (
    <DisclosureOwner id={row.id}>
      <ThinkingBlock
        thinking={row.text}
        thinkingComplete={!row.streaming}
        partIndex={row.parts[0]?.partIndex}
        revealOpen={hold.held}
        onRevealRelease={hold.release}
      />
    </DisclosureOwner>
  );
}

function SessionDataRowView({ row }: { row: SessionDataRow }) {
  const messageId = use(TimelineMessageIdContext);
  const drawer = use(AgentMessagesDrawerContext);
  const agentMessages = use(AgentMessageIndexContext);
  const rowMark = resolveAgentMessageRow(drawer, agentMessages, messageId, row.id);
  if (rowMark?.kind === "mark") return <AgentMessageMark mark={rowMark.mark} />;
  if (rowMark?.kind === "hidden") return null;
  if (row.part.name === "data-compozy-event" && isClarifyEventData(row.part.data)) {
    return <ClarificationDataPart data={row.part.data} />;
  }
  if (row.part.name === "data-compozy-event" && isAgentEventPayload(row.part.data)) {
    if (isRestartEvent(row.part.data)) {
      const events = row.parts.flatMap(({ data }) => (isAgentEventPayload(data) ? [data] : []));
      return <SessionRestartRow events={events} />;
    }
    return <RuntimeActivityNotice event={row.part.data} count={row.count} />;
  }
  if (row.part.name === "data-compozy-permission" && isCompozyPermissionData(row.part.data)) {
    return <PermissionDataPart data={row.part.data} paired={row.pairedPermission} />;
  }
  if (row.part.name === "data-compozy-compaction" && isCompactionItemData(row.part.data)) {
    return <SessionCompactionItem item={row.part.data} />;
  }
  if (row.part.name === "data-compozy-report" && isSessionReportData(row.part.data)) {
    return <SessionReportPart data={row.part.data} />;
  }

  return <SessionDataEventMarker name={row.part.name} />;
}

/** A card with no tool row above it: standalone (S2) or below a collapsed line (D1). */
function SessionComponentRowView({ row }: { row: SessionComponentRow }) {
  const component = toolComponentOf(row.part);
  if (!component) return null;
  return (
    <div className="min-w-0" data-part-index={row.part.partIndex}>
      <ComponentBlockRow part={component} {...(row.toolName ? { toolName: row.toolName } : {})} />
    </div>
  );
}

/** Open mixed work for its exact search match while retaining the reader's disclosure state. */
function SessionWorkRowView({ row }: { row: SessionWorkRow }) {
  const store = useTimelineRowContext();
  const scrollStore = useOptionalThreadScrollStore();
  const turnFailed = use(TurnFailedContext);
  const hold = useRevealHold(
    row.id,
    reveal => reveal.partIndex !== null && rowContainsPart(row, reveal.partIndex)
  );
  if (row.summary) {
    return (
      <SessionToolGroupRow
        row={hold.held && !row.expanded ? { ...row, expanded: true } : row}
        turnFailed={turnFailed}
        onToggle={() => {
          notifyDisclosureToggled(scrollStore);
          if (hold.held) {
            hold.release();
            if (row.expanded) toggleTimelineExpansion(store, "work-group", row.groupId);
            return;
          }
          toggleTimelineExpansion(store, "work-group", row.groupId);
        }}
      />
    );
  }
  return (
    <div data-testid="work-row" className="flex min-w-0 flex-col gap-transcript-inline-gap">
      <SessionWorkEntries row={row} turnFailed={turnFailed} />
    </div>
  );
}

/** Connects live tool rows to the thread's expansion and find-reveal state. */
function SessionLiveToolRowContent({ row }: { row: SessionLiveToolRow }) {
  const navigation = useOptionalSessionNavigationTarget();
  const store = useTimelineRowContext();
  const scrollStore = useOptionalThreadScrollStore();
  const reducedMotion = usePrefersReducedMotion();
  const hold = useRevealHold(
    row.id,
    reveal => reveal.partIndex !== null && rowContainsPart(row, reveal.partIndex)
  );
  return (
    <SessionLiveToolRowView
      row={hold.held && !row.expanded ? { ...row, expanded: true } : row}
      reducedMotion={reducedMotion}
      reveal={hold.held ? navigation?.reveal : null}
      onToggle={() => {
        notifyDisclosureToggled(scrollStore);
        if (hold.held) {
          hold.release();
          if (row.expanded) toggleTimelineExpansion(store, "work-group", row.id);
          return;
        }
        toggleTimelineExpansion(store, "work-group", row.id);
      }}
    />
  );
}

function SessionChangedFilesRowContent({ row }: { row: SessionChangedFilesRow }) {
  const store = useTimelineRowContext();
  const scrollStore = useOptionalThreadScrollStore();
  const openChange = use(FilePathLinksContext)?.openChange ?? null;
  return (
    <SessionChangedFilesRowView
      row={row}
      {...(openChange ? { onOpenFile: openChange } : {})}
      onToggle={() => {
        notifyDisclosureToggled(scrollStore);
        toggleTimelineExpansion(store, "changed-files", row.id);
      }}
    />
  );
}

// Provider-native inner work renders inside its card with the same row views
// (S8); the parent flow never holds it. Group expansion lives with the
// message's other disclosures, keyed `subagent-group:<first id>`.
function SessionSubagentRowContent({ row }: { row: SessionSubagentRow }) {
  const locale = useLocale();

  const store = useTimelineRowContext();
  const scrollStore = useOptionalThreadScrollStore();
  return (
    <SessionSubagentRowView
      row={row}
      renderNested={subagentId => {
        const inner = row.nested.get(subagentId);
        return inner ? (
          <WithoutAgentMessages>
            {renderTimelineRows(deriveSessionRows(inner, undefined, locale))}
          </WithoutAgentMessages>
        ) : null;
      }}
      onGroupOpenChange={() => {
        notifyDisclosureToggled(scrollStore);
        toggleTimelineExpansion(store, "work-group", row.id);
      }}
    />
  );
}

// A find jump opens the fold the matched part sits behind ("opened for a
// match"): the exact part when the daemon located it, the whole turn when an
// older daemon named only the turn. The reader closes it by hand with one
// click, which also releases the jump's hold. While closed, the fold says how
// many matches the daemon found inside it.
function SessionTurnFoldRowContent({ row }: { row: SessionTurnFoldRow }) {
  const locale = useLocale();

  const store = useTimelineRowContext();
  const scrollStore = useOptionalThreadScrollStore();
  const navigation = useOptionalSessionNavigationTarget();
  const turnId = row.turnId ?? row.id;
  const expandedByReader = useSelector(store, state => state.context.expandedTurns.has(turnId));
  const hold = useRevealHold(
    row.id,
    reveal =>
      reveal.turnId === turnId &&
      (reveal.subagentId
        ? row.rows.some(
            nested => nested.kind === "subagents" && nested.subagentIds.includes(reveal.subagentId!)
          )
        : reveal.partIndex === null || rowsContainPart(row.rows, reveal.partIndex))
  );
  const openedForMatch = hold.held;
  const expanded = expandedByReader || openedForMatch;
  const matchesInside = navigation?.foldMatchCounts.get(turnId) ?? 0;
  const note = openedForMatch
    ? navigation?.reveal?.subagentId
      ? m.web_chat_opened_for_subagent_activity({}, { locale })
      : m.web_chat_opened_for_a_match({}, { locale })
    : !expanded && matchesInside > 0
      ? (matchesInside === 1 ? m.web_chat_matches_one : m.web_chat_matches_many)(
          { count: matchesInside.toLocaleString(locale) },
          { locale }
        )
      : null;
  return (
    <TurnFailedContext.Provider value={row.cause === "failed"}>
      <SessionTurnFoldRowView
        row={row}
        expanded={expanded}
        note={note}
        onToggle={() => {
          notifyDisclosureToggled(scrollStore);
          if (openedForMatch) {
            hold.release();
            if (expandedByReader) toggleTimelineExpansion(store, "turn", turnId);
            return;
          }
          toggleTimelineExpansion(store, "turn", turnId);
        }}
      >
        {renderTimelineRows(
          row.rows.map(nested => (nested.kind === "work" ? { ...nested, summary: null } : nested))
        )}
      </SessionTurnFoldRowView>
    </TurnFailedContext.Provider>
  );
}

// Semantic row equality keeps settled subtrees out of streaming updates without
// storing a second derived row list. Interactive variants select their expansion
// state from the stable store handle in `TimelineRowContext`.
const TimelineRowContent = memo(
  function TimelineRowContent({ row }: { row: SessionRow }) {
    switch (row.kind) {
      case "text":
        return <SessionTextRowView row={row} />;
      case "reasoning":
        return <SessionReasoningRowView row={row} />;
      case "data":
        return <SessionDataRowView row={row} />;
      case "working":
        // The one live status line lives under the scroller (SessionThinkingRow);
        // the working part only keeps the live turn from folding.
        return null;
      case "work":
        return <SessionWorkRowView row={row} />;
      case "live-tool":
        return <SessionLiveToolRowContent row={row} />;
      case "changed-files":
        return <SessionChangedFilesRowContent row={row} />;
      case "turn-fold":
        return <SessionTurnFoldRowContent row={row} />;
      case "subagents":
        return <SessionSubagentRowContent row={row} />;
      case "session-message":
        return (
          <DisclosureOwner id={row.id}>
            <SessionSentMessageRowView row={row} />
          </DisclosureOwner>
        );
      case "component":
        return <SessionComponentRowView row={row} />;
    }
  },
  (previous, next) => sessionRowEqual(previous.row, next.row)
);

/**
 * Referentially stable renderer: no closure deps, so re-deriving the row list
 * never re-creates the mapping function. Row identity carries the change signal.
 */
function renderTimelineRows(rows: readonly SessionRow[]): ReactNode {
  return rows.map(row => <TimelineRowContent key={row.id} row={row} />);
}

const GOAL_PROMPT_LABELS = (locale: Locale): Record<GoalPromptMeta["kind"], string> => ({
  get "goal-work"() {
    return m.web_chat_working_on_goal({}, { locale });
  },
  get "goal-continuation"() {
    return m.web_chat_working_on_goal({}, { locale });
  },
  get "goal-compaction"() {
    return m.web_chat_tidying_up_goal_notes({}, { locale });
  },
});

// `.marker--goal` — the goal prompt as one quiet marker line: a plain step
// fact, the run link in `--info`. Node and generation stay on data attributes.
function GoalPromptNotice({ goal }: { goal: GoalPromptMeta }) {
  const locale = useLocale();

  // The Goal run lives with its session: a bound session window opens it bound the same way.
  const bindingSearch = useWindowBindingSearch();
  return (
    <Marker
      data-testid="goal-prompt-meta"
      data-goal-kind={goal.kind}
      data-goal-node={goal.node_id}
      data-goal-generation={goal.generation}
      tone="info"
      icon={<Target />}
    >
      <b>{GOAL_PROMPT_LABELS(locale)[goal.kind]}</b>{" "}
      {goal.turn === null ? null : (
        <>
          <MarkerMeta>
            {m.web_chat_step({}, { locale })}
            {goal.turn}
          </MarkerMeta>{" "}
        </>
      )}
      <Link
        className="text-info transition-colors hover:underline hover:underline-offset-2"
        params={{ runId: goal.run_id }}
        search={bindingSearch}
        to="/loop-runs/$runId"
      >
        {m.web_chat_open_run({}, { locale })}
      </Link>
    </Marker>
  );
}

export function AssistantMessageTimeline({
  queueTraceCount = null,
}: {
  queueTraceCount?: number | null;
}) {
  const { goal, openUI, rows, timelineStore } = useAssistantMessageTimeline();
  const messageId = useAuiState(state => state.message.id);
  const isLast = useAuiState(state => state.message.isLast);

  return (
    <TimelineMessageIdContext value={messageId}>
      <TimelineRowContext.Provider value={timelineStore}>
        <SessionOpenUIMessageContext value={openUI}>
          {goal ? <GoalPromptNotice goal={goal} /> : null}
          {renderTimelineRows(
            queueTraceCount === null
              ? rows
              : rows.map(row => (row.kind === "data" ? { ...row, count: queueTraceCount } : row))
          )}
          {isLast && betweenGroupedCalls(rows) ? <SessionLiveToolSpace /> : null}
        </SessionOpenUIMessageContext>
      </TimelineRowContext.Provider>
    </TimelineMessageIdContext>
  );
}

export function SessionTimelineRows({ rows }: { rows: readonly SessionRow[] }) {
  return <WithoutAgentMessages>{renderTimelineRows(rows)}</WithoutAgentMessages>;
}
