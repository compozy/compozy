import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `ComponentBlock`: the one session-agnostic renderer for `TranscriptBlock v1`.
 *
 * Hierarchy and density: 16 px card padding and section gap, capped at 640 px. The header has a
 * 20 px mark, a 14 px/500 title, a muted scope line, and the status badge on the right (it wraps
 * under the title below 380 px). Nested cards render as hairline sections.
 * Calm defaults: a snapshot renders without motion and live updates swap in place.
 */
import { useState, type ReactNode } from "react";

import { cn } from "../../../lib/utils";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "../../card";
import { LiveBadge } from "../live-badge";
import {
  BlockActionsContext,
  blockActionsValue,
  BlockDraftContext,
  BlockSourcesContext,
} from "./block-context";
import { BlockIcon } from "./block-icon";
import { ComponentBlockBoundary } from "./component-block-boundary";
import { BlockChildren, BlockNodeView } from "./component-block-node";
import { childNodes, findDraft, findSources } from "./component-block-tree";
import { BadgeNodeView } from "./nodes/badge-node";
import { ProvenanceFooter } from "./provenance-footer";
import type {
  BlockIconToken,
  CardNode,
  ComponentBlockActionProps,
  ComponentLiveState,
  ComponentProvenance,
  TranscriptBlock,
} from "./types";

export interface ComponentBlockProps extends ComponentBlockActionProps {
  block: TranscriptBlock;
  /** Host-resolved provenance. Without it, the footer shows `block.footer`. */
  provenance?: ComponentProvenance;
  live?: ComponentLiveState;
  className?: string;
}

const LIVE_IDLE: ComponentLiveState = { status: "none" };

function liveStatusBadge(live: ComponentLiveState, locale: Locale): ReactNode {
  if (live.status === "connected")
    return <LiveBadge label={m.ui_content_live({}, { locale })} pulse tone="success" />;
  if (live.status === "paused") {
    return (
      <LiveBadge
        label={m.ui_content_live_updates_paused({}, { locale })}
        pulse={false}
        tone="neutral"
      />
    );
  }
  return null;
}

function headerMark(icon: BlockIconToken | undefined, provenanceMark: ReactNode): ReactNode {
  if (icon) return <BlockIcon className="size-5" token={icon} />;
  if (provenanceMark) {
    return <span className="inline-flex size-5 [&>svg]:size-full">{provenanceMark}</span>;
  }
  return null;
}

function CardHeaderLines({
  title,
  subtitle,
  toolName,
}: {
  title?: string;
  subtitle?: string;
  toolName?: string;
}) {
  const locale = useLocale();
  return (
    <div className="grid min-w-0 flex-1 gap-0.5">
      {title ? (
        <CardTitle className="text-item-title leading-5 font-medium tracking-normal text-fg-strong [overflow-wrap:anywhere]">
          <h3>{title}</h3>
        </CardTitle>
      ) : null}
      {subtitle || toolName ? (
        <CardDescription className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-meta leading-4 text-muted-foreground">
          {subtitle ? <span className="min-w-0 [overflow-wrap:anywhere]">{subtitle}</span> : null}
          {subtitle && toolName ? (
            <span aria-hidden="true" className="text-faint">
              ·
            </span>
          ) : null}
          {toolName ? (
            <span className="inline-flex items-center gap-1 text-transcript-caption text-subtle">
              {m.ui_content_from_3({}, { locale })}{" "}
              <code className="font-mono text-mono-id text-muted-foreground">{toolName}</code>
            </span>
          ) : null}
        </CardDescription>
      ) : null}
    </div>
  );
}

function CardHeaderActions({
  liveBadge,
  badge,
  indent,
}: {
  liveBadge: ReactNode;
  badge: CardNode["props"]["badge"];
  indent: boolean;
}) {
  if (!badge && !liveBadge) return null;
  return (
    <CardAction
      className={cn(
        "col-start-1 row-span-1 row-start-2 flex max-w-full min-w-0 flex-wrap items-center gap-2 justify-self-start pt-1.5 @[380px]/card:col-start-2 @[380px]/card:row-span-2 @[380px]/card:row-start-1 @[380px]/card:justify-self-end @[380px]/card:pt-0.5",
        indent && "pl-7.5 @[380px]/card:pl-0"
      )}
    >
      {liveBadge}
      {badge ? <BadgeNodeView label={badge.label} tone={badge.tone} /> : null}
    </CardAction>
  );
}

function CardHeaderView({
  card,
  provenance,
  live,
}: {
  card: CardNode;
  provenance?: ComponentProvenance;
  live: ComponentLiveState;
}) {
  const locale = useLocale();
  const { title, subtitle, icon, badge } = card.props;
  const toolName = provenance?.toolName;
  const liveBadge = liveStatusBadge(live, locale);
  const mark = headerMark(icon, provenance?.mark);
  if (![title, subtitle, mark, badge, liveBadge, toolName].some(Boolean)) return null;

  return (
    <CardHeader className="grid-cols-1 gap-x-3 gap-y-0.5 px-4 has-data-[slot=card-action]:grid-cols-1 @[380px]/card:has-data-[slot=card-action]:grid-cols-[1fr_auto]">
      <div className="flex min-w-0 items-start gap-2.5">
        {mark ? (
          <span className="flex size-5 shrink-0 items-center justify-center text-muted-foreground">
            {mark}
          </span>
        ) : null}
        <CardHeaderLines subtitle={subtitle} title={title} toolName={toolName} />
      </div>
      <CardHeaderActions badge={badge} indent={Boolean(mark)} liveBadge={liveBadge} />
    </CardHeader>
  );
}

export function ComponentBlock(props: ComponentBlockProps) {
  return (
    <ComponentBlockBoundary className={props.className} resetKey={props.block}>
      <ComponentBlockView {...props} />
    </ComponentBlockBoundary>
  );
}

/** Use inside an owning boundary when the caller supplies its own render fallback. */
export function ComponentBlockView({
  block,
  provenance,
  live = LIVE_IDLE,
  className,
  ...actionProps
}: ComponentBlockProps) {
  const [selectedVariant, setSelectedVariant] = useState<string | null>(null);
  const root = block.root;
  const actions = blockActionsValue(actionProps, provenance?.status ?? "active");
  const draft = { draft: findDraft(root), selectedId: selectedVariant, select: setSelectedVariant };
  const isCard = root.type === "card";
  const body = isCard ? childNodes(root) : [];

  return (
    <div
      className={cn("@container/card w-full max-w-[640px] min-w-0", className)}
      data-live={live.status === "none" ? undefined : live.status}
      data-slot="component-block-root"
    >
      <BlockActionsContext value={actions}>
        <BlockSourcesContext value={findSources(root)}>
          <BlockDraftContext value={draft}>
            <Card
              className="gap-4 py-4 has-data-[slot=component-block-footer]:pb-0"
              data-slot="component-block"
            >
              {isCard ? <CardHeaderView card={root} live={live} provenance={provenance} /> : null}
              {!isCard || body.length > 0 ? (
                <CardContent className="flex flex-col gap-4 px-4">
                  {isCard ? (
                    <BlockChildren nodes={body} prefix="root" />
                  ) : (
                    <BlockNodeView node={root} path="root" />
                  )}
                </CardContent>
              ) : null}
              <ProvenanceFooter footer={block.footer} live={live} provenance={provenance} />
            </Card>
          </BlockDraftContext>
        </BlockSourcesContext>
      </BlockActionsContext>
    </div>
  );
}
