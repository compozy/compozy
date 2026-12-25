import * as React from "react";

import { focusedOpeners, registerPopupOpeners } from "../../lib/popup-opener";

/**
 * Records what had focus before a popup opened, for the dialogs that must give focus back. Call it
 * in a component that mounts with the popup.
 */
export function usePopupOpener(popupRef: React.RefObject<HTMLElement | null>): void {
  const openersRef = React.useRef<readonly HTMLElement[]>([]);
  // An insertion effect runs before a field with `autoFocus` takes focus. A layout effect is late.
  React.useInsertionEffect(() => {
    openersRef.current = focusedOpeners();
  }, []);
  React.useLayoutEffect(() => {
    const popup = popupRef.current;
    return popup ? registerPopupOpeners(popup, openersRef.current) : undefined;
  }, [popupRef]);
}
