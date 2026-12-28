import { useLocale } from "@compozy/i18n/react";
import * as overview from "@compozy/i18n/messages/swarm_overview";
import * as m from "@compozy/i18n/messages/swarm_team";
import { Button, formatAbsoluteTime } from "@compozy/ui";
import { ExternalLink, History, Info, MessageSquare, ScrollText } from "@compozy/ui/icons";
import { useId, useState, type ReactNode } from "react";

import type { SessionPayload } from "@/systems/session/types";

import { formatTeamClock, formatTeamTokens } from "../../../lib/team-run/format";
import { lastSaid } from "../../../lib/team-run/member-facts";
import type {
  TeamEarlierSession,
  TeamEarlierSessions,
  TeamMemberDetail,
} from "../../../lib/team-run/part-types";
import type { TeamMember, TeamNav, TeamText } from "../../../lib/team-run/types";
import { MessageThumbs } from "../conversation/message-images";
import { Fold } from "../parts/fold";
import { LongText } from "../parts/long-text";
import { SectionHead } from "../parts/section-head";

export interface MemberSideProps {
  member: TeamMember;
  detail: TeamMemberDetail | undefined;
  session: SessionPayload | undefined;
  nav: TeamNav;
  /** Changes the model. Absent when the model cannot change now. */
  modelForm?: ReactNode;
}

/** The last messages of the member. Each one opens in the conversation. */
function Said({ member, detail, nav }: Omit<MemberSideProps, "session" | "modelForm">) {
  const locale = useLocale();
  const said = lastSaid(detail, member.name);
  if (said.length === 0) return null;
  const title = m.swarm_team_said({ member: member.name }, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-1.5" data-testid="team-member-said">
      <SectionHead
        aside={
          <Button onClick={() => nav.openTab("messages")} size="sm" type="button" variant="quiet">
            {m.swarm_team_see_conversation({}, { locale })}
          </Button>
        }
        icon={MessageSquare}
        title={title}
      />
      <ul className="m-0 flex list-none flex-col p-0">
        {said.map(message => (
          <li key={message.number}>
            <button
              className="-mx-2 flex w-[calc(100%+1rem)] gap-3 rounded-md px-2 py-1.5 text-left text-small-body outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset"
              onClick={() => nav.openMessage(message.number)}
              type="button"
            >
              <span className="w-10 shrink-0 pt-px text-meta text-subtle tabular-nums">
                {message.at === undefined ? null : formatTeamClock(message.at, locale)}
              </span>
              <span className="line-clamp-3 min-w-0 wrap-anywhere text-fg-2">
                {message.headline}
              </span>
            </button>
            {message.images.length > 0 ? (
              <div className="pt-1 pb-2 pl-13">
                <MessageThumbs
                  images={message.images}
                  onOpen={() => nav.openMessage(message.number)}
                />
              </div>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  );
}

function Instructions({ brief }: { brief: TeamText }) {
  const locale = useLocale();
  const [open, setOpen] = useState(false);
  return (
    <Fold
      hint={m.swarm_team_instructions_hint({}, { locale })}
      icon={ScrollText}
      onOpenChange={setOpen}
      title={m.swarm_team_instructions({}, { locale })}
    >
      <div className="p-4">
        <LongText complete={open} text={brief} />
      </div>
    </Fold>
  );
}

function Details({
  member,
  session,
  modelForm,
}: Pick<MemberSideProps, "member" | "session" | "modelForm">) {
  const locale = useLocale();
  const facts = [
    // The form has the model.
    { label: m.swarm_team_model({}, { locale }), value: modelForm ? undefined : member.model },
    { label: m.swarm_team_branch({}, { locale }), value: session?.branch?.trim() },
    { label: m.swarm_team_folder({}, { locale }), value: session?.working_dir },
    {
      label: m.swarm_team_usage({}, { locale }),
      value:
        member.tokens === undefined
          ? m.swarm_team_not_reported({}, { locale })
          : m.swarm_team_tokens({ count: formatTeamTokens(member.tokens, locale) }, { locale }),
    },
  ];
  return (
    <Fold hint={member.model} icon={Info} title={m.swarm_team_details({}, { locale })}>
      <dl className="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2 p-4 text-meta">
        {facts.map(({ label, value }) =>
          value ? (
            <div className="contents" key={label}>
              <dt className="text-subtle">{label}</dt>
              <dd className="m-0 truncate text-fg" title={value}>
                {value}
              </dd>
            </div>
          ) : null
        )}
      </dl>
      {modelForm ? <div className="px-4 pb-4">{modelForm}</div> : null}
    </Fold>
  );
}

function EarlierSessionRow({ session, nav }: { session: TeamEarlierSession; nav: TeamNav }) {
  const locale = useLocale();
  const id = useId();
  const { sessionId, endedAt, tokens } = session;
  const { openSession } = nav;
  return (
    <li className="flex min-h-10 items-center gap-3 py-1">
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="text-small-body text-fg-2 tabular-nums" id={`${id}-time`}>
          {endedAt === undefined
            ? session.title
            : formatAbsoluteTime(new Date(endedAt).toISOString(), locale)}
        </span>
        <span className="text-meta text-subtle tabular-nums">
          {tokens === undefined
            ? m.swarm_team_not_reported({}, { locale })
            : m.swarm_team_tokens({ count: formatTeamTokens(tokens, locale) }, { locale })}
        </span>
      </div>
      {sessionId && openSession ? (
        <Button
          aria-labelledby={`${id}-open ${id}-time`}
          className="shrink-0"
          onClick={() => openSession(sessionId)}
          size="sm"
          type="button"
          variant="quiet"
        >
          <ExternalLink aria-hidden="true" />
          <span id={`${id}-open`}>{overview.swarm_overview_open_session({}, { locale })}</span>
        </Button>
      ) : null}
    </li>
  );
}

/** The sessions that a restart replaced, from the newest. */
function EarlierSessions({ earlier, nav }: { earlier: TeamEarlierSessions; nav: TeamNav }) {
  const locale = useLocale();
  const title = m.swarm_team_earlier_sessions({}, { locale });
  return (
    <section
      aria-label={title}
      className="flex flex-col gap-1.5"
      data-testid="team-member-earlier-sessions"
    >
      <SectionHead icon={History} title={title} />
      <p className="m-0 text-meta text-muted-foreground tabular-nums">
        {m.swarm_team_restart_count({ count: earlier.restarts }, { locale })}
      </p>
      {earlier.sessions.length > 0 ? (
        <ul className="m-0 flex list-none flex-col p-0">
          {earlier.sessions.map(session => (
            <EarlierSessionRow key={session.id} nav={nav} session={session} />
          ))}
        </ul>
      ) : null}
    </section>
  );
}

/** What the member said, what the lead asked for, the technical facts, and the earlier sessions. */
export function MemberSide({ member, detail, session, nav, modelForm }: MemberSideProps) {
  return (
    <>
      <Said detail={detail} member={member} nav={nav} />
      <div className="flex flex-col gap-2">
        {detail?.brief ? <Instructions brief={detail.brief} /> : null}
        <Details member={member} modelForm={modelForm} session={session} />
      </div>
      {detail?.earlier ? <EarlierSessions earlier={detail.earlier} nav={nav} /> : null}
    </>
  );
}
