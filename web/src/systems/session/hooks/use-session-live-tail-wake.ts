import { useEffect } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { listenForWake } from "@/lib/stream-wake";
import { findComputerById, useComputers } from "@/systems/computers";

/**
 * Tells a live tail that waits that its connection can be back: the document or the network
 * returned, or the computer that owns the session connected again.
 */
export function useSessionLiveTailWake(
  store: { readonly trigger: { wakeRequested: () => void } },
  computerId: ComputerId,
  enabled: boolean
): void {
  useEffect(() => {
    if (!enabled) return;
    const listening = new AbortController();
    listenForWake(() => store.trigger.wakeRequested(), listening.signal);
    return () => listening.abort();
  }, [enabled, store]);

  const { computers } = useComputers({
    enabled: enabled && isRemoteComputerId(computerId),
    passive: true,
  });
  const computerConnected = findComputerById(computers, computerId)?.status === "connected";
  useEffect(() => {
    if (enabled && computerConnected) store.trigger.wakeRequested();
  }, [computerConnected, enabled, store]);
}
