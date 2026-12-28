import * as transcript from "@compozy/i18n/messages/transcript";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { Archive, Square, Trash2 } from "@compozy/ui/icons";

import { ConfirmDialog } from "@compozy/ui";

import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import type { SessionChildrenChoice } from "../lib/session-tree";
import { sessionArchiveChildrenCopy } from "../lib/session-tree";
import { SessionStopDialog } from "./session-primary-action";
import { SessionChildrenCheckbox } from "./session-children-checkbox";
import {
  processPortsSentence,
  sessionProcessChoiceCopy,
  type SessionProcessChoiceAction,
} from "../lib/session-process-choice";

export interface SessionProcessChoiceDialogProps {
  open: boolean;
  action: SessionProcessChoiceAction;
  /** Sessions the verb applies to. */
  sessionCount: number;
  /** Processes those sessions left running. */
  processCount: number;
  ports?: readonly number[];
  /** Extra consequence copy the verb already carries (a paused Goal, a deleted transcript). */
  detail?: string;
  pending?: boolean;
  /** Present when the targets have child sessions the verb can include. */
  childSessions?: SessionChildrenChoice;
  onOpenChange: (open: boolean) => void;
  /** `processes` is absent when none run and the dialog only asked about children. */
  onChoose: (processes?: SessionProcessPolicy, includeChildren?: boolean) => void;
}

const NO_PORTS: NonNullable<SessionProcessChoiceDialogProps["ports"]> = [];

const ACTION_ICONS = { stop: Square, archive: Archive, delete: Trash2 } as const;

/**
 * Asks what happens to the processes a session left running before a stop,
 * archive, or delete: stop them too, keep them running, or cancel. Shown only
 * while the count is positive; at zero the verb runs as it always did, unless
 * the targets have child sessions to include, which it then asks about alone.
 */
export function SessionProcessChoiceDialog({
  open,
  action,
  sessionCount,
  processCount,
  ports = NO_PORTS,
  detail,
  pending = false,
  childSessions,
  onOpenChange,
  onChoose,
}: SessionProcessChoiceDialogProps) {
  const locale = useLocale();

  if (action === "stop" && childSessions && !childSessions.pending) {
    return (
      <SessionStopDialog
        open={open}
        onOpenChange={onOpenChange}
        childCount={childSessions.count}
        sessionCount={sessionCount}
        runningProcesses={processCount}
        processPorts={ports}
        onStop={onChoose}
      />
    );
  }
  if (action === "stop" && childSessions?.pending) {
    return (
      <ConfirmDialog
        open={open}
        onOpenChange={onOpenChange}
        title={transcript.transcript_stop_this_session({}, { locale })}
        description={transcript.transcript_couldnt_read_child_sessions({}, { locale })}
        confirmLabel={m.session_dialogs_try_again({}, { locale })}
        cancelLabel={m.session_dialogs_cancel({}, { locale })}
        isPending={!childSessions.onRetryRead}
        onConfirm={() => childSessions.onRetryRead?.()}
        alternateAction={{
          label: (sessionCount > 1
            ? m.session_dialogs_stop_selected_only
            : m.session_dialogs_stop_parent_only)({}, { locale }),
          onSelect: () => onChoose(undefined, false),
          buttonProps: { "data-testid": "stop-session-only" },
        }}
        className="sm:max-w-lg"
        icon={Square}
        tone="warning"
      />
    );
  }
  const childrenBody = childSessions ? (
    <SessionChildrenCheckbox action="archive" choice={childSessions} disabled={pending} />
  ) : undefined;
  if (processCount === 0 && childSessions) {
    const childrenCopy = sessionArchiveChildrenCopy(sessionCount, childSessions.count, locale);
    return (
      <ConfirmDialog
        open={open}
        onOpenChange={next => {
          if (!pending || next) onOpenChange(next);
        }}
        title={childrenCopy.title}
        description={
          childSessions.pending
            ? m.session_dialogs_read_child_sessions_before_archiving({}, { locale })
            : childrenCopy.description
        }
        confirmLabel={childrenCopy.confirmLabel}
        cancelLabel={m.session_dialogs_cancel({}, { locale })}
        tone="warning"
        icon={Archive}
        isPending={pending}
        className="sm:max-w-lg"
        contentProps={{ "data-testid": "session-process-choice-dialog" }}
        confirmButtonProps={{
          "data-testid": "session-children-confirm",
          disabled: pending || childSessions.pending,
        }}
        cancelButtonProps={{ "data-testid": "session-process-choice-cancel" }}
        body={childrenBody}
        onConfirm={() => onChoose()}
      />
    );
  }
  const copy = sessionProcessChoiceCopy(action, sessionCount, processCount, locale);
  const portsSentence = processPortsSentence(ports, locale);
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={next => {
        if (!pending || next) onOpenChange(next);
      }}
      title={copy.title}
      description={[copy.description, portsSentence, detail].filter(Boolean).join(" ")}
      note={copy.note}
      noteTone="neutral"
      confirmLabel={copy.confirmLabel}
      cancelLabel={m.session_dialogs_cancel({}, { locale })}
      tone={action === "delete" ? "destructive" : "warning"}
      icon={ACTION_ICONS[action]}
      body={childrenBody}
      isPending={pending}
      className="sm:max-w-lg"
      contentProps={{ "data-testid": "session-process-choice-dialog" }}
      confirmButtonProps={{
        "data-testid": "session-process-choice-terminate",
        disabled: pending || childSessions?.pending,
      }}
      cancelButtonProps={{ "data-testid": "session-process-choice-cancel" }}
      alternateAction={{
        label: copy.keepLabel,
        onSelect: () => onChoose("keep"),
        buttonProps: {
          "data-testid": "session-process-choice-keep",
          disabled: childSessions?.pending,
        },
      }}
      onConfirm={() => onChoose("terminate")}
    />
  );
}
