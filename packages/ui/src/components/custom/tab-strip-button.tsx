"use client";

import * as React from "react";

import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { openMenuFromKeyboard, TabStripContext, TOOLTIP_DELAY } from "./hooks/use-tab-strip";

export interface TabButtonProps {
  value: string;
  label: string;
  active: boolean;
  pinned: boolean;
  tooltip?: React.ReactNode;
  onSelect: () => void;
  onClose?: () => void;
  /** What the tab shows. */
  children: React.ReactNode;
}

/** The `tab` itself: its role, its place in the keyboard order and its keys. */
export function TabButton({
  value,
  label,
  active,
  pinned,
  tooltip,
  onSelect,
  onClose,
  children,
}: TabButtonProps) {
  const { tabStop, tabId, panelId } = React.use(TabStripContext);

  const handleKeyDown = (event: React.KeyboardEvent<HTMLElement>) => {
    if (openMenuFromKeyboard(event)) return;
    if (!onClose || (event.key !== "Delete" && event.key !== "Backspace")) return;
    event.preventDefault();
    onClose();
  };
  const handleAuxClick = (event: React.MouseEvent) => {
    if (event.button !== 1 || pinned || !onClose) return;
    event.preventDefault();
    onClose();
  };

  return (
    <Tooltip>
      <TooltipTrigger
        id={tabId(value)}
        delay={TOOLTIP_DELAY}
        render={
          <button
            type="button"
            role="tab"
            aria-label={label}
            aria-selected={active}
            aria-controls={active ? panelId : undefined}
            data-tab-strip-stop={value}
            tabIndex={tabStop === value ? 0 : -1}
            className={cn(
              "flex h-full min-w-0 flex-1 items-center gap-2 rounded-[inherit] text-start outline-none",
              pinned ? "justify-center" : "px-2"
            )}
            onClick={onSelect}
            onKeyDown={handleKeyDown}
            onAuxClick={handleAuxClick}
          />
        }
      >
        {children}
      </TooltipTrigger>
      {tooltip ? (
        <TooltipContent side="bottom" className="block max-w-72 space-y-0.5">
          {tooltip}
        </TooltipContent>
      ) : null}
    </Tooltip>
  );
}
