import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";

import { cn, StateGlyph, Time } from "@compozy/ui";

import { describeQuietChecks } from "../../lib/automation-check-results";
import type { AutomationQuietChecks, AutomationRunView } from "../../lib/automation-run-model";
import { WorkspaceBadge } from "@/systems/workspace";
import { RUN_ITEM_GRID, RUN_ROW_GRID, RUN_ROW_RESULT } from "./automation-run-list-classes";

interface AutomationQuietRunProps extends Omit<ComponentProps<"li">, "children"> {
  view: AutomationRunView;
  quiet: AutomationQuietChecks;
}

/** Many checks that found nothing take one line. There is nothing to open. */
export function AutomationQuietRun({ view, quiet, className, ...props }: AutomationQuietRunProps) {
  const locale = useLocale();
  return (
    <li
      className={cn(RUN_ITEM_GRID, "border-t border-line-soft first:border-t-0", className)}
      data-testid={`automation-run-quiet-${view.id}`}
      {...props}
    >
      <div className={cn(RUN_ROW_GRID, "text-small-body text-subtle")}>
        <span className="inline-flex min-w-0 items-center gap-1.5" data-state={view.glyph}>
          <StateGlyph state={view.glyph} />
          <span className="wrap-anywhere">{view.statusLabel}</span>
        </span>
        <span className={cn(RUN_ROW_RESULT, "flex min-w-0 items-center gap-1.5")}>
          {view.project ? (
            <WorkspaceBadge className="max-w-[40%] shrink" identity={view.project} />
          ) : null}
          <span className="min-w-0 text-pretty">{describeQuietChecks(quiet, locale)}</span>
        </span>
        <span aria-hidden="true" />
        <span className="text-end text-meta whitespace-nowrap tabular-nums">
          {view.at ? <Time iso={view.at} /> : "—"}
        </span>
      </div>
    </li>
  );
}
