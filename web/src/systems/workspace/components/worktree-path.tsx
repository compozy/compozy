import { Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { contractHomePath } from "../lib/display-path";

export interface WorktreePathProps extends Omit<React.ComponentProps<"span">, "children"> {
  /** Absolute checkout path. The tooltip always carries the full string. */
  path: string;
  /** Show the complete target in confirmations, including on touch screens. */
  wrap?: boolean;
  /** Disable the extra tab stop when an interactive ancestor already owns focus. */
  focusable?: boolean;
  /** When set, home-rooted paths display `~`-contracted; the tooltip stays absolute. */
  userHomeDir?: string;
}

/**
 * Nest rows keep one line. Confirmations can show the entire path so two targets
 * with the same prefix remain distinguishable by touch.
 */
export function WorktreePath({
  path,
  wrap = false,
  focusable = true,
  userHomeDir,
  className,
  ...props
}: WorktreePathProps) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            data-slot="worktree-path"
            dir="ltr"
            className={cn(
              "block min-w-0 w-full max-w-full font-mono [:dir(rtl)>&]:text-right",
              wrap
                ? "text-mono-id wrap-anywhere whitespace-normal text-muted-foreground"
                : "truncate text-micro text-faint",
              focusable && "rounded-xs focus-visible:outline-none focus-visible:shadow-focus-ring",
              className
            )}
            tabIndex={focusable ? 0 : undefined}
            {...props}
          >
            {contractHomePath(path, userHomeDir)}
          </span>
        }
      />
      <TooltipContent dir="ltr" className="max-w-xs break-all font-mono">
        {path}
      </TooltipContent>
    </Tooltip>
  );
}
