import type { PanelBlock } from "../../types";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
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
      <Renderer block={resolved.block} />
    </PanelBlockBoundary>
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
