import { useEffect } from "react";

import type { LabeledCatalogGateStore } from "../lib/session-labeled-catalog-gate";
import type { LabeledHeadAcceptanceTarget } from "../lib/session-labeled-head-denial";

/**
 * Shared consumer-release hook (`#783`, `#785`): commits explicit head acceptance into
 * `LabeledCatalogGateStore` after a labeled head consumer has completed its own source-specific
 * validation (active label IDs, missing-axis total rule, catalog revision) on a post-barrier 200.
 */
export function useAcceptValidatedLabeledHeads(
  gateStore: LabeledCatalogGateStore | null,
  targets: readonly LabeledHeadAcceptanceTarget[]
): void {
  useEffect(() => {
    if (!gateStore || targets.length === 0) return;
    for (const target of targets) {
      // react-doctor-disable-next-line react-doctor/no-pass-data-to-parent -- Commits consumer-validated head acceptance to the external QueryClient-scoped store after render (#783), not a parent component.
      gateStore.acceptValidatedHead(target);
    }
  }, [gateStore, targets]);
}
