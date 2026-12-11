import { useState } from "react";

import type { HostPanelStateKind } from "../host-model";

/**
 * Manages S3 host panel state transitions so Retry moves any recoverable state
 * (timeout, crashed, invalid-block, mismatch, capability) cleanly to `loaded`.
 */
export function useHostPanelRecovery(initialKind: HostPanelStateKind) {
  const [kind, setKind] = useState<HostPanelStateKind>(initialKind);
  const [retryCount, setRetryCount] = useState(0);

  const retry = () => {
    setRetryCount(prev => prev + 1);
    setKind("loaded");
  };

  const reset = () => {
    setKind(initialKind);
  };

  return {
    kind,
    retryCount,
    retry,
    reset,
    recovered: kind === "loaded" && initialKind !== "loaded",
  };
}
