import { MemberSeenSlot } from "../member-seen-slot";
import { useLocale } from "@compozy/i18n/react";
import * as overview from "@compozy/i18n/messages/swarm_overview";
import * as m from "@compozy/i18n/messages/swarm_team";
import { Button } from "@compozy/ui";
import { ArrowLeft, ExternalLink, MessageSquare } from "@compozy/ui/icons";
import type { Ref } from "react";

// Deep imports: the session barrel reaches this system through the window.
import { SessionPullRequestChip } from "@/systems/session/components/session-pull-request-chip";
import { sessionPullRequestFacts } from "@/systems/session/lib/session-pull-request";
import type { SessionPayload } from "@/systems/session/types";

import type { TeamMember, TeamNav } from "../../../lib/team-run/types";
import { PanelActionMenu, PanelActionNote } from "../../blocks/panel-action-button";
import { MemberMark } from "../parts/member-mark";

export interface MemberHeadProps {
  member: TeamMember;
  session: SessionPayload | undefined;
  nav: TeamNav;
  /** The title of the tab to return to. */
  backTo: string;
  backRef: Ref<HTMLButtonElement>;
  onBack: () => void;
  /** A message or an action can still reach the member. */
  reachable: boolean;
  /** For a story: the menu of the actions is open. */
  defaultActionsOpen?: boolean;
}

/** Who the member is, and only the actions that can work now. */
export function MemberHead({
  member,
  session,
  nav,
  backTo,
  backRef,
  onBack,
  reachable,
  defaultActionsOpen,
}: MemberHeadProps) {
  const locale = useLocale();
  const { sessionId } = member;
  const { openSession } = nav;
  const canOpen = Boolean(sessionId && openSession);
  const actions = reachable ? member.actions : [];
  const hasPullRequest = Boolean(session?.pull_request);
  return (
    <header className="flex flex-col gap-3">
      <Button
        aria-label={m.swarm_team_back_to({ tab: backTo }, { locale })}
        className="-ml-2.5 self-start"
        onClick={onBack}
        ref={backRef}
        size="sm"
        type="button"
        variant="quiet"
      >
        <ArrowLeft aria-hidden="true" />
        {backTo}
      </Button>
      <div className="flex items-center gap-3">
        <MemberMark name={member.name} provider={member.provider} size={44} state={member.state} />
        <div className="flex min-w-0 flex-1 flex-col">
          <h2 className="m-0 text-detail-h1 font-medium wrap-anywhere text-fg-strong">
            {member.name}
          </h2>
          <p className="m-0 truncate text-small-body text-muted-foreground" title={member.task}>
            {member.task}
          </p>
        </div>
      </div>
      {reachable ||
      canOpen ||
      hasPullRequest ||
      session?.attention_acknowledgeable ||
      session?.attention_dismissible ? (
        <div className="flex flex-wrap items-center gap-2">
          {reachable ? (
            <Button
              onClick={() => nav.writeTo(member.name)}
              size="sm"
              type="button"
              variant="secondary"
            >
              <MessageSquare aria-hidden="true" />
              {m.swarm_team_message({}, { locale })}
            </Button>
          ) : null}
          {session && <MemberSeenSlot session={session} />}
          {canOpen ? (
            <Button
              onClick={() => sessionId && openSession?.(sessionId)}
              size="sm"
              type="button"
              variant="secondary"
            >
              <ExternalLink aria-hidden="true" />
              {overview.swarm_overview_open_session({}, { locale })}
            </Button>
          ) : null}
          {session && hasPullRequest ? (
            <SessionPullRequestChip controllable={false} facts={sessionPullRequestFacts(session)} />
          ) : null}
          <PanelActionMenu
            defaultOpen={defaultActionsOpen}
            iconOnly
            items={actions}
            label={m.swarm_team_more_actions({ member: member.name }, { locale })}
            notes={false}
          />
        </div>
      ) : null}
      {actions.map(({ id }) => (
        <PanelActionNote actionId={id} key={id} />
      ))}
    </header>
  );
}
