import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { ArrowRight, ArrowUpRight, X } from "@compozy/ui/icons";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { feedItemNumber } from "../../lib/panel-feed";
import { panelKeyedEntries } from "../../lib/panel-keys";
import type { PanelBlock, PanelNode } from "../../types";
import { ActivityMember } from "./graph-member";
import { PanelFeedItemRow } from "./feed-item-row";
import { PanelMemberAvatar } from "./panel-member-avatar";

function Participant({ name, nodes }: { name: string; nodes: readonly PanelNode[] }) {
  return (
    <ActivityMember member={nodes.find(node => node.id === name)}>
      <PanelMemberAvatar name={name} size={18} />
      <span className="max-w-28 truncate font-medium text-fg-strong" title={name}>
        {name}
      </span>
    </ActivityMember>
  );
}

export function GraphMessageSheet({
  nodes,
  feed,
  mentionCount,
  partial,
  onClose,
  onName,
}: {
  nodes: readonly PanelNode[];
  feed: PanelBlock;
  mentionCount: number;
  partial: boolean;
  onClose: () => void;
  onName: (name: string) => void;
}) {
  const locale = useLocale();

  const { assetUrl, onTabLink } = usePanelBlockHost();
  const rows = panelKeyedEntries(
    feed.items ?? [],
    item => item.key ?? item.id ?? String(item.number ?? JSON.stringify(item))
  ).map(({ entry: item, key }) => ({
    item,
    key,
    number: feedItemNumber(item),
    day: null,
    unread: false,
  }));
  const participants = feed.spans?.flatMap(span =>
    span.type === "mention" && span.name ? [span.name] : []
  );
  const [from, to] = participants ?? [];
  const tab = feed.spans?.find(span => span.type === "tab");
  const openMessages = tab?.id ? onTabLink?.(tab.id) : undefined;

  return (
    <section
      aria-label={feed.title || m.panels_related_messages({}, { locale })}
      className="flex min-h-0 flex-col border-t border-line bg-canvas"
      data-slot="panel-graph-message-sheet"
    >
      <div className="flex min-h-10 shrink-0 flex-wrap items-center gap-1 border-b border-line-soft bg-canvas-soft px-2 py-1.5">
        <div className="flex min-w-0 flex-1 basis-56 flex-wrap items-center gap-1.5 text-meta">
          {from ? <Participant name={from} nodes={nodes} /> : null}
          {to ? (
            <>
              <ArrowRight aria-hidden="true" className="size-3.5 shrink-0 text-brand-strong" />
              <Participant name={to} nodes={nodes} />
            </>
          ) : null}
          <span aria-hidden="true" className="text-subtle">
            ·
          </span>
          <span className="shrink-0 text-muted-foreground tabular-nums">
            {mentionCount.toLocaleString(locale)}{" "}
            {mentionCount === 1
              ? m.panels_mention({}, { locale })
              : m.panels_mentions({}, { locale })}
            {partial && !to ? m.panels_in_this_window({}, { locale }) : null}
          </span>
        </div>
        {openMessages ? (
          <Button onClick={openMessages} size="xs" type="button" variant="quiet">
            {tab?.text || m.panels_messages({}, { locale })}
            <ArrowUpRight aria-hidden="true" className="size-3" />
          </Button>
        ) : null}
        <Button
          aria-label={m.panels_close_message_list({}, { locale })}
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
      <div className="max-h-[min(36vh,22rem)] min-h-0 overflow-y-auto px-3 py-1.5">
        {rows.map((row, index) => (
          <PanelFeedItemRow
            assetUrl={assetUrl}
            flashing={false}
            highlight=""
            key={row.key}
            marked={false}
            onCite={number => {
              if (tab?.id) onTabLink?.(tab.id, String(number))?.();
            }}
            onFlashEnd={() => undefined}
            onName={onName}
            row={row}
            separated={index > 0}
          />
        ))}
        {rows.length === 0 ? (
          <p className="m-0 py-3 text-small-body text-muted-foreground">{feed.text}</p>
        ) : null}
      </div>
    </section>
  );
}
