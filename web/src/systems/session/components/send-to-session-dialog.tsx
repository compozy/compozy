import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { ConfirmDialog, Dock, Eyebrow, Spinner } from "@compozy/ui";

export interface SendToSessionDialogProps {
  open: boolean;
  /** The exact text the session receives as the operator's message. */
  message: string;
  /** Component title for the source line, for example "Linear issue". */
  sourceLabel?: string;
  isPending?: boolean;
  /** A turn is in flight: the message queues behind it. */
  busy?: boolean;
  /** The card changed after the operator opened this: `message` is the current card's text. */
  changed?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

function SendLabel({ isPending }: { isPending: boolean }) {
  const locale = useLocale();

  return (
    <span className="relative inline-flex items-center justify-center">
      <span className={isPending ? "invisible" : undefined}>
        {m.session_dialogs_send({}, { locale })}
      </span>
      {isPending ? (
        <span className="absolute inset-0 flex items-center justify-center">
          <Spinner aria-label={m.session_dialogs_sending({}, { locale })} className="size-3.5" />
        </span>
      ) : null}
    </span>
  );
}

const getChangedNote = m.session_dialogs_the_card_changed_check_the_message_and_send;
const getBusyNote = m.session_dialogs_the_agent_is_still_working_on_this_turn;

function dialogNote(changed: boolean, busy: boolean, locale: Locale): string | undefined {
  if (changed && busy) return `${getChangedNote({}, { locale })} ${getBusyNote({}, { locale })}`;
  if (changed) return getChangedNote({}, { locale });
  return busy ? getBusyNote({}, { locale }) : undefined;
}

/**
 * The send-to-session confirmation (`_uiux.md` S5) for a card's `prompt_session` action or a
 * `choice` option. It shows the exact message in a read-only quoted block that scrolls past
 * 240 px. Nothing is sent until the operator selects Send. A busy session queues the message.
 * When a live card changed before Send, the dialog shows the current text and asks again.
 */
export function SendToSessionDialog({
  open,
  message,
  sourceLabel,
  isPending = false,
  busy = false,
  changed = false,
  onConfirm,
  onCancel,
}: SendToSessionDialogProps) {
  const locale = useLocale();

  return (
    <ConfirmDialog
      body={
        <div className="flex min-w-0 flex-col gap-1.5">
          <Eyebrow>{m.session_dialogs_message({}, { locale })}</Eyebrow>
          <Dock.Pre
            aria-label={m.session_dialogs_message({}, { locale })}
            className="max-h-60"
            data-testid="send-to-session-message"
            tabIndex={0}
          >
            {message}
          </Dock.Pre>
        </div>
      }
      cancelButtonProps={isPending ? { disabled: true } : undefined}
      cancelLabel={m.session_dialogs_cancel({}, { locale })}
      className="sm:max-w-[500px]"
      confirmButtonProps={{
        "aria-busy": isPending || undefined,
        className: "relative disabled:bg-primary disabled:text-primary-foreground",
        "data-testid": "send-to-session-confirm",
      }}
      confirmLabel={<SendLabel isPending={isPending} />}
      description={
        sourceLabel
          ? m.session_dialogs_from_the_source_label_card_compozy_os_sends(
              { source_label: sourceLabel },
              { locale }
            )
          : m.session_dialogs_from_this_card_compozy_os_sends_it_as({}, { locale })
      }
      isPending={isPending}
      note={dialogNote(changed, busy, locale)}
      noteTone="warning"
      onConfirm={onConfirm}
      onOpenChange={nextOpen => {
        if (!nextOpen && !isPending) onCancel();
      }}
      open={open}
      title={m.session_dialogs_send_this_message({}, { locale })}
      tone="neutral"
    />
  );
}
