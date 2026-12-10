import { useEffect, useState } from "react";

import {
  canClaimWindowManagerClientId,
  claimWindowManagerClientId,
  claimedWindowManagerClientId,
  windowManagerDocumentId,
} from "../lib/window-manager-client-identity";

export function useWindowManagerDocumentClientId(): string | undefined {
  const [clientId, setClientId] = useState(() =>
    canClaimWindowManagerClientId() ? claimedWindowManagerClientId() : windowManagerDocumentId()
  );
  useEffect(() => {
    if (!canClaimWindowManagerClientId() || clientId !== undefined) return;
    let disposed = false;
    void claimWindowManagerClientId().then(id => {
      if (!disposed) setClientId(id);
    });
    return () => {
      disposed = true;
    };
  }, [clientId]);
  return clientId;
}
