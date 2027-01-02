/** Restore here: the warning with the date of the copy, or the reason that refuses it. */
import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { ArchiveRestore, Hourglass, MonitorUp, type LucideIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Button,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogFooter,
  EntityDialogHeader,
  MetadataList,
  dialogShellClass,
  localeFormatter,
} from "@compozy/ui";

import type { AgentMove } from "@/systems/agent/companion-view";

import { agentMoveOtherSide } from "../../lib/agent-move-place";

const COPY_DATE = localeFormatter(Intl.DateTimeFormat, {
  month: "long",
  day: "numeric",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

export interface AgentMoveRestoreViewProps {
  move: AgentMove;
  agent: string;
  pending?: boolean;
  error?: string | null;
  onRestore: () => void;
  onClose: () => void;
}

export function AgentMoveRestoreView({
  move,
  agent,
  pending,
  error,
  onRestore,
  onClose,
}: AgentMoveRestoreViewProps) {
  const locale = useLocale();
  const other = agentMoveOtherSide(move).computer_name;
  const copiedAt = move.copy_at ? new Date(move.copy_at) : null;
  return (
    <ConfirmDialog
      body={
        <MetadataList className="gap-y-2.5 rounded-lg bg-sunken px-3.5 py-3 text-small-body">
          {copiedAt ? (
            <MetadataList.Row label={m.agent_moves_copy_date({}, { locale })}>
              <time dateTime={move.copy_at}>{COPY_DATE(locale).format(copiedAt)}</time>
            </MetadataList.Row>
          ) : null}
          {move.role === "source" ? (
            <MetadataList.Row label={m.agent_moves_not_in_copy({}, { locale })}>
              {m.agent_moves_not_in_copy_value({ agent, other }, { locale })}
            </MetadataList.Row>
          ) : null}
        </MetadataList>
      }
      cancelLabel={m.agent_moves_cancel({}, { locale })}
      confirmLabel={m.agent_moves_restore({}, { locale })}
      contentProps={{ "data-testid": "agent-move-restore" }}
      description={m.agent_moves_restore_body({ other }, { locale })}
      error={error}
      icon={ArchiveRestore}
      isPending={pending}
      onConfirm={onRestore}
      onOpenChange={open => !open && !pending && onClose()}
      open
      title={m.agent_moves_restore_title({ agent }, { locale })}
      tone="warning"
    />
  );
}

/** The agent moved again, so this copy is old: the dialog names the present computer. */
export function AgentMoveElsewhereView({
  agent,
  place,
  onOpen,
  onClose,
}: {
  agent: string;
  place: string | null;
  /** Absent when this client cannot open the computer that has the agent. */
  onOpen?: () => void;
  onClose: () => void;
}) {
  const locale = useLocale();
  return (
    <AgentMoveReasonView
      action={
        onOpen ? (
          <Button onClick={onOpen} type="button">
            {m.agent_moves_open_there({}, { locale })}
          </Button>
        ) : null
      }
      body={m.agent_moves_elsewhere_body({}, { locale })}
      icon={MonitorUp}
      onClose={onClose}
      title={
        place
          ? m.agent_moves_elsewhere({ agent, place }, { locale })
          : m.agent_moves_elsewhere_unknown({ agent }, { locale })
      }
    />
  );
}

/** Another move of the agent is open, so nobody can decide where it is now. */
export function AgentMoveUnfinishedView({
  agent,
  onClose,
}: {
  agent: string;
  onClose: () => void;
}) {
  const locale = useLocale();
  return (
    <AgentMoveReasonView
      body={m.agent_moves_unfinished_body({}, { locale })}
      icon={Hourglass}
      onClose={onClose}
      title={m.agent_moves_unfinished({ agent }, { locale })}
    />
  );
}

/** One sentence about a move that the person cannot change here, with at most one way out. */
export function AgentMoveReasonView({
  title,
  body,
  icon,
  action,
  onClose,
}: {
  title: string;
  body?: string;
  icon: LucideIcon;
  action?: ReactNode;
  onClose: () => void;
}) {
  const locale = useLocale();
  return (
    <Dialog onOpenChange={open => !open && onClose()} open>
      <DialogContent
        className={`grid-rows-[auto_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="agent-move-reason"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader description={body} icon={icon} title={title} />
        <DialogFooter className="min-h-editor-footer items-center gap-3" variant="ruled">
          <Button onClick={onClose} type="button" variant="outline">
            {m.agent_moves_close({}, { locale })}
          </Button>
          {action}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
