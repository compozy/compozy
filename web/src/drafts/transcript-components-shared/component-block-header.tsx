/**
 * Card header for `ComponentBlockView`: source mark, title, scope sentence with the optional
 * `from <tool>` attribution, and the live and status badges on the right.
 */
import { CardAction, CardDescription, CardHeader, CardTitle, LiveBadge, cn } from "@compozy/ui";

import { ExtensionMark, TranscriptTokenIcon } from "./extension-mark";
import { BadgeNodeView } from "./node-primitives";
import type { CardNode, ComponentLiveState, ComponentProvenance } from "./types";

function isLiveHeader(live: ComponentLiveState): boolean {
  return live.status === "connected" || live.status === "paused";
}

function CardHeaderMark({
  icon,
  provenance,
}: {
  icon?: CardNode["props"]["icon"];
  provenance?: ComponentProvenance;
}) {
  if (icon) {
    return (
      <span className="mt-0.5 flex size-5 shrink-0 items-center justify-center text-muted-foreground">
        <TranscriptTokenIcon className="size-5" token={icon} />
      </span>
    );
  }
  if (!provenance) return null;
  return (
    <span className="mt-0.5 flex size-5 shrink-0 items-center justify-center">
      <ExtensionMark
        extensionId={provenance.extensionId}
        extensionTitle={provenance.extensionTitle}
        size="md"
      />
    </span>
  );
}

function CardHeaderDescription({
  subtitle,
  sourceToolName,
}: {
  subtitle?: string;
  sourceToolName?: string;
}) {
  return (
    <CardDescription className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-meta leading-4 text-muted-foreground">
      {subtitle ? <span className="min-w-0 [overflow-wrap:anywhere]">{subtitle}</span> : null}
      {subtitle && sourceToolName ? (
        <span aria-hidden="true" className="text-faint">
          ·
        </span>
      ) : null}
      {sourceToolName ? (
        <span className="inline-flex items-center gap-1 text-transcript-caption text-subtle">
          from{" "}
          <code className="font-mono text-mono-id text-muted-foreground">{sourceToolName}</code>
        </span>
      ) : null}
    </CardDescription>
  );
}

function LiveHeaderBadge({ live }: { live: ComponentLiveState }) {
  if (live.status === "connected") return <LiveBadge label="Live" pulse tone="success" />;
  if (live.status === "paused") {
    return <LiveBadge label="Live updates paused" pulse={false} tone="neutral" />;
  }
  return null;
}

function CardHeaderAction({
  badge,
  live,
  indented,
}: {
  badge?: CardNode["props"]["badge"];
  live: ComponentLiveState;
  indented: boolean;
}) {
  return (
    <CardAction
      className={cn(
        "col-start-1 row-span-1 row-start-2 flex min-w-0 max-w-full flex-wrap items-center gap-2 justify-self-start pt-1.5 @[380px]/card:col-start-2 @[380px]/card:row-span-2 @[380px]/card:row-start-1 @[380px]/card:justify-self-end @[380px]/card:pt-0.5",
        indented && "pl-7.5 @[380px]/card:pl-0"
      )}
    >
      <LiveHeaderBadge live={live} />
      {badge ? <BadgeNodeView label={badge.label} tone={badge.tone} /> : null}
    </CardAction>
  );
}

export function ComponentBlockHeader({
  props,
  live,
  provenance,
}: {
  props: CardNode["props"];
  live: ComponentLiveState;
  provenance?: ComponentProvenance;
}) {
  const { title, subtitle, icon, badge } = props;
  const sourceToolName = provenance?.sourceToolName;
  return (
    <CardHeader className="grid-cols-1 gap-x-3 gap-y-0.5 px-4 has-data-[slot=card-action]:grid-cols-1 @[380px]/card:has-data-[slot=card-action]:grid-cols-[1fr_auto]">
      <div className="flex min-w-0 items-start gap-2.5">
        <CardHeaderMark icon={icon} provenance={provenance} />
        <div className="grid min-w-0 flex-1 gap-0.5">
          {title ? (
            <CardTitle className="text-item-title leading-5 font-medium tracking-normal text-fg-strong [overflow-wrap:anywhere]">
              {title}
            </CardTitle>
          ) : null}
          {subtitle || sourceToolName ? (
            <CardHeaderDescription sourceToolName={sourceToolName} subtitle={subtitle} />
          ) : null}
        </div>
      </div>
      {badge || isLiveHeader(live) ? (
        <CardHeaderAction badge={badge} indented={Boolean(icon || provenance)} live={live} />
      ) : null}
    </CardHeader>
  );
}
