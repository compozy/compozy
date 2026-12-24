import { Disclosure } from "@compozy/ui";
import type { LucideIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";

export interface FoldProps {
  title: string;
  icon?: LucideIcon;
  /** What the closed fold holds, in a few words. */
  hint?: string;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  children: ReactNode;
}

/** A closed secondary section: icon and title at the start, a short summary at the end. */
export function Fold({ title, icon: Icon, hint, defaultOpen, onOpenChange, children }: FoldProps) {
  return (
    <Disclosure
      defaultOpen={defaultOpen}
      label={
        <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
          <span className="flex shrink-0 items-center gap-2 text-small-body font-medium text-fg-2">
            {Icon ? (
              <Icon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            ) : null}
            {title}
          </span>
          {hint ? (
            <span className="min-w-0 truncate text-meta font-normal text-subtle">{hint}</span>
          ) : null}
        </span>
      }
      onOpenChange={onOpenChange}
      size="md"
      variant="framed"
    >
      {children}
    </Disclosure>
  );
}
