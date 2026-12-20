import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, Kbd, SearchInput, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { ChevronDown, ChevronUp, X } from "@compozy/ui/icons";
import { useBrowserFindBar } from "../hooks/use-browser-find-bar";
import type { BrowserScope } from "../types";

export function BrowserFindBar({
  scope,
  tabId,
  onClose,
}: {
  scope: BrowserScope;
  tabId: string;
  onClose: () => void;
}) {
  const find = useBrowserFindBar(scope, tabId);
  return <BrowserFindView {...find} onClose={onClose} />;
}

export function BrowserFindView({
  text,
  result,
  busy,
  onChange,
  onMove,
  onClose,
}: {
  text: string;
  result?: string;
  busy?: boolean;
  onChange: (value: string) => void;
  onMove: (delta: number) => void;
  onClose: () => void;
}) {
  const locale = useLocale();

  const disabled = !text.trim() || busy;
  return (
    <div className="absolute top-2 right-3 z-20 flex max-w-full items-center gap-1 rounded-md border border-line bg-popover p-2 shadow-pop">
      <SearchInput
        autoFocus
        aria-label={m.browser_find_on_page({}, { locale })}
        value={text}
        onChange={onChange}
        onKeyDown={event => {
          if (event.nativeEvent.isComposing) return;
          if (event.key === "Escape") onClose();
          if (event.key === "Enter" && !disabled) onMove(event.shiftKey ? -1 : 1);
        }}
      />
      <span role="status" className="shrink-0 text-meta text-muted-foreground tabular-nums">
        {result}
      </span>
      {[
        {
          label: m.browser_previous_match({}, { locale }),
          shortcut: "⇧Enter",
          icon: ChevronUp,
          run: () => onMove(-1),
          disabled,
        },
        {
          label: m.browser_next_match({}, { locale }),
          shortcut: "Enter",
          icon: ChevronDown,
          run: () => onMove(1),
          disabled,
        },
        {
          label: m.browser_close_find_bar({}, { locale }),
          shortcut: "Esc",
          icon: X,
          run: onClose,
          disabled: false,
        },
      ].map(({ label, shortcut, icon: Icon, run, disabled: inactive }) => (
        <Tooltip key={label}>
          <TooltipTrigger
            render={
              <Button
                variant="quiet"
                size="icon-sm"
                aria-label={label}
                onClick={run}
                disabled={inactive}
              />
            }
          >
            <Icon />
          </TooltipTrigger>
          <TooltipContent>
            {label}
            <Kbd>{shortcut}</Kbd>
          </TooltipContent>
        </Tooltip>
      ))}
    </div>
  );
}
