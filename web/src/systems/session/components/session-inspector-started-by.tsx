import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { Button, PropertyRow } from "@compozy/ui";
import { Folder } from "@compozy/ui/icons";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { ComputerTag } from "@/systems/computers";

import type { SubagentNavigation } from "../contexts/session-subagents-context-value";
import type { SessionStartedByView } from "../lib/session-started-by";
import {
  canOpenSessionParty,
  peerComputerName,
  sessionPartyNoReply,
} from "./session-messages/session-message-party";
import { useSessionLabel, type SessionLabel } from "./session-messages/use-session-label";
import { sessionPartyOpener } from "./session-messages/use-session-message-open";

export interface SessionInspectorStartedByProps {
  startedBy: SessionStartedByView;
  /** The workspace of the inspected session: a creator in another one is named with it. */
  workspaceId: string;
  onOpenSession?: SubagentNavigation["openSession"];
}

/** Where the creator runs, when that is not the workspace and computer of this session. */
function StartedByPlace({ party }: { party: SessionLabel }) {
  const locale = useLocale();

  if (party.computer) {
    return (
      <span
        className="inline-flex min-w-0"
        data-testid="ledger-started-by-computer"
        title={sessionPartyNoReply(party, locale) ?? party.computer.name ?? undefined}
      >
        <ComputerTag
          iconKind={party.computer.iconKind}
          name={peerComputerName(party.computer, locale)}
          platform={party.computer.platform}
        />
      </span>
    );
  }
  if (!party.workspaceName) return null;
  return (
    <span
      className="inline-flex min-w-0 items-center gap-0.5 text-eyebrow text-subtle"
      data-testid="ledger-started-by-workspace"
      title={party.workspaceName}
    >
      <Folder aria-hidden="true" className="size-2.75 shrink-0 text-faint" />
      <span className="truncate" dir="auto">
        {party.workspaceName}
      </span>
    </span>
  );
}

function StartedBySession({
  creator,
  workspaceId,
  onOpenSession,
}: Omit<SessionInspectorStartedByProps, "startedBy"> & {
  creator: Extract<SessionStartedByView, { hidden: false }>;
}) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const party = useSessionLabel({
    sessionId: creator.sessionId,
    workspaceId: creator.workspaceId,
    currentWorkspaceId: workspaceId,
    agentName: null,
    titleAtSend: creator.title,
    address: creator.address,
  });
  // A deleted creator keeps the title it had, without a link.
  const title = party.title || creator.title || m.session_inspector_another_session({}, { locale });
  const open =
    onOpenSession && creator.sessionId !== "" && canOpenSessionParty(party)
      ? sessionPartyOpener(onOpenSession, computerId)
      : null;
  return (
    <>
      {open ? (
        <Button
          type="button"
          variant="link"
          size="xs"
          className="h-auto min-w-0 shrink justify-start px-0 text-form-input text-fg"
          data-testid="ledger-started-by-link"
          onClick={event => open(party, { newWindow: event.metaKey || event.ctrlKey })}
          title={title}
        >
          <span className="min-w-0 truncate" dir="auto">
            {title}
          </span>
        </Button>
      ) : (
        <span className="min-w-0 truncate" dir="auto" title={title}>
          {title}
        </span>
      )}
      <StartedByPlace party={party} />
    </>
  );
}

/** The creator row (US-009): the session that started this one, or "Another session". */
export function SessionInspectorStartedBy({
  startedBy,
  workspaceId,
  onOpenSession,
}: SessionInspectorStartedByProps) {
  const locale = useLocale();

  return (
    <PropertyRow
      data-testid="ledger-started-by"
      label={m.session_inspector_started_by({}, { locale })}
    >
      {startedBy.hidden ? (
        m.session_inspector_another_session({}, { locale })
      ) : (
        <StartedBySession
          creator={startedBy}
          onOpenSession={onOpenSession}
          workspaceId={workspaceId}
        />
      )}
    </PropertyRow>
  );
}
