import { useEffect, useState } from "react";

import {
  canClaimWindowManagerClientId,
  claimWindowManagerClientId,
  windowManagerDocumentId,
} from "../lib/window-manager-client-identity";

export function useWindowManagerDocumentClientId(): string | undefined {
  const [clientId, setClientId] = useState(() =>
    canClaimWindowManagerClientId() ? undefined : windowManagerDocumentId()
  );
  useEffect(() => {
    if (!canClaimWindowManagerClientId()) return;
    let disposed = false;
    void claimWindowManagerClientId().then(id => {
      if (!disposed) setClientId(id);
    });
    return () => {
      disposed = true;
    };
  }, []);
  return clientId;
}
