import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  KindIcon,
  providerKindIconRegistry,
} from "@compozy/ui";

import { describeProviderUsageStatus, type ProviderUsageRowAction } from "../lib/status";
import { quietGroupLabel, signInName, type ProviderUsageRowModel } from "../lib/view-model";

export interface ProviderUsageQuietProvidersProps {
  rows: readonly ProviderUsageRowModel[];
  now: number;
  isMacHost: boolean;
  onAction?: (providerId: string, action: ProviderUsageRowAction) => void;
}

/**
 * Providers with nothing to measure (unsupported, turned off), folded into one trailing group,
 * closed at first. Each says its reason and, when the daemon names one, the fix.
 */
export function ProviderUsageQuietProviders({
  rows,
  now,
  isMacHost,
  onAction,
}: ProviderUsageQuietProvidersProps) {
  const locale = useLocale();
  if (rows.length === 0) return null;
  const label = quietGroupLabel(rows.length, locale);
  return (
    <Collapsible className="border-t border-line" data-slot="provider-usage-quiet-group">
      <CollapsibleTrigger className="group/quiet flex min-h-11 w-full items-center justify-between gap-3 px-4 text-start text-meta text-muted-foreground transition-colors duration-fast hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-inset focus-visible:outline-none">
        {label}
        <ChevronRight
          aria-hidden="true"
          className="size-3.5 shrink-0 text-subtle duration-base ease-out group-data-panel-open/quiet:rotate-90 app-motion-safe:transition-transform"
        />
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ul aria-label={label} className="flex flex-col pb-2">
          {rows.map(row => {
            const status = describeProviderUsageStatus(row.target, { now, isMacHost }, locale);
            const action = status?.action;
            const name = signInName(row);
            return (
              <li
                className="flex min-h-11 items-center gap-3 px-4 py-1.5"
                data-provider={row.providerId}
                data-status={row.target.status}
                key={row.id}
              >
                <KindIcon
                  aria-hidden="true"
                  className="size-5.5"
                  kind={row.family}
                  registry={providerKindIconRegistry}
                  tone="muted"
                />
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate text-small-body text-fg">{name}</span>
                  <span className="text-meta text-pretty wrap-anywhere text-muted-foreground">
                    {status?.text}
                  </span>
                </span>
                {action && onAction ? (
                  <Button
                    aria-label={`${action.label}, ${name}`}
                    onClick={() => onAction(row.providerId, action.kind)}
                    size="sm"
                    variant="quiet"
                  >
                    {action.label}
                  </Button>
                ) : null}
              </li>
            );
          })}
        </ul>
      </CollapsibleContent>
    </Collapsible>
  );
}
