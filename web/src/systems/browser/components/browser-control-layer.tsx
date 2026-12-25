import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useState, type MouseEvent, type ReactNode, type Ref } from "react";
import { Button } from "@compozy/ui";

export interface BrowserControlLayerProps {
  agent: string;
  pending?: boolean;
  onTake: () => void;
  /** The element that receives the wheel of the page. */
  surface?: Ref<HTMLButtonElement>;
  /** Asks for the menu of the page. False when the page has none. */
  onMenu?: (event: MouseEvent<HTMLButtonElement>) => boolean;
  /** The agent's cursor. */
  children?: ReactNode;
  /** The place of the message when the layer mounts. */
  defaultPoint?: { x: number; y: number };
}

/**
 * Covers the page while an agent has control. It stops clicks and typing, and a click shows how
 * to take control at the pointer.
 */
export function BrowserControlLayer({
  agent,
  pending,
  onTake,
  surface,
  onMenu,
  children,
  defaultPoint,
}: BrowserControlLayerProps) {
  const locale = useLocale();

  const [asked, setAsked] = useState<{ x: number; y: number; keyboard?: boolean } | undefined>(
    defaultPoint
  );
  const close = () => setAsked(undefined);
  function askAtPointer(event: MouseEvent<HTMLButtonElement>) {
    const box = event.currentTarget.getBoundingClientRect();
    const keyboard = event.detail === 0 && event.type === "click";
    setAsked(
      keyboard
        ? { x: box.width / 2, y: box.height / 2, keyboard }
        : { x: event.clientX - box.left, y: event.clientY - box.top }
    );
  }
  return (
    <div
      className="pointer-events-auto absolute inset-0 z-10 overflow-hidden"
      data-slot="browser-control-layer"
    >
      <button
        ref={surface}
        type="button"
        aria-label={m.browser_agent_uses_this_page_show_how({ agent }, { locale })}
        className="absolute inset-0 cursor-not-allowed outline-none focus-visible:shadow-focus-inset"
        onKeyDown={event => {
          if (event.key !== "Escape" || !asked) return;
          event.stopPropagation();
          close();
        }}
        onClick={askAtPointer}
        onContextMenu={event => {
          event.preventDefault();
          if (onMenu?.(event)) close();
          else askAtPointer(event);
        }}
      />
      {children}
      {asked && (
        <div
          className="absolute z-20 flex w-max max-w-[min(20rem,calc(100%-1rem))] items-center gap-3 rounded-lg bg-elevated py-2 pr-2 pl-3 text-small-body shadow-pop"
          style={{
            left: `max(0.5rem, min(${asked.x}px, calc(100% - 20.5rem)))`,
            top: `max(0.5rem, min(${asked.y}px, calc(100% - 4rem)))`,
          }}
          onKeyDown={event => {
            if (event.key !== "Escape") return;
            event.stopPropagation();
            close();
          }}
        >
          <p role="status" className="min-w-0 flex-1 wrap-anywhere">
            {m.browser_agent_uses_this_page({ agent }, { locale })}
          </p>
          <Button size="sm" disabled={pending} autoFocus={asked.keyboard} onClick={onTake}>
            {m.browser_take_control({}, { locale })}
          </Button>
        </div>
      )}
    </div>
  );
}
