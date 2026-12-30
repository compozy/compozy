import { createStoreLogic } from "@xstate/store";
import { useSelector, useStore } from "@xstate/store-react";

import type { ProviderProxyField } from "../lib/provider-proxy-error";

type ProviderProxyPanelView =
  | { kind: "closed" }
  | { kind: "form"; field: ProviderProxyField }
  | { kind: "disconnect" };

/** Which dialog of the Provider proxy group is open. The form keeps its values, never this store. */
const providerProxyPanelLogic = createStoreLogic({
  context: { view: { kind: "closed" } as ProviderProxyPanelView },
  on: {
    formOpened: (_context, event: { field: ProviderProxyField }) => ({
      view: { kind: "form" as const, field: event.field },
    }),
    disconnectOpened: () => ({ view: { kind: "disconnect" as const } }),
    closed: () => ({ view: { kind: "closed" as const } }),
  },
});

export function useProviderProxyPanel() {
  const store = useStore(providerProxyPanelLogic);
  const view = useSelector(store, snapshot => snapshot.context.view);
  return {
    view,
    openForm: (field: ProviderProxyField) => store.trigger.formOpened({ field }),
    openDisconnect: () => store.trigger.disconnectOpened(),
    close: () => store.trigger.closed(),
  };
}
