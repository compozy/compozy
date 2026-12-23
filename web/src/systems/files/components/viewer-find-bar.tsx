import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { KeyboardEvent } from "react";
import { useEffect, useRef } from "react";

import {
  Button,
  InputGroup,
  InputGroupInput,
  Kbd,
  Toggle,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { CaseSensitive, ChevronDown, ChevronUp, X } from "@compozy/ui/icons";

import { cn } from "@/lib/utils";

import type { UseViewerFindResult } from "../hooks/use-viewer-find";
import { findCountLabel } from "../lib/find-in-text";

export function BarAction({
  label,
  shortcut,
  onClick,
  disabled,
  children,
}: {
  label: string;
  shortcut: string;
  onClick: () => void;
  disabled?: boolean;
  children: React.ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-sm"
            aria-label={label}
            disabled={disabled}
            onClick={onClick}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>
        {label} <Kbd>{shortcut}</Kbd>
      </TooltipContent>
    </Tooltip>
  );
}

export interface ViewerFindBarProps {
  find: UseViewerFindResult;
  /** The viewer holds only the first 1 MB of the file (US-015.EC-1). */
  truncated: boolean;
  onClose: () => void;
}

/** Find in file (`_uiux.md` S13), inline in narrow panes so the bar cannot cover the active line. */
export function ViewerFindBar({ find, truncated, onClose }: ViewerFindBarProps) {
  const locale = useLocale();

  const inputRef = useRef<HTMLInputElement | null>(null);
  // Only an explicit open (Cmd/Ctrl+F) takes focus. A bar seeded by a Search open leaves focus
  // in the results list, so ↑/↓ keep stepping through matches (US-014.AC-4).
  useEffect(() => {
    if (find.focusToken === 0) return;
    inputRef.current?.focus();
    inputRef.current?.select();
  }, [find.focusToken]);

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter" || event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      if (event.key === "ArrowUp" || (event.key === "Enter" && event.shiftKey)) find.previous();
      else find.next();
    } else if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      onClose();
    }
  };
  const label = findCountLabel(find, locale);
  const missing = find.query !== "" && (find.matches.length === 0 || find.active === null);

  return (
    <div className="@container/viewer relative z-10 shrink-0">
      <search
        aria-label={m.files_find_in_file({}, { locale })}
        data-testid="viewer-find-bar"
        className="@container/find flex w-full flex-col gap-1 border-b border-line bg-popover p-1 @md/viewer:absolute @md/viewer:top-2 @md/viewer:end-3 @md/viewer:w-96 @md/viewer:rounded-md @md/viewer:border @md/viewer:shadow-pop"
      >
        <div className="flex flex-wrap items-center gap-0.5">
          <InputGroup className="h-control-compact min-w-0 flex-1 @max-xs/find:basis-full">
            <InputGroupInput
              ref={inputRef}
              dir="auto"
              aria-label={m.files_find({}, { locale })}
              placeholder={m.files_find({}, { locale })}
              value={find.query}
              aria-invalid={missing || undefined}
              onChange={event => find.setQuery(event.target.value)}
              onKeyDown={onKeyDown}
              data-testid="viewer-find-input"
            />
          </InputGroup>
          <span
            className={cn(
              "me-auto px-1 text-xs tabular-nums",
              missing ? "text-destructive" : "text-muted-foreground"
            )}
            aria-live="polite"
            data-testid="viewer-find-count"
          >
            <bdi dir="ltr">{label}</bdi>
          </span>
          <Tooltip>
            <TooltipTrigger
              render={
                <Toggle
                  size="sm"
                  aria-label={m.files_match_case({}, { locale })}
                  pressed={find.matchCase}
                  onPressedChange={find.setMatchCase}
                  className="h-6 min-w-6 rounded-xxs px-1"
                />
              }
            >
              <CaseSensitive aria-hidden className="size-3.5" />
            </TooltipTrigger>
            <TooltipContent>{m.files_match_case({}, { locale })}</TooltipContent>
          </Tooltip>
          <BarAction
            label={m.files_previous_match({}, { locale })}
            shortcut="Shift+Enter"
            onClick={find.previous}
            disabled={find.matches.length === 0}
          >
            <ChevronUp aria-hidden className="size-3.5" />
          </BarAction>
          <BarAction
            label={m.files_next_match({}, { locale })}
            shortcut="Enter"
            onClick={find.next}
            disabled={find.matches.length === 0}
          >
            <ChevronDown aria-hidden className="size-3.5" />
          </BarAction>
          <BarAction label={m.files_close_find({}, { locale })} shortcut="Esc" onClick={onClose}>
            <X aria-hidden className="size-3.5" />
          </BarAction>
        </div>
        {truncated ? (
          <p className="px-1.5 text-xs text-muted-foreground" data-testid="viewer-find-truncated">
            {m.files_searching_the_first_1_mb({}, { locale })}
          </p>
        ) : null}
      </search>
    </div>
  );
}
