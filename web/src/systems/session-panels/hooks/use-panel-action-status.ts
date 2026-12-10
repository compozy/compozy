import { useSelector } from "@xstate/store-react";

import type { PanelActionStatus } from "../lib/panel-actions";
import { usePanelBlockHost } from "./use-panel-block-host";

export function usePanelActionStatus(actionId: string): PanelActionStatus | undefined {
  const { actions } = usePanelBlockHost();
  return useSelector(actions, snapshot => snapshot.context.byAction[actionId]);
}
