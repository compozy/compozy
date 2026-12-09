import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@compozy/ui";

import type { PanelBlock } from "../../types";
import { PanelBlockHostContext, type PanelBlockHost } from "../../contexts/panel-block-context";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";

/** The host inside a dialog: a form that saves closes the dialog. */
function dialogHost(host: PanelBlockHost, block: PanelBlock, onClose: () => void): PanelBlockHost {
  return {
    ...host,
    runAction: async (action, options) => {
      const saved = await host.runAction(action, options);
      if (saved && block.type === "form") onClose();
      return saved;
    },
  };
}

export function PanelBlockDialog({ block, onClose }: { block: PanelBlock; onClose: () => void }) {
  const host = usePanelBlockHost();
  return (
    <Dialog
      onOpenChange={open => {
        if (!open) onClose();
      }}
      open
    >
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{block.title}</DialogTitle>
        </DialogHeader>
        <PanelBlockHostContext value={dialogHost(host, block, onClose)}>
          {host.renderBlocks([block])}
        </PanelBlockHostContext>
      </DialogContent>
    </Dialog>
  );
}
