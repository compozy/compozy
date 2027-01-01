/**
 * The session header's Terminal button, drawn from `@compozy/ui`. The product component
 * (`session-terminal-button.tsx`) reaches the terminal API through its summary helper, so a
 * prototype cannot import it. Classes, glyphs and behavior are the same.
 */
import type { ReactNode } from "react";

import {
  Button,
  Popover,
  PopoverContent,
  PopoverTrigger,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { SquareTerminal } from "@compozy/ui/icons";

export interface SessionTerminalsButtonProps {
  /** Live terminals. */
  count: number;
  mark: "input" | "running" | null;
  lines: readonly string[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  children: ReactNode;
}

export function SessionTerminalsButton({
  count,
  mark,
  lines,
  open,
  onOpenChange,
  children,
}: SessionTerminalsButtonProps) {
  const summary = count > 0 ? `${count} open` : null;
  return (
    <Popover onOpenChange={onOpenChange} open={open}>
      <Tooltip disabled={open}>
        <TooltipTrigger
          render={
            <PopoverTrigger
              render={
                <Button
                  aria-label={["Terminal", summary, ...lines].filter(Boolean).join(", ")}
                  className="shrink-0"
                  size={count > 0 || mark ? "sm" : "icon-sm"}
                  type="button"
                  variant="quiet"
                />
              }
            />
          }
        >
          <SquareTerminal aria-hidden="true" className="size-4" />
          {count > 0 ? <span className="text-micro tabular-nums">{count}</span> : null}
          {mark ? (
            <StateGlyph
              aria-hidden="true"
              size="sm"
              state={mark === "input" ? "attention" : "running"}
            />
          ) : null}
        </TooltipTrigger>
        <TooltipContent className="block max-w-72 whitespace-normal" side="bottom">
          <p className="font-medium">{["Terminal", summary].filter(Boolean).join(" · ")}</p>
          {lines.map(line => (
            <p className="text-micro text-muted-foreground" key={line}>
              {line}
            </p>
          ))}
        </TooltipContent>
      </Tooltip>
      <PopoverContent align="end" aria-label="Terminals" className="w-80 gap-1 p-1">
        {children}
      </PopoverContent>
    </Popover>
  );
}
