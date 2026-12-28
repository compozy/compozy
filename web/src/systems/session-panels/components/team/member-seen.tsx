import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import * as status from "@compozy/i18n/messages/session_status";
import { SessionSeenButton } from "@/systems/session/components/session-seen-button";
import { useMarkSessionSeenAction } from "@/systems/session/hooks/use-mark-session-seen";
import { canMarkSeen } from "@/systems/session/lib/session-seen";
import type { SessionPayload } from "@/systems/session/types";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { usePanelBoundSession } from "../../hooks/use-panel-bound-session";

export function MemberSeen(props: { session: SessionPayload; family?: boolean }) {
  const { memberReadScope, workspaceId } = usePanelBlockHost();
  if (
    !workspaceId ||
    workspaceId !== props.session.workspace_id ||
    props.session.profile_name !== memberReadScope?.owner
  )
    return null;
  return <MemberControl {...props} />;
}

function MemberControl({ session, family = false }: { session: SessionPayload; family?: boolean }) {
  const { actionsDisabled } = usePanelBlockHost();
  const locale = useLocale();
  const { pending, onMarkSeen, onMarkFamilySeen } = useMarkSessionSeenAction();

  if (!family && session.attention_acknowledged)
    return (
      <span className="text-meta text-muted-foreground">
        {status.session_status_answer_pending({}, { locale })}
      </span>
    );
  if (!family && !canMarkSeen(session)) return null;
  return (
    <SessionSeenButton
      disabled={actionsDisabled || pending}
      label={family ? m.swarm_overview_mark_seen({}, { locale }) : undefined}
      onClick={() => (family ? onMarkFamilySeen(session) : onMarkSeen(session))}
    />
  );
}

function BoundMemberSeen({ id, family }: { id: string; family?: boolean }) {
  const { workspaceId } = usePanelBlockHost();
  const bound = usePanelBoundSession(id, workspaceId);
  return bound.kind === "live" ? <MemberSeen session={bound.session} family={family} /> : null;
}

export function MemberSeenById({ id, family }: { id?: string; family?: boolean }) {
  const { memberReadScope } = usePanelBlockHost();
  return id && memberReadScope ? <BoundMemberSeen id={id} family={family} /> : null;
}
