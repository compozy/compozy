/**
 * A check-in's proposals and its activity. A pick goes through the daemon, which queues it into
 * the main session; the report's live state (picks, auto-accept, tool calls) comes from the
 * instance's projected report read, and older reports read their pick from the chat.
 */
import { useAuiState } from "@assistant-ui/react";
import { use } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";
import {
  ReportToolCalls,
  checkInSourceRefTitle,
  proposalDispositionFailure,
  proposalPickFailure,
  useHeartbeatSourceCatalog,
  useProposalDispositions,
  useProposalPick,
  type AgentInstancePayload,
  type AgentInstanceProposalDisposition,
} from "@/systems/agent";

import { countWord, reportClock } from "../../../lib/session-away";
import { SessionReportSendContext } from "../../../lib/session-report-send";
import {
  activeProposalDisposition,
  pickedProposal,
  reportPayload,
  type ReportPick,
  type ReportProposal,
} from "../../../lib/session-report";
import type { ReportAgent } from "../../../lib/session-report-identity";
import type { SessionReportData } from "../../../types";
import { ReportEventSourceLine, ReportItemSourcesLine } from "./report-event-source";
import { Notice, ShoulderTap, type ProposalChoice } from "./report-entry";

const MAYBE_NOT_PICKED = (label: string) =>
  `This may not have reached ${label}. If you picked one earlier, check its reply first.`;

/** Why an action-tagged proposal still waits for you. */
const WAITING_NOTE: Record<string, string> = {
  inactive: "The agent was paused",
  no_main: "The agent has no main session",
  limit: "Daily auto-accept limit reached",
  queue_full: "The agent is busy; pick it when ready",
  unapproved: "Waiting for your approval of check-in changes",
};

function proposalChoice(
  proposal: ReportProposal,
  index: number,
  picks: readonly ReportPick[],
  dispositions: readonly AgentInstanceProposalDisposition[]
) {
  const auto =
    picks.some(pick => pick.index === index && pick.actor === "auto_accept") ||
    proposal.autoAcceptStatus === "picked";
  const choice: ProposalChoice = { title: proposal.title, body: proposal.body };
  if (auto) {
    return { ...choice, autoAccepted: { action: proposal.action?.title ?? proposal.title } };
  }
  const disposition = activeProposalDisposition(dispositions, index);
  const note = WAITING_NOTE[proposal.autoAcceptStatus ?? ""];
  return {
    ...choice,
    ...(note ? { note } : {}),
    ...(disposition ? { disposition } : {}),
  };
}

/** Where a proposal came from: the event behind it, or the check-in source items it cites. */
function ProposalSource({
  data,
  instance,
}: {
  data: SessionReportData;
  instance: AgentInstancePayload | undefined;
}) {
  const computerId = useCurrentComputerId();
  const { source, itemSources } = reportPayload(data);
  const catalog = useHeartbeatSourceCatalog(
    instance?.agent_name ?? "",
    instance?.workspace_id || null,
    instance?.profile_name || "default",
    itemSources.length > 0,
    computerId
  );
  if (itemSources.length > 0) {
    return (
      <ReportItemSourcesLine
        sources={itemSources}
        titleOf={group => checkInSourceRefTitle(group.sourceRef, group.sourceId, catalog)}
      />
    );
  }
  return source ? <ReportEventSourceLine source={source} /> : null;
}

function ask(count: number, allDone: boolean) {
  if (allDone) {
    return count > 1
      ? `I found ${countWord(count).toLowerCase()} things worth doing and started on them.`
      : "I found something worth doing and started on it.";
  }
  return count > 1
    ? `I found ${countWord(count).toLowerCase()} things worth doing. Which one first?`
    : "I found something worth doing. Should I?";
}

function ProposalFailure({ failure }: { failure: ReturnType<typeof proposalPickFailure> }) {
  return (
    <>
      {failure.words}
      {failure.code ? <span className="text-subtle"> ({failure.code})</span> : null}
    </>
  );
}

type ProposalPick = ReturnType<typeof useProposalPick>;
type ProposalDispositions = ReturnType<typeof useProposalDispositions>;

/** This report's own pick on this computer: its pending index, its success title, or its failure. */
function reportPickState(
  pick: ProposalPick,
  computerId: ComputerId,
  reportId: string,
  proposals: readonly ReportProposal[]
) {
  const variables = pick.variables;
  if (variables?.computerId !== computerId || variables.reportId !== reportId) {
    return { picking: undefined, justPicked: undefined, failure: null };
  }
  return {
    picking: pick.isPending ? variables.proposal : undefined,
    // A pick that just went through holds until the reread shows it.
    justPicked: pick.isSuccess ? proposals[variables.proposal]?.title : undefined,
    failure: pick.isError ? proposalPickFailure(pick.error) : null,
  };
}

function reportDispositionState(
  dispositions: ProposalDispositions,
  computerId: ComputerId,
  reportId: string
) {
  for (const mutation of [dispositions.dismiss, dispositions.snooze, dispositions.unsnooze]) {
    const vars = mutation.variables;
    if (vars?.computerId !== computerId || vars.reportId !== reportId) continue;
    if (mutation.isPending) return { disposing: vars.proposal, failure: null };
    if (mutation.isError) {
      return { disposing: undefined, failure: proposalDispositionFailure(mutation.error) };
    }
  }
  return { disposing: undefined, failure: null };
}

