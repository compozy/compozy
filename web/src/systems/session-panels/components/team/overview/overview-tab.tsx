import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";

import { useTeamAsks, type UseTeamAsksResult } from "../../../hooks/use-team-asks";
import type { PanelAttentionAsk } from "../../../lib/panel-attention";
import { attentionKind, pendingNeeds, type NeedEntry } from "../../../lib/team-run/needs";
import type { TeamAttention, TeamRun, TeamTabProps } from "../../../lib/team-run/types";
import { AttentionAskControl } from "../../blocks/attention-session-ask";
import { LeadRecovery } from "./lead-recovery";
import { NeedContent } from "./need-content";
import { OverviewResult } from "./overview-result";
import { OverviewWorking } from "./overview-working";

const NO_SESSIONS: readonly string[] = [];

function askTitle({ ask, session }: PanelAttentionAsk, locale: Locale): string {
  const title = ask.title?.trim() || ask.questions?.[0]?.question?.trim();
  if (title) return title;
  const member = session.name?.trim() || session.agent_name;
  return ask.kind === "permission"
    ? m.swarm_overview_sentence_approval({ member }, { locale })
    : m.swarm_overview_sentence_question({ member }, { locale });
}

/** A request of a session, with the native control of that session. */
function askEntry(
  run: TeamRun,
  entry: PanelAttentionAsk,
  onResolved: () => void,
  locale: Locale
): NeedEntry {
  const { ask, session } = entry;
  const since = Date.parse(ask.created_at);
  return {
    id: ask.interaction_id,
    kind: ask.kind === "permission" ? "approval" : "question",
    title: askTitle(entry, locale),
    member:
      run.members.find(member => member.sessionId === session.id)?.name ??
      (session.name?.trim() || session.agent_name),
    since: Number.isFinite(since) ? since : undefined,
    ownTitle: true,
    content: <AttentionAskControl countLabel={null} entry={entry} onResolved={onResolved} />,
  };
}

function programEntry(run: TeamRun, item: TeamAttention, nav: TeamTabProps["nav"]): NeedEntry {
  const { code, sessionId } = item;
  return {
    id: item.id,
    kind: attentionKind(item),
    title: item.title,
    member: item.member,
    since: item.since,
    content: (
      <NeedContent
        item={item}
        leadRecovery={
          code === "lead_archived" && sessionId ? (
            <LeadRecovery sessionId={sessionId} swarmId={run.id} />
          ) : undefined
        }
        nav={nav}
      />
    ),
  };
}

function needEntries(
  run: TeamRun,
  nav: TeamTabProps["nav"],
  { asks, markResolved }: UseTeamAsksResult,
  locale: Locale
): readonly NeedEntry[] {
  return [
    ...asks.map(entry =>
      askEntry(run, entry, () => markResolved(entry.ask.interaction_id), locale)
    ),
    ...run.attention.map(item => programEntry(run, item, nav)),
  ];
}

/** Overview while the swarm runs, with the requests of its sessions. */
function LiveOverview({ run, nav, now }: Omit<TeamTabProps, "focus">) {
  const locale = useLocale();
  const asks = useTeamAsks(run.overview?.askSessions ?? NO_SESSIONS);
  const entries = needEntries(run, nav, asks, locale);
  const badge = run.tabs.find(tab => tab.id === "overview")?.badge ?? 0;
  // The program knows the count before the requests of the sessions load.
  const needs = asks.loading && badge > entries.length ? { count: badge } : pendingNeeds(entries);
  return (
    <OverviewWorking
      entries={entries}
      nav={nav}
      needs={needs}
      now={now}
      run={run}
      unavailable={asks.unavailable}
    />
  );
}

/** Overview: the work while the swarm runs, and the result after the end. */
export function OverviewTab({ run, nav, now }: TeamTabProps) {
  if (run.result) return <OverviewResult nav={nav} result={run.result} run={run} />;
  return <LiveOverview nav={nav} now={now} run={run} />;
}
