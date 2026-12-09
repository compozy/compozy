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
  return (
    <span className="relative inline-flex items-center justify-center">
      <span className={isPending ? "invisible" : undefined}>Send</span>
      {isPending ? (
        <span className="absolute inset-0 flex items-center justify-center">
          <Spinner aria-label="Sending…" className="size-3.5" />
        </span>
      ) : null}
    </span>
  );
}

const CHANGED_NOTE = "The card changed. Check the message and send it again.";
const BUSY_NOTE = "The agent is still working on this turn. This message will queue and send next.";

function dialogNote(changed: boolean, busy: boolean): string | undefined {
  if (changed && busy) return `${CHANGED_NOTE} ${BUSY_NOTE}`;
  if (changed) return CHANGED_NOTE;
  return busy ? BUSY_NOTE : undefined;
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
  return (
    <ConfirmDialog
      body={
        <div className="flex min-w-0 flex-col gap-1.5">
          <Eyebrow>Message</Eyebrow>
          <Dock.Pre
            aria-label="Message"
            className="max-h-60"
            data-testid="send-to-session-message"
            tabIndex={0}
          >
            {message}
          </Dock.Pre>
        </div>
      }
      cancelButtonProps={isPending ? { disabled: true } : undefined}
      cancelLabel="Cancel"
      className="sm:max-w-[500px]"
      confirmButtonProps={{
        "aria-busy": isPending || undefined,
        className: "relative disabled:bg-primary disabled:text-primary-foreground",
        "data-testid": "send-to-session-confirm",
      }}
      confirmLabel={<SendLabel isPending={isPending} />}
      description={
        sourceLabel
          ? `From the ${sourceLabel} card. CompozyOS sends it as you.`
          : "From this card. CompozyOS sends it as you."
      }
      isPending={isPending}
      note={dialogNote(changed, busy)}
      noteTone="warning"
      onConfirm={onConfirm}
      onOpenChange={nextOpen => {
        if (!nextOpen && !isPending) onCancel();
      }}
      open={open}
      title="Send this message?"
      tone="neutral"
    />
  );
}
