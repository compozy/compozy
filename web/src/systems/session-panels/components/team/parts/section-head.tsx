import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";
import type { LucideIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";

export interface SectionHeadProps {
  title: string;
  icon?: LucideIcon;
  count?: number;
  /** Amber icon and count: only for what waits for the user. */
  attention?: boolean;
  aside?: ReactNode;
}

/** The one section heading of the panel: an icon, a title, a count and one action. */
export function SectionHead({
  title,
  icon: Icon,
  count,
  attention = false,
  aside,
}: SectionHeadProps) {
  const locale = useLocale();
  return (
    <div className="flex min-h-7 items-center gap-2">
      {Icon ? (
        <Icon
          aria-hidden="true"
          className={cn("size-4 shrink-0", attention ? "text-attn" : "text-muted-foreground")}
        />
      ) : null}
      <h3 className="m-0 text-small-body font-medium text-fg-strong">{title}</h3>
      {count !== undefined ? (
        <span
          className={cn(
            "font-medium tabular-nums",
            attention
              ? "rounded-sm bg-attn-tint px-1.5 py-0.5 text-micro text-attn"
              : "text-meta text-subtle"
          )}
        >
          {count.toLocaleString(locale)}
        </span>
      ) : null}
      {aside ? (
        <span className="-mr-2.5 ml-auto flex shrink-0 items-center gap-1">{aside}</span>
      ) : null}
    </div>
  );
}
