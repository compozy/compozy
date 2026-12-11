import { use } from "react";

import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";

export function usePanelBlockHost(): PanelBlockHost {
  const host = use(PanelBlockHostContext);
  if (!host) throw new Error("A panel block renders only inside the panel host.");
  return host;
}
