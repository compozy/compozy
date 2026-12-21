import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button, type TerminalViewHandle } from "@compozy/ui";
import { ArrowDown } from "@compozy/ui/icons";
import { useEffect, useState, type RefObject } from "react";

export function TerminalScrollToBottom({
  handleRef,
}: {
  handleRef: RefObject<TerminalViewHandle | null>;
}) {
  const locale = useLocale();
  const [position, setPosition] = useState<"bottom" | "above" | "unread">("bottom");

  useEffect(() => {
    return handleRef.current?.onScrollPosition(({ atBottom, output }) => {
      setPosition(current => {
        if (atBottom) return "bottom";
        return output || current === "unread" ? "unread" : "above";
      });
    });
  }, [handleRef]);

  if (position === "bottom") return null;
  return (
    <Button
      type="button"
      variant="secondary"
      size="sm"
      className="absolute bottom-3 start-1/2 z-10 max-w-full -translate-x-1/2 rounded-pill shadow-pop"
      onClick={() => {
        handleRef.current?.scrollToBottom();
        handleRef.current?.focus();
      }}
    >
      <ArrowDown aria-hidden="true" />
      {position === "unread" ? (
        <>
          <span aria-hidden="true" className="size-1.5 rounded-full bg-terminal-cursor" />
          {m.terminal_scroll_to_new_output({}, { locale })}
        </>
      ) : (
        m.terminal_scroll_to_bottom({}, { locale })
      )}
    </Button>
  );
}
