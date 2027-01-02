import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { Pause } from "@compozy/ui/icons";

import { ConfirmDialog } from "@compozy/ui";

import type { AgentPausedThere } from "../../hooks/use-agent-move-open-there";
import { useAgentMoveResumeThere } from "../../hooks/use-agent-move-resume-there";
import type { SessionPayload } from "../../types";
import { AgentMoveReasonView } from "./agent-move-restore-view";

export interface AgentPausedDialogProps {
  there: AgentPausedThere;
  agent: string;
  onClose: () => void;
  openInThisWindow?: (session: SessionPayload) => void;
}

/**
 * **Open there** for an agent that is paused on another computer and has no conversation there.
 * After a failed try the state of the agent is not known, so the dialog says only why it failed.
 */
export function AgentPausedDialog({
  there,
  agent,
  onClose,
  openInThisWindow,
}: AgentPausedDialogProps) {
  const locale = useLocale();
  const target = there.owner.name;
  const resume = useAgentMoveResumeThere({ there, openInThisWindow, onOpened: onClose });
  const title = m.agent_moves_paused_there({ agent, target }, { locale });
  if (!resume.permitted) {
    return (
      <AgentMoveReasonView
        body={m.agent_moves_paused_there_locked({ target }, { locale })}
        icon={Pause}
        onClose={onClose}
        title={title}
      />
    );
  }
  return (
    <ConfirmDialog
      cancelLabel={m.agent_moves_close({}, { locale })}
      confirmLabel={
        resume.error
          ? m.agent_moves_try_again({}, { locale })
          : m.agent_moves_resume_open({}, { locale })
      }
      contentProps={{ "data-testid": "agent-paused-there" }}
      description={resume.error ?? m.agent_moves_paused_there_body({}, { locale })}
      icon={Pause}
      isPending={resume.pending}
      onConfirm={resume.onResume}
      onOpenChange={open => !open && !resume.pending && onClose()}
      open
      title={resume.error ? m.agent_moves_open_failed({ agent, target }, { locale }) : title}
    />
  );
}
