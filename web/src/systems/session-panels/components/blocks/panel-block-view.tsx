import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { FEED_EVENT } from "../../lib/panel-feed";
import type { PanelBlock } from "../../types";
import { resolvePanelBlock } from "./panel-block-registry";
import { PanelBlockBoundary, UnsupportedPanelBlock } from "./panel-block-states";

/** One block through the registry, under its own error boundary. */
export function PanelBlockView({ block }: { block: PanelBlock }) {
  const { extensionName } = usePanelBlockHost();
  const resolved = resolvePanelBlock(block);
  const type = block.type ?? "";
  if (!resolved) return <UnsupportedPanelBlock blockType={type} extensionName={extensionName} />;
  const { Renderer } = resolved;
  return (
    <PanelBlockBoundary blockType={resolved.block.type ?? type}>
      <PanelBlockRange block={resolved.block} />
      <Renderer block={resolved.block} />
    </PanelBlockBoundary>
  );
}

function PanelBlockRange({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const { sendEvent } = usePanelBlockHost();
  const { id, type, window } = block;
  if (
    !sendEvent ||
    !id ||
    !window ||
    (type !== "timeline" && type !== "graph" && type !== "media_strip")
  ) {
    return null;
  }
  const { first, last, total } = window;
  if (first <= 1 && last >= total) return null;
  const size = last - first + 1;
  const requestRange = (from: number, to: number) =>
    sendEvent(FEED_EVENT.range, [{ block: id, first: from, last: to }]);
  return (
    <div className="flex items-center justify-between gap-2">
      <Button
        disabled={!window.has_earlier}
        onClick={() => requestRange(Math.max(1, first - size), first - 1)}
        size="xs"
        type="button"
        variant="quiet"
      >
        {m.panels_earlier({}, { locale })}
      </Button>
      <Button
        disabled={last >= total}
        onClick={() => requestRange(last + 1, Math.min(total, last + size))}
        size="xs"
        type="button"
        variant="quiet"
      >
        {m.panels_later({}, { locale })}
      </Button>
    </div>
  );
}

function blockKey(block: PanelBlock, index: number): string {
  return block.id ? `id:${block.id}` : `at:${index}:${block.type ?? ""}`;
}

export function PanelBlockList({ blocks }: { blocks: readonly PanelBlock[] | undefined }) {
  return (
    <>
      {(blocks ?? []).map((block, index) => (
        <PanelBlockView block={block} key={blockKey(block, index)} />
      ))}
    </>
  );
}
