/** Providers with no usage to show, folded in one group at the end of the list. */
import { ChevronRight } from "@compozy/ui/icons";

import { Button, Collapsible, CollapsibleContent, CollapsibleTrigger, KindIcon } from "@compozy/ui";

import { providerName, type QuietProvider } from "./model";

export function QuietProviders({ providers }: { providers: readonly QuietProvider[] }) {
  if (providers.length === 0) return null;
  const label =
    providers.length === 1
      ? "1 provider without usage data"
      : `${providers.length} providers without usage data`;
  return (
    <Collapsible className="border-t border-line">
      <CollapsibleTrigger className="group/quiet flex min-h-11 w-full items-center justify-between gap-3 px-4 text-start text-meta text-muted-foreground transition-colors duration-fast hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-inset focus-visible:outline-none">
        {label}
        <ChevronRight
          aria-hidden="true"
          className="size-3.5 shrink-0 text-subtle duration-base ease-out group-data-panel-open/quiet:rotate-90 app-motion-safe:transition-transform"
        />
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ul aria-label={label} className="flex flex-col pb-2">
          {providers.map(({ provider, reason, settings }) => (
            <li className="flex min-h-11 items-center gap-3 px-4 py-1.5" key={provider}>
              <KindIcon aria-hidden="true" className="size-5.5" kind={provider} tone="muted" />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-small-body text-fg">{providerName(provider)}</span>
                <span className="text-meta text-pretty text-muted-foreground">{reason}</span>
              </span>
              {settings ? (
                <Button size="sm" variant="quiet">
                  Open settings
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      </CollapsibleContent>
    </Collapsible>
  );
}
