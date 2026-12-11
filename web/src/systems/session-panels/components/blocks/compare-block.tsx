import { ImageCompare, type ImageCompareSide } from "@compozy/ui";

import type { PanelBlock, PanelMedia } from "../../types";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";

/**
 * `compare`: two images of extension storage overlaid with a divider that moves by pointer and by
 * keyboard (US-024 AC-2, US-034). A refused reference or a failed load shows the failure plate of
 * its side.
 */
export function CompareBlock({ block }: { block: PanelBlock }) {
  const { assetUrl } = usePanelBlockHost();
  const side = (media: PanelMedia | null | undefined, label: string): ImageCompareSide => {
    const src = assetUrl?.(media?.asset) ?? null;
    return {
      src: src ?? "",
      alt: media?.caption || label,
      label,
      caption: media?.caption,
      timestamp: media?.time,
      state: src ? "ready" : "error",
    };
  };
  return (
    <div className="min-w-0" data-slot="panel-compare-block">
      <ImageCompare
        after={side(block.after, "After")}
        ariaLabel="Compare before and after"
        before={side(block.before, "Before")}
      />
    </div>
  );
}
