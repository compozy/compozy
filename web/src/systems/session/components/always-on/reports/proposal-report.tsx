import type { SessionReportData } from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * A check-in's proposals and its activity. A pick goes through the daemon, which queues it into
 * the main session; the report's live state (picks, auto-accept, tool calls) comes from the
 * instance's projected report read, and older reports read their pick from the chat.
 */
import { useAuiState } from "@assistant-ui/react";
import { use } from "react";
import { useRelativeTick } from "@compozy/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";
import { isSingular } from "@/lib/plural";
import {
  ReportToolCalls,
  markAgentInstanceSeen,
  proposalKindsOptions,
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
import { ReportEventSourceLine, ReportItemSourcesLine } from "./report-event-source";
import { Notice, ShoulderTap, type ProposalChoice } from "./report-entry";

/** Why an action-tagged proposal still waits for you. */
const WAITING_NOTE = (locale: Locale): Record<string, string> => ({
  get inactive() {
    return m.session_background_the_agent_was_paused({}, { locale });
  },
  get no_main() {
    return m.session_background_the_agent_has_no_main_session({}, { locale });
  },
  get limit() {
    return m.session_background_daily_auto_accept_limit_reached({}, { locale });
  },
  get queue_full() {
    return m.session_background_the_agent_is_busy_pick_it_when_ready({}, { locale });
  },
  get unapproved() {
    return m.session_background_waiting_for_your_approval_of_check_in_changes({}, { locale });
  },
});

function proposalChoice(
  proposal: ReportProposal,
  index: number,
  picks: readonly ReportPick[],
  dispositions: readonly AgentInstanceProposalDisposition[],
  locale: Locale
) {
  const auto =
    picks.some(pick => pick.index === index && pick.actor === "auto_accept") ||
    proposal.autoAcceptStatus === "picked";
  const choice: ProposalChoice = {
    title: proposal.title,
    body: proposal.body,
    proposalIndex: index,
    fact: proposal.fact,
    actionText: proposal.actionText,
  };
  if (auto) {
    return { ...choice, autoAccepted: { action: proposal.action?.title ?? proposal.title } };
  }
  const disposition = activeProposalDisposition(dispositions, index);
  const note = WAITING_NOTE(locale)[proposal.autoAcceptStatus ?? ""];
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
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const { source, itemSources } = reportPayload(data, locale);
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

function ask(count: number, allDone: boolean, locale: Locale) {
  if (allDone) {
    return count > 1
      ? m.session_background_i_found_value_things_worth_doing_and_started(
          {
            value: countWord(count, locale).toLowerCase(),
          },
          { locale }
        )
      : m.session_background_i_found_something_worth_doing_and_started_on({}, { locale });
  }
  return count > 1
    ? m.session_background_i_found_value_things_worth_doing_which_one(
        {
          value: countWord(count, locale).toLowerCase(),
        },
        { locale }
      )
    : m.session_background_i_found_something_worth_doing_should_i({}, { locale });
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
  proposals: readonly ReportProposal[],
  locale: Locale
) {
  const variables = pick.variables;
  if (variables?.computerId !== computerId || variables.reportId !== reportId) {
    return { picking: undefined, justPicked: undefined, failure: null };
  }
  return {
    picking: pick.isPending ? variables.proposal : undefined,
    // A pick that just went through holds until the reread shows it.
    justPicked: pick.isSuccess ? proposals[variables.proposal]?.title : undefined,
    failure: pick.isError ? proposalPickFailure(pick.error, locale) : null,
  };
}

function reportDispositionState(
  dispositions: ProposalDispositions,
  computerId: ComputerId,
  reportId: string,
  locale: Locale
) {
  for (const mutation of [dispositions.dismiss, dispositions.snooze, dispositions.unsnooze]) {
    const vars = mutation.variables;
    if (vars?.computerId !== computerId || vars.reportId !== reportId) continue;
    if (mutation.isPending) return { disposing: vars.proposal, failure: null };
    if (mutation.isError) {
      return { disposing: undefined, failure: proposalDispositionFailure(mutation.error, locale) };
    }
  }
  return { disposing: undefined, failure: null };
}

function proposalFootnote(unsure: boolean, allDone: boolean, label: string, locale: Locale) {
  if (unsure)
    return m.session_background_this_may_not_have_reached_label_if_you({ label }, { locale });
  if (allDone)
    return m.session_background_auto_accepted_actions_run_in_the_agents_main({}, { locale });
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
  const locale = useLocale();

  // A transcript that cannot send offers no pick.
  const live = use(SessionReportSendContext) !== null;
  const payload = reportPayload(data, locale);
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
  } = reportPickState(pick, computerId, data.report_id, proposals, locale);
  const { disposing, failure: dispositionFailure } = reportDispositionState(
    dispositions,
    computerId,
    data.report_id,
    locale
  );
  const failure = pickFailure ?? dispositionFailure;
  const operatorPick = picks.find(item => item.actor === "operator");
  const chosen = operatorPick ? proposals[operatorPick.index]?.title : (justPicked ?? inferred);
  const now = useRelativeTick(data.report_id);
  const client = useQueryClient();
  const seen = useMutation({
    mutationFn: ({ owner, index }: { owner: AgentInstancePayload; index: number }) =>
      markAgentInstanceSeen(owner, computerId, [
        { report_id: data.report_id, proposal_index: index },
      ]),
    retry: false,
    onSuccess: (_, { owner }) =>
      void client.invalidateQueries({
        queryKey: proposalKindsOptions(owner, computerId).queryKey,
      }),
  });
  const choices = proposals.flatMap<ProposalChoice>((proposal, index) => {
    if (proposal.heldUntil && Date.parse(proposal.heldUntil) > now) return [];
    const choice = proposalChoice(proposal, index, picks, payload.dispositions, locale);
    if (!live || !instance || !picksTracked) return [choice];
    return [
      {
        ...choice,
        impression: {
          id: [computerId, instance.id, data.report_id, index].join(":"),
          record: () => seen.mutate({ owner: instance, index }),
        },
      },
    ];
  });
  if (!chosen && choices.length === 0) return null;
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
      ask={ask(choices.length, allDone, locale)}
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
      footnote={proposalFootnote(unsure, allDone, agent.label, locale)}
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

function activityTitle(done: number, locale: Locale) {
  if (done === 0)
    return m.session_background_the_check_in_may_have_changed_something({}, { locale });
  return m.session_background_check_changes(
    {
      count: done,
      unit:
        done === 1
          ? m.session_background_change({}, { locale })
          : m.session_background_changes({}, { locale }),
    },
    { locale }
  );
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
  const locale = useLocale();

  const { toolCalls, occurrenceId, readStatus, readEvidence, unsatisfiedReads } = reportPayload(
    data,
    locale
  );
  const maybe = toolCalls?.writes_maybe ?? 0;
  return (
    <Notice
      agent={agent}
      body={
        maybe > 0
          ? isSingular(maybe, locale)
            ? m.session_background_possible_changes_one({ count: maybe }, { locale })
            : m.session_background_possible_changes_other({ count: maybe }, { locale })
          : m.session_background_heres_what_it_did({}, { locale })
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
      title={
        toolCalls
          ? activityTitle(toolCalls.writes_done, locale)
          : m.session_background_the_check_in_made_changes({}, { locale })
      }
      when={reportClock(data.created_at)}
    />
  );
}
