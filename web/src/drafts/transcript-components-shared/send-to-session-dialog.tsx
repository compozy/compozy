/**
 * Send-to-session confirmation dialog for `prompt_session` card actions (map §3.9, surface S5).
 *
 * Composes `@compozy/ui` `ConfirmDialog` (`tone="neutral"` so Cancel takes initial focus and
 * Send renders as the primary inverted button, never destructive), with a `Dock.Pre`-style
 * quoted message panel capped at 240 px and dynamic scroll edge hairlines.
 */
import { useEffect, useRef, useState } from "react";

import { ConfirmDialog, Spinner, cn } from "@compozy/ui";

export interface SendToSessionDialogProps {
  open: boolean;
  /** Component title shown in the description (e.g. "CI run"). */
  sourceLabel: string;
  /** Exact message text that will be sent as the operator. */
  message: string;
  isPending?: boolean;
  /** Session is running a turn: warns that the message will queue. */
  busy?: boolean;
  /** A newer live frame changed the text while the dialog was open (US-008.AC-5). */
  stale?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

/**
 * `Dock.Pre`-style quoted panel (`bg-sunken`, inset hairline, mono face, `whitespace-pre-wrap`).
 * Clips the scrollable `<pre>` at an exact 10-line height (`200 px = 10 × 20 px`) inside a
 * `py-3` outer frame (224 px total, under the 240 px cap) so lines never slice mid-glyph, and
 * shows quiet top/bottom scroll hairlines + edge fades whenever content overflows.
 */
function QuotedMessagePanel({ message }: { message: string }) {
  const scrollerRef = useRef<HTMLPreElement | null>(null);
  const [edges, setEdges] = useState({ top: false, bottom: false });

  useEffect(() => {
    const el = scrollerRef.current;
    if (!el) return;

    const update = () => {
      const top = el.scrollTop > 1;
      const bottom = el.scrollHeight - el.clientHeight - el.scrollTop > 1;
      setEdges(prev => (prev.top === top && prev.bottom === bottom ? prev : { top, bottom }));
    };

    update();
    el.addEventListener("scroll", update, { passive: true });
    const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(update) : null;
    observer?.observe(el);
    return () => {
      el.removeEventListener("scroll", update);
      observer?.disconnect();
    };
  }, [message]);

  return (
    <div
      className="relative overflow-hidden rounded-lg bg-sunken py-3 shadow-hairline-inset"
      data-slot="send-to-session-quoted-panel"
    >
      {edges.top ? (
        <>
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-x-0 top-0 z-10 h-px bg-line-strong"
          />
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-x-0 top-0 z-10 h-5 bg-gradient-to-b from-sunken via-sunken/80 to-transparent"
          />
        </>
      ) : null}
      <pre
        className={cn(
          "m-0 max-h-[200px] overflow-y-auto px-3.5 font-mono text-meta leading-[20px] whitespace-pre-wrap text-fg-2 [overflow-wrap:anywhere]",
          "[scrollbar-width:thin] [scrollbar-color:var(--color-line-strong)_transparent]"
        )}
        ref={scrollerRef}
        tabIndex={edges.top || edges.bottom ? 0 : undefined}
      >
        {message}
      </pre>
      {edges.bottom ? (
        <>
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-6 bg-gradient-to-t from-sunken via-sunken/85 to-transparent"
          />
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-px bg-line-strong"
          />
        </>
      ) : null}
    </div>
  );
}

export function SendToSessionDialog({
  open,
  sourceLabel,
  message,
  isPending = false,
  busy = false,
  stale = false,
  onConfirm,
  onCancel,
}: SendToSessionDialogProps) {
  const note = stale
    ? "The card updated this message. Check it again."
    : busy
      ? "Claude is still working on this turn. This message will queue and send next."
      : undefined;

  return (
    <ConfirmDialog
      body={
        <div className="flex min-w-0 flex-col gap-1.5">
          <div className="flex items-baseline justify-between gap-2">
            <span className="text-eyebrow font-medium text-subtle">Message</span>
            {stale ? (
              <span
                className="text-transcript-caption font-medium text-warning"
                data-slot="send-to-session-stale-meta"
              >
                Updated just now
              </span>
            ) : null}
          </div>
          <QuotedMessagePanel message={message} />
        </div>
      }
      cancelButtonProps={isPending ? { disabled: true } : undefined}
      cancelLabel="Cancel"
      className="sm:max-w-[500px]"
      confirmButtonProps={
        isPending
          ? {
              "aria-busy": true,
              className:
                "relative disabled:bg-primary disabled:text-primary-foreground",
            }
          : undefined
      }
      confirmLabel={
        <span className="relative inline-flex items-center justify-center">
          <span className={isPending ? "invisible" : undefined}>Send</span>
          {isPending ? (
            <span className="absolute inset-0 flex items-center justify-center">
              <Spinner aria-label="Sending…" className="size-3.5" />
            </span>
          ) : null}
        </span>
      }
      description={`From the ${sourceLabel} card. CompozyOS sends it as you.`}
      isPending={isPending}
      note={note}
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
