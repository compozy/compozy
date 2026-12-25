import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * Daemon-owned provenance for `ComponentBlock`: the "From {extension}" footer, its hover card,
 * the freshness line of a closed live block, and an optional "Open in {source}" link.
 * The extension never sets these values.
 */
import type { ReactNode } from "react";

import { ArrowUpRight, Blocks } from "../../../icons";
import { cn } from "../../../lib/utils";
import { CardFooter } from "../../card";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "../../hover-card";
import { Pill } from "../pill";
import { isHttpsUrl } from "./block-utils";
import type { ComponentLiveState, ComponentProvenance } from "./types";

const FOOTER_CLASS = "flex-wrap justify-between gap-x-3 gap-y-1 px-4 py-2.5 text-meta text-subtle";

/** The extension mark, or a neutral blocks glyph when the host has none. */
export function ProvenanceMark({
  provenance,
  className,
}: {
  provenance: ComponentProvenance;
  className?: string;
}) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "inline-flex size-3.5 shrink-0 items-center justify-center text-muted-foreground [&>svg]:size-full",
        className
      )}
    >
      {provenance.mark ?? <Blocks />}
    </span>
  );
}

/**
 * The 20 px mark of a nested extension render. It names the extension and opens the provenance
 * hover card, except for a removed extension.
 */
export function NestedProvenanceMark({
  provenance,
  children,
}: {
  provenance: ComponentProvenance;
  children: ReactNode;
}) {
  const locale = useLocale();
  const label = m.ui_content_from({ extensionTitle: provenance.extensionTitle }, { locale });
  if (provenance.status === "removed") {
    return (
      <span
        aria-label={label}
        className="flex size-5 shrink-0 items-center justify-center text-muted-foreground"
        role="img"
        title={label}
      >
        {children}
      </span>
    );
  }
  return (
    <HoverCard>
      <HoverCardTrigger
        render={
          <span
            aria-label={label}
            className="flex size-5 shrink-0 cursor-default items-center justify-center rounded-xs text-muted-foreground transition-colors duration-fast hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
            role="img"
            tabIndex={0}
            title={label}
          />
        }
      >
        {children}
      </HoverCardTrigger>
      <ProvenanceHoverCardContent provenance={provenance} />
    </HoverCard>
  );
}

export function ProvenanceHoverCardContent({ provenance }: { provenance: ComponentProvenance }) {
  const locale = useLocale();
  const active = (provenance.status ?? "active") === "active";
  return (
    <HoverCardContent align="start" side="top">
      <div className="flex items-start gap-2.5">
        <span className="inline-flex size-(--size-catalog-logo) shrink-0 items-center justify-center rounded-sm bg-surface-2 text-fg">
          <ProvenanceMark provenance={provenance} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className="truncate text-small-body font-medium text-fg-strong">
              {provenance.extensionTitle}
            </span>
            {provenance.version ? (
              <span className="font-mono text-mono-id text-subtle tabular-nums">
                v{provenance.version}
              </span>
            ) : null}
          </div>
          <div className="mt-0.5 flex items-center gap-1.5">
            <Pill form="tint" size="xs" tone={active ? "success" : "neutral"}>
              {active ? <Pill.Dot size="sm" /> : null}
              {active ? m.ui_content_active({}, { locale }) : m.ui_content_disabled({}, { locale })}
            </Pill>
            {provenance.componentId ? (
              <span className="truncate font-mono text-mono-id text-faint">
                {provenance.componentId}
              </span>
            ) : null}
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

function FooterRight({
  provenance,
  live,
}: {
  provenance?: ComponentProvenance;
  live: ComponentLiveState;
}) {
  const locale = useLocale();
  const freshness =
    live.status === "closed" ? (
      <span className="shrink-0 text-meta text-subtle tabular-nums">{live.updatedLabel}</span>
    ) : null;
  const sourceLink =
    provenance && isHttpsUrl(provenance.sourceUrl) ? (
      <a
        className="inline-flex shrink-0 items-center gap-1 text-meta font-medium text-muted-foreground no-underline transition-colors duration-fast hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
        href={provenance.sourceUrl}
        rel="noreferrer noopener"
        target="_blank"
      >
        <span>
          {m.ui_content_open_in({}, { locale })}{" "}
          {provenance.sourceLabel ?? provenance.extensionTitle}
        </span>
        <ArrowUpRight aria-hidden="true" className="size-3.5" />
      </a>
    ) : null;
  if (!freshness && !sourceLink) return null;
  return (
    <div className="ml-auto flex shrink-0 items-center gap-3">
      {freshness}
      {sourceLink}
    </div>
  );
}

/**
 * The provenance footer. With host provenance it reads "From {extension}" with a hover card.
 * Without it, it shows the daemon's `block.footer` text.
 */
export function ProvenanceFooter({
  provenance,
  footer,
  live,
}: {
  provenance?: ComponentProvenance;
  footer?: string;
  live: ComponentLiveState;
}) {
  const locale = useLocale();
  let source: ReactNode = null;
  if (provenance && provenance.status === "removed") {
    source = (
      <span className="inline-flex min-w-0 items-center gap-1.5">
        <ProvenanceMark className="text-faint opacity-75" provenance={provenance} />
        <span className="truncate">
          {m.ui_content_from_2({}, { locale })}{" "}
          <span className="font-medium text-muted-foreground">{provenance.extensionTitle}</span>{" "}
          <span className="text-faint">{m.ui_content_removed({}, { locale })}</span>
        </span>
      </span>
    );
  } else if (provenance) {
    source = (
      <span className="inline-flex min-w-0 items-center gap-1.5">
        <ProvenanceMark provenance={provenance} />
        <span className="truncate">
          {m.ui_content_from_2({}, { locale })}{" "}
          <HoverCard>
            <HoverCardTrigger
              render={
                <button
                  className="inline cursor-default rounded-xxs font-medium text-muted-foreground underline-offset-4 transition-colors duration-fast hover:text-fg hover:underline focus-visible:shadow-focus-ring focus-visible:outline-none [@media(hover:none)]:pointer-events-none"
                  type="button"
                />
              }
            >
              {provenance.extensionTitle}
            </HoverCardTrigger>
            <ProvenanceHoverCardContent provenance={provenance} />
          </HoverCard>
        </span>
      </span>
    );
  } else if (footer?.trim()) {
    source = <span className="min-w-0 truncate">{footer.trim()}</span>;
  }
  const right = <FooterRight live={live} provenance={provenance} />;
  if (!source && live.status !== "closed" && !(provenance && isHttpsUrl(provenance.sourceUrl)))
    return null;

  return (
    <CardFooter className={FOOTER_CLASS} data-slot="component-block-footer">
      {source}
      {right}
    </CardFooter>
  );
}
