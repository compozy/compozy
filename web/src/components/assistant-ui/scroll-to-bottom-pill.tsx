import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { ArrowDown } from "@compozy/ui/icons";

import { cn } from "@/lib/utils";

/**
 * Floating scroll-to-bottom affordance: a neutral `size-8` disc (no
 * glass/backdrop-blur) that fades + drifts in with the shared disclosure
 * motion and stays mounted so its exit animates too.
 */
export function ScrollToBottomPill({
  visible,
  onClick,
}: {
  visible: boolean;
  onClick: () => void;
}) {
  const locale = useLocale();

  return (
    <div
      className={cn(
        "pointer-events-none absolute inset-x-0 bottom-3 z-20 flex justify-center",
        "transition-[transform,opacity] duration-base ease-out motion-reduce:transition-none",
        visible ? "translate-y-0 opacity-100" : "translate-y-1 opacity-0"
      )}
      aria-hidden={!visible}
    >
      <button
        type="button"
        data-testid="scroll-to-bottom-pill"
        data-visible={visible}
        aria-label={m.web_chat_scroll_to_latest({}, { locale })}
        disabled={!visible}
        onClick={onClick}
        tabIndex={visible ? 0 : -1}
        className={cn(
          "flex size-8 items-center justify-center rounded-full",
          "bg-popover text-muted-foreground shadow-pop",
          "transition-colors hover:bg-surface-2 hover:text-fg",
          "focus-visible:shadow-focus-ring focus-visible:outline-none",
          visible ? "pointer-events-auto" : "pointer-events-none"
        )}
      >
        <ArrowDown className="size-3.5" aria-hidden="true" />
      </button>
    </div>
  );
}
