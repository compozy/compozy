import type { ComponentProps, ComponentType, ReactNode } from "react";

import { cn } from "@/lib/utils";
import { Empty, Section } from "@compozy/ui";

export interface CatalogEmptyStateProps extends Omit<ComponentProps<"div">, "children" | "title"> {
  /** Neutral secondary action under the intro (e.g. "Create from scratch"). */
  action?: ReactNode;
  /** Intro glyph — rendered muted inside the bordered square, never accent. */
  icon: ComponentType<{ className?: string }>;
  /** Optional suggestions/templates panel; compose it with CatalogEmptyPanel. */
  panel?: ReactNode;
  /** Optional one-line object definition under the title. */
  support?: string;
  title: ReactNode;
}

/**
 * Shared zero-inventory composition for the Jobs, Triggers, and Tasks
 * catalogs: a quiet centered intro above an optional panel, in one centered
 * 720px column. Pages vary only icon, title, support line, action, and panel
 * content — the structure stays identical.
 */
export function CatalogEmptyState({
  action,
  className,
  icon: Icon,
  panel,
  support,
  title,
  ...props
}: CatalogEmptyStateProps) {
  return (
    <div
      className={cn(
        "@container/empty-catalog flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto",
        className
      )}
      {...props}
    >
      <div className="m-auto flex w-full min-w-0 max-w-180 flex-col gap-4 px-3 py-4 @md/empty-catalog:gap-5.5 @md/empty-catalog:px-6 @md/empty-catalog:py-7">
        <Empty
          action={action}
          description={support}
          fill={false}
          icon={
            <span
              aria-hidden="true"
              className="flex size-full items-center justify-center rounded-lg bg-card text-muted-foreground shadow-card"
            >
              <Icon className="size-4" />
            </span>
          }
          title={title}
        />
        {panel}
      </div>
    </div>
  );
}

export interface CatalogEmptyPanelProps extends ComponentProps<"section"> {
  count?: number | string;
  /** Optional strip under the rows (e.g. the CLI alternative). */
  footer?: ReactNode;
  label: ReactNode;
  /** At most one short muted line under the panel eyebrow. */
  note?: ReactNode;
}

/**
 * The one panel treatment of the zero-inventory state: a card surface
 * (card fill + card shadow), eyebrow header with count plus at most one muted
 * note, and rule-separated disclosure rows.
 */
export function CatalogEmptyPanel({
  children,
  className,
  count,
  footer,
  label,
  note,
  ...props
}: CatalogEmptyPanelProps) {
  return (
    <Section
      bodyClassName="min-h-0"
      bordered
      className={cn("gap-0 overflow-hidden rounded-lg bg-card shadow-card", className)}
      count={count}
      headClassName="px-4 pt-3.5 pb-3"
      label={label}
      note={note}
      {...props}
    >
      {children}
      {footer ? (
        <footer className="flex min-w-0 flex-wrap items-center gap-2 wrap-anywhere border-t border-line px-4 py-2.5 text-form-hint text-subtle">
          {footer}
        </footer>
      ) : null}
    </Section>
  );
}
