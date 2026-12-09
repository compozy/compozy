/**
 * Daemon-owned extension provenance footer and HoverCard details for `ComponentBlockView`.
 * Supports optional `"Open in {source} ↗"` deep link on the right (`visualization-map-v2.md` §4).
 */
import { ArrowUpRight } from "@compozy/ui/icons";

import {
  CardFooter,
  HoverCard,
  HoverCardContent,
  HoverCardTrigger,
  Pill,
  Time,
} from "@compozy/ui";

import { ExtensionMark } from "./extension-mark";
import type { ComponentLiveState, ComponentProvenance } from "./types";

export function ProvenanceHoverCardContent({ provenance }: { provenance: ComponentProvenance }) {
  return (
    <HoverCardContent align="start" side="top">
      <div className="flex items-start gap-2.5">
        <ExtensionMark
          extensionId={provenance.extensionId}
          extensionTitle={provenance.extensionTitle}
          size="sm"
        />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className="truncate text-small-body font-medium text-fg-strong">
              {provenance.extensionTitle}
            </span>
            <span className="font-mono text-mono-id text-subtle tabular-nums">
              v{provenance.extensionVersion}
            </span>
          </div>
          <div className="mt-0.5 flex items-center gap-1.5">
            <Pill
              form="tint"
              size="xs"
              tone={provenance.status === "active" ? "success" : "neutral"}
            >
              {provenance.status === "active" ? <Pill.Dot size="sm" /> : null}
              {provenance.status === "active" ? "Active" : "Disabled"}
            </Pill>
            <span className="truncate font-mono text-mono-id text-faint">
              {provenance.componentId}
            </span>
          </div>
          {provenance.description ? (
            <p className="mt-2 mb-0 text-meta leading-4 text-muted-foreground">
              {provenance.description}
            </p>
          ) : null}
        </div>
      </div>
    </HoverCardContent>
  );
}

export function ProvenanceFooter({
  provenance,
  live,
}: {
  provenance: ComponentProvenance;
  live: ComponentLiveState;
}) {
  const freshness =
    live.status === "closed" ? (
      <span className="shrink-0 text-meta text-subtle tabular-nums">
        {live.updatedIso ? (
          <>
            Updated <Time iso={live.updatedIso} mode="relative" />
          </>
        ) : (
          live.updatedLabel
        )}
      </span>
    ) : null;

  const sourceLink = provenance.sourceUrl ? (
    <a
      className="inline-flex shrink-0 items-center gap-1 text-meta font-medium text-muted-foreground no-underline transition-colors duration-fast hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
      href={provenance.sourceUrl}
      rel="noreferrer noopener"
      target="_blank"
    >
      <span>Open in {provenance.sourceLabel ?? provenance.extensionTitle}</span>
      <ArrowUpRight aria-hidden="true" className="size-3.5" />
    </a>
  ) : null;

  const rightSlot =
    freshness || sourceLink ? (
      <div className="ml-auto flex shrink-0 items-center gap-3">
        {freshness}
        {sourceLink}
      </div>
    ) : null;

  if (provenance.status === "removed") {
    return (
      <CardFooter
        className="flex-wrap justify-between gap-x-3 gap-y-1 px-4 py-2.5 text-meta text-subtle"
        data-slot="component-block-footer"
      >
        <span className="inline-flex min-w-0 items-center gap-1.5">
          <ExtensionMark
            className="text-faint opacity-75"
            extensionId={provenance.extensionId}
            extensionTitle={provenance.extensionTitle}
            size="xs"
          />
          <span className="truncate">
            From{" "}
            <span className="font-medium text-muted-foreground">{provenance.extensionTitle}</span>{" "}
            <span className="text-faint">· removed</span>
          </span>
        </span>
        {rightSlot}
      </CardFooter>
    );
  }

  return (
    <CardFooter
      className="flex-wrap justify-between gap-x-3 gap-y-1 px-4 py-2.5 text-meta text-subtle"
      data-slot="component-block-footer"
    >
      <span className="inline-flex min-w-0 items-center gap-1.5">
        <ExtensionMark
          extensionId={provenance.extensionId}
          extensionTitle={provenance.extensionTitle}
          size="xs"
        />
        <span className="truncate">
          From{" "}
          <HoverCard>
            <HoverCardTrigger
              render={
                <span
                  className="cursor-default font-medium text-muted-foreground underline-offset-4 transition-colors duration-fast hover:text-fg hover:underline [@media(hover:none)]:pointer-events-none"
                  tabIndex={0}
                />
              }
            >
              {provenance.extensionTitle}
            </HoverCardTrigger>
            <ProvenanceHoverCardContent provenance={provenance} />
          </HoverCard>
        </span>
      </span>
      {rightSlot}
    </CardFooter>
  );
}