function proposalFootnote(unsure: boolean, allDone: boolean, label: string) {
  if (unsure) return MAYBE_NOT_PICKED(label);
  if (allDone)
    return "Auto-accepted actions run in the agent's main session with its own permissions.";
  return undefined;
}

function buildProposalActionCallbacks({
  live,
  picksTracked,
  instance,
  computerId,
  reportId,
  pick,
  dispositions,
}: {
  live: boolean;
  picksTracked: boolean;
  instance: AgentInstancePayload | undefined;
  computerId: ComputerId;
  reportId: string;
  pick: ReturnType<typeof useProposalPick>;
  dispositions: ProposalDispositions;
}) {
  if (!live || !instance) {
    return {
      onChoose: undefined,
      onDismiss: undefined,
      onSnooze: undefined,
      onUnsnooze: undefined,
    };
  }
  const onChoose = (_choice: unknown, index: number) =>
    pick.mutate({ computerId, instance, reportId, proposal: index });
  if (!picksTracked) {
    return { onChoose, onDismiss: undefined, onSnooze: undefined, onUnsnooze: undefined };
  }
  return {
    onChoose,
    onDismiss: (index: number) =>
      dispositions.dismiss.mutate({ computerId, instance, reportId, proposal: index }),
    onSnooze: (index: number, until: string) =>
      dispositions.snooze.mutate({ computerId, instance, reportId, proposal: index, until }),
    onUnsnooze: (index: number) =>
      dispositions.unsnooze.mutate({ computerId, instance, reportId, proposal: index }),
  };
}

export function ProposalReport({
  agent,
  data,
  instance,
  unsure,
}: {
  agent: ReportAgent;
  data: SessionReportData;
  instance: AgentInstancePayload | undefined;
  unsure: boolean;
}) {
  // A transcript that cannot send offers no pick.
  const live = use(SessionReportSendContext) !== null;
  const payload = reportPayload(data);
  const { proposals, picks, picksTracked } = payload;
  const inferred = useAuiState(state =>
    picksTracked ? undefined : pickedProposal(state.thread.messages, proposals, data.created_at)
  );
  const computerId = useCurrentComputerId();
  const pick = useProposalPick();
  const dispositions = useProposalDispositions();
  const {
    picking,
    justPicked,
    failure: pickFailure,
  } = reportPickState(pick, computerId, data.report_id, proposals);
  const { disposing, failure: dispositionFailure } = reportDispositionState(
    dispositions,
    computerId,
    data.report_id
  );
  const failure = pickFailure ?? dispositionFailure;
  const operatorPick = picks.find(item => item.actor === "operator");
  const chosen = operatorPick ? proposals[operatorPick.index]?.title : (justPicked ?? inferred);
  const choices = proposals.map((proposal, index) =>
    proposalChoice(proposal, index, picks, payload.dispositions)
  );
  const allDone = choices.length > 0 && choices.every(choice => choice.autoAccepted);
  const callbacks = buildProposalActionCallbacks({
    live,
    picksTracked,
    instance,
    computerId,
    reportId: data.report_id,
    pick,
    dispositions,
  });
  return (
    <ShoulderTap
      agent={agent}
      ask={ask(proposals.length, allDone)}
      choices={choices}
      chosen={chosen}
      disposing={disposing}
      error={failure ? <ProposalFailure failure={failure} /> : undefined}
      footer={
        <ReportToolCalls
          instance={instance}
          occurrence={payload.occurrenceId}
          readEvidence={payload.readEvidence}
          readStatus={payload.readStatus}
          summary={payload.toolCalls}
          unsatisfiedReads={payload.unsatisfiedReads}
        />
      }
      footnote={proposalFootnote(unsure, allDone, agent.label)}
      onChoose={callbacks.onChoose}
      onDismiss={callbacks.onDismiss}
      onSnooze={callbacks.onSnooze}
      onUnsnooze={callbacks.onUnsnooze}
      picking={picking}
      source={
        payload.source || payload.itemSources.length > 0 ? (
          <ProposalSource data={data} instance={instance} />
        ) : undefined
      }
      when={reportClock(data.created_at)}
    />
  );
}

function activityTitle(done: number) {
  if (done === 0) return "The check-in may have changed something";
  return `The check-in made ${done} ${done === 1 ? "change" : "changes"}`;
}

/** A check-in that changed things with its tools and asks nothing: what it did, listed open. */
export function ActivityReport({
  agent,
  data,
  instance,
}: {
  agent: ReportAgent;
  data: SessionReportData;
  instance: AgentInstancePayload | undefined;
}) {
  const { toolCalls, occurrenceId, readStatus, readEvidence, unsatisfiedReads } =
    reportPayload(data);
  const maybe = toolCalls?.writes_maybe ?? 0;
  return (
    <Notice
      agent={agent}
      body={
        maybe > 0
          ? `${maybe} ${maybe === 1 ? "call" : "calls"} may have changed something.`
          : "Here's what it did."
      }
      detail={
        <ReportToolCalls
          defaultOpen
          instance={instance}
          occurrence={occurrenceId}
          readEvidence={readEvidence}
          readStatus={readStatus}
          summary={toolCalls}
          unsatisfiedReads={unsatisfiedReads}
        />
      }
      title={toolCalls ? activityTitle(toolCalls.writes_done) : "The check-in made changes"}
      when={reportClock(data.created_at)}
    />
  );
}
