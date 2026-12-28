import { Button } from "@compozy/ui";
import { MemberSeenSlot } from "../member-seen-slot";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_overview";

import { isSingular } from "@/lib/plural";

import type { UseTeamAsksResult } from "../../../hooks/use-team-asks";
import type { PanelAttentionAsk } from "../../../lib/panel-attention";
import { attentionKind, type NeedEntry } from "../../../lib/team-run/needs";
import type { TeamAttention, TeamNav, TeamRun } from "../../../lib/team-run/types";
import { AttentionAskControl } from "../../blocks/attention-session-ask";
import { LeadRecovery } from "./lead-recovery";
import { NeedContent } from "./need-content";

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
    content: (
      <>
        <AttentionAskControl countLabel={null} entry={entry} onResolved={onResolved} />
        <div className="flex justify-end">
          <MemberSeenSlot session={session} />
        </div>
      </>
    ),
  };
}

function programEntry(run: TeamRun, item: TeamAttention, nav: TeamNav): NeedEntry {
  const { code, sessionId, actions } = item;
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
            <LeadRecovery
              secondary={actions.some(action => action.tone === "primary")}
              sessionId={sessionId}
              swarmId={run.id}
            />
          ) : undefined
        }
        nav={nav}
      />
    ),
  };
}

/** What waits for the operator: the requests of the sessions first, then the items of the program. */
export function needEntries(
  run: TeamRun,
  nav: TeamNav,
  attention: readonly TeamAttention[],
  { asks, markResolved, credentials = [] }: UseTeamAsksResult,
  locale: Locale
): readonly NeedEntry[] {
  return [
    ...credentials.map((session): NeedEntry => {
      const count = session.pending_credential_count ?? 1;
      const title = isSingular(count, locale)
        ? m.swarm_overview_credentials_one
        : m.swarm_overview_credentials_other;
      return {
        id: `credentials-${session.id}`,
        kind: "other",
        count,
        title: title({ count: count.toLocaleString(locale) }, { locale }),
        member: run.members.find(member => member.sessionId === session.id)?.name,
        content: (
          <div className="flex items-center justify-end gap-2">
            <MemberSeenSlot session={session} />
            {nav.openSession && (
              <Button size="sm" variant="secondary" onClick={() => nav.openSession?.(session.id)}>
                {m.swarm_overview_open_session({}, { locale })}
              </Button>
            )}
          </div>
        ),
      };
    }),
    ...asks.map(entry =>
      askEntry(run, entry, () => markResolved(entry.ask.interaction_id), locale)
    ),
    ...attention.map(item => programEntry(run, item, nav)),
  ];
}
